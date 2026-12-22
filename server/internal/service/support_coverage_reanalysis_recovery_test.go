package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func setupCoverageRecoveryDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupCoverageFindingUpsertTestDB(t)
	for _, statement := range []string{
		`CREATE TABLE support_coverage_analysis_runs (id TEXT PRIMARY KEY,workspace_id TEXT,window_start DATETIME,window_end DATETIME,cursor_started_at DATETIME,cursor_ended_at DATETIME,analyzer_version TEXT,status TEXT,conversation_cnt INTEGER,gap_count INTEGER,error_message TEXT,metadata TEXT,started_at DATETIME,completed_at DATETIME,created_at DATETIME,updated_at DATETIME)`,
		`CREATE TABLE support_conversations (id TEXT PRIMARY KEY,workspace_id TEXT,subject TEXT,status TEXT,created_at DATETIME,updated_at DATETIME,resolved_at DATETIME)`,
		`CREATE TABLE sample_data_items (entity_id TEXT)`,
		`CREATE TABLE coverage_batches (id TEXT PRIMARY KEY,workspace_id TEXT,window_start DATETIME,window_end DATETIME,analyzer_version TEXT,policy_version TEXT,status TEXT,cursor TEXT,lease_owner TEXT,lease_expires_at DATETIME,candidate_count INTEGER,succeeded_count INTEGER,retryable_count INTEGER,dead_letter_count INTEGER,failure_class TEXT,failure_message TEXT,correlation_id TEXT,metadata TEXT,started_at DATETIME,completed_at DATETIME,created_at DATETIME,updated_at DATETIME,UNIQUE(workspace_id,window_start,window_end,analyzer_version,policy_version))`,
		`CREATE TABLE coverage_analysis_attempts (id TEXT PRIMARY KEY,workspace_id TEXT,batch_id TEXT,logical_work_key TEXT,source_kind TEXT,source_id TEXT,segment_id TEXT,content_hash TEXT,analyzer_version TEXT,policy_version TEXT,attempt INTEGER,status TEXT,stage TEXT,lease_owner TEXT,lease_expires_at DATETIME,retry_at DATETIME,retry_budget_used INTEGER,failure_class TEXT,failure_message TEXT,ai_execution_id TEXT,correlation_id TEXT,metadata TEXT,started_at DATETIME,completed_at DATETIME,created_at DATETIME,UNIQUE(workspace_id,logical_work_key,attempt))`,
		`CREATE TABLE coverage_findings (id TEXT PRIMARY KEY,workspace_id TEXT,is_current BOOLEAN,assignment_status TEXT,created_at DATETIME)`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func seedCoverageRecoveryConversation(t *testing.T, db *gorm.DB, now time.Time) model.SupportConversation {
	t.Helper()
	at := now.Add(-time.Hour)
	if err := db.Exec(`INSERT INTO support_conversations VALUES ('one','ws','Contact details','resolved',?,?,?)`, at, at, at).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at) VALUES ('msg','ws','one','customer','reply','How can I change my contact details?',?)`, at).Error; err != nil {
		t.Fatal(err)
	}
	return model.SupportConversation{ID: "one", WorkspaceID: "ws", Status: "resolved", UpdatedAt: at}
}

func TestCoverageScheduledProviderRecoveryUsesFreshFlashAttempts(t *testing.T) {
	db := setupCoverageRecoveryDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	conversation := seedCoverageRecoveryConversation(t, db, now)
	v2 := repository.NewCoverageV2Repository(db)
	audit := &gatewayFakeAudit{}
	base := &scriptedAICompletionProvider{errors: map[string]error{
		improvementFlash: &llm.ProviderError{Provider: "openrouter", StatusCode: 503},
	}}
	completion := NewAICompletionService(base, NewCommunityAIUsage(&recordingCommunityUsage{}),
		DefaultAICompletionRouteRegistry()).SetGovernance(aipolicy.DefaultRegistry(), audit)
	analyzer := NewSupportCoverageDailyAnalyzer(completion, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(v2).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))
	if err := analyzer.RunWorkspaceDailyAnalysis(ctx, "ws", now.Add(-12*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	failed, err := v2.ListFailedAttempts(ctx, "ws", 5)
	if err != nil || len(failed) != 1 || failed[0].Status != model.CoverageAttemptRetryable ||
		failed[0].FailureClass != model.CoverageFailureLLMProvider || failed[0].RetryBudgetUsed != 1 {
		t.Fatalf("want one retryable provider failure, got %+v, %v", failed, err)
	}
	base.errors = nil
	base.responses = map[string]*llm.ChatResponse{
		improvementFlash: {Content: `{"conversation_type":"support_query","has_gap":false}`},
	}
	due := now.Add(5 * time.Minute)
	claimed, err := v2.ClaimAttemptsForWorkspace(ctx, "ws", "next-worker", due, 15*time.Minute, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claiming the due retry: %+v %v", claimed, err)
	}
	batch := claimed[0].BatchID
	if _, err := analyzer.runConversationCoverageAnalysis(ctx, "ws", batch, batch, conversation, &claimed[0], due); err != nil {
		t.Fatal(err)
	}
	if failed, err = v2.ListFailedAttempts(ctx, "ws", 5); err != nil || len(failed) != 0 {
		t.Fatalf("recovered conversation still marked failed: %+v, %v", failed, err)
	}
	if len(audit.started) != 2 || audit.started[0].Model != improvementFlash ||
		audit.started[1].Model != improvementFlash || audit.started[0].IdempotencyKey == audit.started[1].IdempotencyKey {
		t.Fatal("a scheduled retry must have its own Flash usage and audit record")
	}
}

func TestCoverageScheduledLunaFallback(t *testing.T) {
	const luna = "openai/gpt-6-luna"
	const valid = `{"conversation_type":"support_query","has_gap":false}`
	for _, tt := range []struct {
		name        string
		rescan      bool
		changeText  bool
		replay      bool
		malformed   bool
		secondError error
		lastModel   string
		lunaReply   string
		wantFailure bool
	}{
		{name: "another worker claims the retry", lastModel: luna, lunaReply: valid},
		{name: "overlapping scan takes the final lease", rescan: true, lastModel: luna, lunaReply: valid},
		{name: "invalid replies get a single Flash repair", malformed: true, lastModel: luna, lunaReply: valid},
		{name: "a billing failure breaks the sequence", secondError: &llm.ProviderError{StatusCode: 402, Err: llm.ErrInsufficientCredits}, lastModel: improvementFlash},
		{name: "manual replay resets the sequence", replay: true, lastModel: improvementFlash},
		{name: "new evidence starts on Flash", changeText: true, lastModel: improvementFlash},
		{name: "bad Luna output exhausts the existing budget", lastModel: luna, lunaReply: "{}", wantFailure: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := setupCoverageRecoveryDB(t)
			ctx := context.Background()
			now := time.Now().UTC()
			conversation := seedCoverageRecoveryConversation(t, db, now)
			v2 := repository.NewCoverageV2Repository(db)
			base := &scriptedAICompletionProvider{errors: map[string]error{
				improvementFlash: &llm.ProviderError{Provider: "openrouter", StatusCode: 503},
			}}
			if tt.malformed {
				base.errors = nil
				base.responses = map[string]*llm.ChatResponse{improvementFlash: {Content: "{}"}}
			}
			audit := &gatewayFakeAudit{}
			newWorker := func() *SupportCoverageDailyAnalyzer {
				completion := NewAICompletionService(base, NewCommunityAIUsage(&recordingCommunityUsage{}),
					DefaultAICompletionRouteRegistry()).SetGovernance(aipolicy.DefaultRegistry(), audit)
				return NewSupportCoverageDailyAnalyzer(completion, "", "").
					SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
					SetCoverageV2Repository(v2).
					SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))
			}
			if err := newWorker().RunWorkspaceDailyAnalysis(ctx, "ws", now.Add(-12*time.Hour), now); err != nil {
				t.Fatal(err)
			}
			due := now.Add(5 * time.Minute)
			claim := func(owner string) *model.CoverageAnalysisAttempt {
				t.Helper()
				claims, err := v2.ClaimAttemptsForWorkspace(ctx, "ws", owner, due, 15*time.Minute, 1)
				if err != nil || len(claims) != 1 {
					t.Fatalf("claiming %s: %+v %v", owner, claims, err)
				}
				return &claims[0]
			}
			retry := claim("retry")
			batch := retry.BatchID
			if tt.secondError != nil {
				base.errors[improvementFlash] = tt.secondError
			}
			if _, err := newWorker().runConversationCoverageAnalysis(ctx, "ws", batch, batch, conversation, retry, due); err == nil {
				t.Fatal("expected a failed Flash retry")
			}
			if len(base.requests) != 2 || strings.Contains(base.requests[1].SystemPrompt, "Your previous answer was incomplete") != tt.malformed {
				t.Fatal("only a malformed response should trigger a corrective prompt on the next lease")
			}
			if tt.replay {
				if err := v2.ReplayAttempt(ctx, "ws", retry.ID); err != nil {
					t.Fatal(err)
				}
			}
			if tt.changeText {
				if err := db.Exec("UPDATE support_messages SET content = ? WHERE id = 'msg'", "How can I change my invoice address?").Error; err != nil {
					t.Fatal(err)
				}
			}
			base.errors = nil
			base.responses = map[string]*llm.ChatResponse{
				luna: {Content: tt.lunaReply}, improvementFlash: {Content: valid},
			}
			var last *model.CoverageAnalysisAttempt
			if !tt.rescan {
				last = claim("final")
			}
			_, err := newWorker().runConversationCoverageAnalysis(ctx, "ws", batch, batch, conversation, last, due)
			if (err != nil) != tt.wantFailure {
				t.Fatalf("final attempt: %v", err)
			}
			if len(audit.started) != 3 || audit.started[0].Model != improvementFlash ||
				audit.started[1].Model != improvementFlash || audit.started[2].Model != tt.lastModel {
				t.Fatalf("unexpected sequence of model calls: %+v", audit.started)
			}
			failed, err := v2.ListFailedAttempts(ctx, "ws", 5)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantFailure {
				if len(failed) != 1 || failed[0].Status != model.CoverageAttemptDeadLetter ||
					failed[0].RetryBudgetUsed != 3 || failed[0].FailureClass != model.CoverageFailureLLMContract {
					t.Fatalf("expected a terminal contract failure: %+v", failed)
				}
			} else if len(failed) != 0 {
				t.Fatalf("successful recovery still marked unhealthy: %+v", failed)
			}
		})
	}
}

func TestCoverageRunCannotAdvancePastUndurableAttempt(t *testing.T) {
	db := setupCoverageRecoveryDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seedCoverageRecoveryConversation(t, db, now)
	if err := db.Exec(`CREATE TRIGGER reject_attempt BEFORE INSERT ON coverage_analysis_attempts BEGIN SELECT RAISE(FAIL, 'storage unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSupportCoverageAnalysisRepository(db)
	v2 := repository.NewCoverageV2Repository(db)
	provider := &scriptedSupportPlannerLLM{responses: []llm.ChatResponse{{Content: `{"conversation_type":"support_query","has_gap":false}`}}}
	analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repo).
		SetCoverageV2Repository(v2).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))
	run := func() error { return analyzer.RunWorkspaceDailyAnalysis(ctx, "ws", now.Add(-12*time.Hour), now) }
	if err := run(); !errors.Is(err, errCoverageUntracked) || len(provider.requests) != 0 {
		t.Fatalf("run without durable work: %v, calls=%d", err, len(provider.requests))
	}
	if cursor, err := repo.LastSuccessfulCursor(ctx, "ws", coverageAnalyzerVersion); err != nil || cursor != nil {
		t.Fatalf("advanced past unstored attempt: %v, %v", cursor, err)
	}
	if batch, err := v2.LatestBatch(ctx, "ws"); err != nil || batch == nil || batch.Status != model.CoverageBatchFailed {
		t.Fatalf("failed batch still appears active: %+v, %v", batch, err)
	}
	if err := db.Exec("DROP TRIGGER reject_attempt").Error; err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil || len(provider.requests) != 1 {
		t.Fatalf("recovered window: %v, calls=%d", err, len(provider.requests))
	}
	if got := provider.requests[0].Model; got != improvementFlash {
		t.Fatalf("scheduled analysis used %q, want Flash", got)
	}
	if cursor, err := repo.LastSuccessfulCursor(ctx, "ws", coverageAnalyzerVersion); err != nil || cursor == nil || !cursor.Equal(now.Add(-coverageAnalysisSettleDelay)) {
		t.Fatalf("recovered cursor: %v, %v", cursor, err)
	}
}

func TestCoverageRedeliveryCannotUseALiveLeaseForTheSameRun(t *testing.T) {
	db := setupCoverageRecoveryDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	conversation := model.SupportConversation{ID: "one", WorkspaceID: "ws", Status: "resolved", UpdatedAt: now.Add(-time.Hour)}
	if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at) VALUES ('msg','ws','one','customer','reply','How can I change my contact details?',?)`, conversation.UpdatedAt).Error; err != nil {
		t.Fatal(err)
	}
	messages := repository.NewSupportMessageRepository(db)
	list, err := messages.ListByConversation(ctx, "ws", "one", true)
	if err != nil {
		t.Fatal(err)
	}
	input, err := BuildCoverageConversationAnalysisInput(conversation, list, nil)
	if err != nil {
		t.Fatal(err)
	}
	v2 := repository.NewCoverageV2Repository(db)
	key := aiUsageIdempotencyKey("ws", "coverage_work", "one", input.SegmentID, input.TranscriptHash, coverageAnalyzerVersion, "v1")
	// The prior worker owns the lease under the shared run ID, as it
	// would during a rolling upgrade.
	prior, err := v2.StartAnalysisAttempt(ctx, "batch", "ws", key, "conversation", "one", input.SegmentID, input.TranscriptHash, coverageAnalyzerVersion, "v1", "same-run", now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	provider := &scriptedSupportPlannerLLM{}
	analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(v2).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), messages)
	if _, err := analyzer.runConversationCoverageAnalysis(ctx, "ws", "same-run", "batch", conversation, nil, now); err != nil || len(provider.requests) != 0 {
		t.Fatalf("redelivery attempted to run active work: %v, calls=%d", err, len(provider.requests))
	}
	if err := v2.CompleteAttempt(ctx, prior.ID, "same-run", time.Now().UTC()); err != nil {
		t.Fatalf("original worker lost ownership: %v", err)
	}
}

func TestCoverageReanalysisRecoversTerminalFailureOutsideTheWindow(t *testing.T) {
	db := setupCoverageRecoveryDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-60 * 24 * time.Hour)
	if err := db.Exec(`INSERT INTO support_conversations VALUES ('c-1','ws-1','Billing help','resolved',?,?,?)`, old, old, old).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at) VALUES ('m-1','ws-1','c-1','customer','reply','How do I update my billing details?',?)`, old).Error; err != nil {
		t.Fatal(err)
	}
	v2 := repository.NewCoverageV2Repository(db)
	if err := v2.EnqueueAttempt(ctx, &model.CoverageAnalysisAttempt{
		ID: "old-failure", WorkspaceID: "ws-1", BatchID: "old-batch", LogicalWorkKey: "old-work",
		SourceKind: "conversation", SourceID: "c-1", SegmentID: "old-segment", ContentHash: "old-hash",
		AnalyzerVersion: "v4", PolicyVersion: "v1", Attempt: 1, Status: model.CoverageAttemptDeadLetter,
		RetryBudgetUsed: 3, FailureClass: model.CoverageFailureLLMContract, CreatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	provider := &scriptedSupportPlannerLLM{responses: []llm.ChatResponse{{Content: `{"conversation_type":"support_query","has_gap":false,"decision_reason":"Current knowledge covers this question."}`}}}
	analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(v2).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))
	if err := analyzer.RunWorkspaceReanalysis(ctx, "ws-1", now.Add(-30*24*time.Hour), now, "manual-recovery"); err != nil {
		t.Fatal(err)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("model calls = %d, want one fresh reassessment", len(provider.requests))
	}
	if got := provider.requests[0].Model; got != improvementFlash {
		t.Fatalf("manual reanalysis used %q, want Flash", got)
	}
	var recovered model.SupportCoverageConversationAnalysis
	if err := db.Where("conversation_id = ?", "c-1").First(&recovered).Error; err != nil {
		t.Fatal(err)
	}
	if recovered.Status != model.SupportCoverageConversationAnalysisStatusAnalyzed {
		t.Fatalf("analysis status = %s", recovered.Status)
	}
	var succeeded int64
	if err := db.Model(&model.CoverageAnalysisAttempt{}).Where("source_id = ? AND status = ?", "c-1", model.CoverageAttemptSucceeded).Count(&succeeded).Error; err != nil {
		t.Fatal(err)
	}
	if succeeded != 1 {
		t.Fatalf("successful attempts = %d, want one", succeeded)
	}
	failures, err := v2.ListFailedAttempts(ctx, "ws-1", 25)
	if err != nil {
		t.Fatal(err)
	}
	if len(failures) != 0 {
		t.Fatalf("recovered conversation still unhealthy: %+v", failures)
	}
	var historical model.CoverageAnalysisAttempt
	if err := db.First(&historical, "id = ?", "old-failure").Error; err != nil {
		t.Fatal(err)
	}
	if historical.Status != model.CoverageAttemptDeadLetter {
		t.Fatal("historical failure was erased rather than recovered by a fresh attempt")
	}
}
