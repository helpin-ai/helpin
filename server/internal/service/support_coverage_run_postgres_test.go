//go:build integration

package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// conversationScriptedLLM answers the analyzer per conversation: conversations
// listed in failing get an empty reply from every route.
type conversationScriptedLLM struct {
	mu        sync.Mutex
	failing   map[string]bool
	responses map[string]string
	models    []string
}

func (f *conversationScriptedLLM) ChatCompletion(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	if req.SystemPrompt == coverageNeedMatchSystemPrompt {
		return (&needMatchLLM{match: true}).ChatCompletion(ctx, req)
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
	}
	if len(req.Messages) > 0 {
		_ = json.Unmarshal([]byte(req.Messages[0].Content), &input)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.models = append(f.models, req.Model)
	if f.failing[input.ConversationID] {
		return &llm.ChatResponse{Content: ""}, nil
	}
	if response, ok := f.responses[input.ConversationID]; ok {
		return &llm.ChatResponse{Content: response}, nil
	}
	return &llm.ChatResponse{Content: coverageTestGapJSON}, nil
}

type fixedCoverageEmbeddings struct{}

func (fixedCoverageEmbeddings) CreateEmbeddings(_ context.Context, req llm.EmbeddingRequest) (*llm.EmbeddingResponse, error) {
	vectors := make([][]float32, 0, len(req.Inputs))
	for range req.Inputs {
		vector := make([]float32, 1536)
		vector[0] = 1
		vectors = append(vectors, vector)
	}
	return &llm.EmbeddingResponse{Vectors: vectors}, nil
}

func openCoverageRunPostgres(t testing.TB) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("COVERAGE_RUN_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set COVERAGE_RUN_TEST_POSTGRES_DSN to a disposable, fully migrated PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func seedCoverageRunWorkspace(t testing.TB, db *gorm.DB, workspaceID string) {
	t.Helper()
	key := strings.ToUpper(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'f' {
			return r
		}
		return -1
	}, strings.ReplaceAll(uuid.NewString(), "-", "")))
	if len(key) > 5 {
		key = key[:5]
	}
	for len(key) < 2 {
		key += "X"
	}
	if err := db.Exec(`INSERT INTO workspaces (id, name, slug, workspace_key, owner_id) VALUES (?, ?, ?, ?, ?)`,
		workspaceID, "Coverage test", "coverage-test-"+workspaceID[:8], key, uuid.NewString()).Error; err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
}

func seedCoverageRunConversation(t *testing.T, db *gorm.DB, workspaceID, conversationID string, displayID int, at time.Time) {
	t.Helper()
	if err := db.Exec(`INSERT INTO support_conversations (id, workspace_id, display_id, subject, status, created_at, updated_at, resolved_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		conversationID, workspaceID, displayID, "Instagram keeps disconnecting", model.SupportConversationStatusResolved, at.Add(-time.Hour), at, at).Error; err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	for i, message := range []struct{ sender, content string }{
		{"customer", "My Instagram account keeps disconnecting. How do I reconnect it after the token expires?"},
		{"agent", "Go to Settings, Social accounts, choose Instagram and click Reconnect. Approve the permissions again."},
	} {
		if err := db.Exec(`INSERT INTO support_messages (id, workspace_id, conversation_id, sender_type, message_type, content, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), workspaceID, conversationID, message.sender, "reply", message.content, at.Add(time.Duration(i-2)*time.Minute)).Error; err != nil {
			t.Fatalf("seed message: %v", err)
		}
	}
}

// A run in which one conversation's model reply is unusable must still finish,
// save both analyses, turn the good one into a gap, and leave the bad one to
// retry.
func TestCoverageWorkspaceRunPostgresFinishesDespiteFailedConversation(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	workspaceID := uuid.NewString()
	good, bad := uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	seedCoverageRunWorkspace(t, db, workspaceID)
	seedCoverageRunConversation(t, db, workspaceID, good, 1, now.Add(-time.Hour))
	seedCoverageRunConversation(t, db, workspaceID, bad, 2, now.Add(-50*time.Minute))
	llmFake := &conversationScriptedLLM{failing: map[string]bool{bad: true}}
	analyzer := NewSupportCoverageDailyAnalyzer(llmFake, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(repository.NewCoverageV2Repository(db)).
		SetEmbeddingProvider(fixedCoverageEmbeddings{}, "").
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))

	if err := analyzer.RunWorkspaceDailyAnalysis(ctx, workspaceID, now.Add(-24*time.Hour), now); err != nil {
		t.Fatalf("run should finish despite one failed conversation: %v", err)
	}

	var batch model.CoverageBatch
	if err := db.Where("workspace_id = ?", workspaceID).Order("created_at DESC").First(&batch).Error; err != nil {
		t.Fatalf("load batch: %v", err)
	}
	if batch.Status != model.CoverageBatchPartialFailed || batch.RetryableCount != 1 || batch.SucceededCount != 1 {
		t.Fatalf("batch = %s succeeded=%d retryable=%d, want partial_failed 1/1", batch.Status, batch.SucceededCount, batch.RetryableCount)
	}
	if strings.Contains(batch.FailureMessage, "type vector") {
		t.Fatalf("failure recording hit the vector column: %s", batch.FailureMessage)
	}
	var runStatus string
	if err := db.Raw(`SELECT status FROM support_coverage_analysis_runs WHERE workspace_id = ? ORDER BY started_at DESC LIMIT 1`, workspaceID).Scan(&runStatus).Error; err != nil {
		t.Fatal(err)
	}
	if runStatus != model.SupportCoverageAnalysisRunStatusCompleted {
		t.Fatalf("run status = %q, want completed so the cursor advances", runStatus)
	}
	var failedAnalyses, gaps int64
	if err := db.Model(&model.SupportCoverageConversationAnalysis{}).Where("workspace_id = ? AND conversation_id = ? AND status = ?", workspaceID, bad, model.SupportCoverageConversationAnalysisStatusFailed).Count(&failedAnalyses).Error; err != nil {
		t.Fatal(err)
	}
	if failedAnalyses != 1 {
		t.Fatalf("failed analyses saved = %d, want 1", failedAnalyses)
	}
	if err := db.Model(&model.SupportCoverageGap{}).Where("workspace_id = ?", workspaceID).Count(&gaps).Error; err != nil {
		t.Fatal(err)
	}
	if gaps != 1 {
		t.Fatalf("gaps = %d, want 1 from the good conversation", gaps)
	}
	var retryable int64
	if err := db.Model(&model.CoverageAnalysisAttempt{}).Where("workspace_id = ? AND source_id = ? AND status = ?", workspaceID, bad, model.CoverageAttemptRetryable).Count(&retryable).Error; err != nil {
		t.Fatal(err)
	}
	if retryable != 1 {
		t.Fatalf("retryable attempts for the failed conversation = %d, want 1", retryable)
	}

	// The provider recovers; the next run retries the failed conversation and
	// its finding joins the existing gap.
	llmFake.mu.Lock()
	llmFake.failing = map[string]bool{}
	llmFake.mu.Unlock()
	if err := db.Exec(`UPDATE coverage_analysis_attempts SET retry_at = ? WHERE workspace_id = ? AND status = ?`, now.Add(-time.Minute), workspaceID, model.CoverageAttemptRetryable).Error; err != nil {
		t.Fatal(err)
	}
	if err := analyzer.RunWorkspaceDailyAnalysis(ctx, workspaceID, now.Add(-24*time.Hour), now.Add(time.Minute)); err != nil {
		t.Fatalf("retry run: %v", err)
	}
	var retried model.SupportCoverageConversationAnalysis
	if err := db.Where("workspace_id = ? AND conversation_id = ?", workspaceID, bad).First(&retried).Error; err != nil {
		t.Fatal(err)
	}
	if retried.Status != model.SupportCoverageConversationAnalysisStatusAnalyzed || retried.GapID == nil {
		t.Fatalf("retried analysis status=%s gap=%v, want analyzed and attached to a gap", retried.Status, retried.GapID)
	}
	var evidence int64
	if err := db.Model(&model.SupportGapEvidence{}).Where("workspace_id = ? AND gap_id = ?", workspaceID, *retried.GapID).Count(&evidence).Error; err != nil {
		t.Fatal(err)
	}
	if evidence != 2 {
		t.Fatalf("evidence on the gap = %d, want both conversations", evidence)
	}
}

func TestCoverageRetriesPostgresBoundedAcrossOverlappingWindows(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	ws, source := uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	seedCoverageRunWorkspace(t, db, ws)
	seedCoverageRunConversation(t, db, ws, source, 1, now.Add(-time.Hour))
	provider := &conversationScriptedLLM{failing: map[string]bool{source: true}}
	repo := repository.NewCoverageV2Repository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(repo).
		SetEmbeddingProvider(fixedCoverageEmbeddings{}, "").
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))
	svc := NewSupportCoverageV2Service(repo)
	wantModels := []string{improvementFlash, improvementFlash, "openai/gpt-6-luna"}
	for step, budget := range []int{1, 1, 2, 3, 3} {
		if step == 2 || step == 3 {
			if err := db.Exec("UPDATE coverage_analysis_attempts SET retry_at = ? WHERE workspace_id = ?", now.Add(-time.Minute), ws).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := analyzer.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now.Add(time.Duration(step)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(provider.models, wantModels[:budget]) {
			t.Fatalf("run %d used %v, want %v", step, provider.models, wantModels[:budget])
		}
		health, err := svc.PipelineHealth(ctx, ws)
		if err != nil {
			t.Fatal(err)
		}
		if len(health.Failures) != 1 || health.Failures[0].RetryBudgetUsed != budget || health.Failures[0].Stage != health.Failures[0].FailureClass {
			t.Fatalf("run %d, want one current failure at budget %d, got %+v", step, budget, health.Failures)
		}
		want := repository.CoverageFailureCounts{Retryable: 1}
		if budget == 3 {
			want = repository.CoverageFailureCounts{DeadLetter: 1}
		}
		if health.FailureCounts != want || health.Healthy != (budget < 3) {
			t.Fatalf("run %d: %+v, healthy=%v", step, health.FailureCounts, health.Healthy)
		}
	}
	// Explicit reassessment has a new request identity and can recover the
	// source, while the exhausted attempt remains available for audit.
	provider.failing = nil
	if err := analyzer.RunWorkspaceReanalysis(ctx, ws, now.Add(-24*time.Hour), now.Add(5*time.Minute), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	health, err := svc.PipelineHealth(ctx, ws)
	if err != nil || !health.Healthy || len(health.Failures) != 0 || health.FailureCounts != (repository.CoverageFailureCounts{}) {
		t.Fatalf("fresh reassessment did not recover: %+v, %v", health, err)
	}
}

// A raw event-detection gap must never absorb an analysed finding, even when
// its embedding is identical: the finding becomes its own gap titled by the
// customer need.
func TestCoverageWorkspaceRunPostgresSkipsRawEventGaps(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	workspaceID, conversationID := uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	seedCoverageRunWorkspace(t, db, workspaceID)
	seedCoverageRunConversation(t, db, workspaceID, conversationID, 1, now.Add(-time.Hour))
	vector := make([]float32, 1536)
	vector[0] = 1
	raw, _, err := repository.NewSupportCoverageRepository(db).UpsertOpenGapByDedupeKeyNoBump(ctx, &model.SupportCoverageGap{
		ID: uuid.NewString(), WorkspaceID: workspaceID, DedupeKey: "raw-" + conversationID,
		GapKind: "content", GapCategory: model.SupportCoverageGapCategoryUnknown, V1GapType: model.SupportCoverageV1GapNeedsReview,
		Title: "Human resolved after AI failure", Status: model.SupportCoverageGapStatusOpen,
		Metadata: []byte(`{"source":"event_detection"}`), FirstSeenAt: now, LastSeenAt: now,
		Embedding: coverageVectorLiteral(vector), EmbeddingProvider: coverageEmbeddingProviderName,
		EmbeddingModel: coverageEmbeddingModel(""), EmbeddingVersion: coverageGapEmbeddingVersion, EmbeddingDimensions: len(vector),
	})
	if err != nil {
		t.Fatalf("seed raw gap: %v", err)
	}
	analyzer := NewSupportCoverageDailyAnalyzer(&conversationScriptedLLM{}, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(repository.NewCoverageV2Repository(db)).
		SetEmbeddingProvider(fixedCoverageEmbeddings{}, "").
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))

	if err := analyzer.RunWorkspaceDailyAnalysis(ctx, workspaceID, now.Add(-24*time.Hour), now); err != nil {
		t.Fatalf("run: %v", err)
	}
	var analysis model.SupportCoverageConversationAnalysis
	if err := db.Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID).First(&analysis).Error; err != nil {
		t.Fatal(err)
	}
	if analysis.GapID == nil || *analysis.GapID == raw.ID {
		t.Fatalf("finding attached to %v, want a new gap instead of the raw gap %s", analysis.GapID, raw.ID)
	}
	var gap model.SupportCoverageGap
	if err := db.Where("id = ?", *analysis.GapID).First(&gap).Error; err != nil {
		t.Fatal(err)
	}
	if gap.Title != "Billing update steps" || gap.SourceSignal != model.SupportCoverageGapSourceDailyConversationAnalysis {
		t.Fatalf("gap title=%q source=%q, want the analysed customer need", gap.Title, gap.SourceSignal)
	}
}

// titleCoverageEmbeddings gives "Password reset instructions" a vector at
// cosine 0.8 from every other text: close enough to ask the judge.
type titleCoverageEmbeddings struct{}

func (titleCoverageEmbeddings) CreateEmbeddings(_ context.Context, req llm.EmbeddingRequest) (*llm.EmbeddingResponse, error) {
	vectors := make([][]float32, 0, len(req.Inputs))
	for _, input := range req.Inputs {
		vector := make([]float32, 1536)
		if strings.Contains(input, "Password reset instructions") {
			vector[0], vector[1] = 0.8, 0.6
		} else {
			vector[0] = 1
		}
		vectors = append(vectors, vector)
	}
	return &llm.EmbeddingResponse{Vectors: vectors}, nil
}

func TestCoverageDuplicateCheckPostgresMergesOnlyAfterReview(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	workspaceID := uuid.NewString()
	seedCoverageRunWorkspace(t, db, workspaceID)
	now := time.Now().UTC()
	target, source := uuid.NewString(), uuid.NewString()
	for _, gap := range []model.SupportCoverageGap{
		{ID: target, DedupeKey: "reset-" + target, Title: "Users cannot reset passwords", EvidenceCount: 3},
		{ID: source, DedupeKey: "password-" + source, Title: "Password reset instructions are missing", EvidenceCount: 2},
	} {
		gap.WorkspaceID, gap.GapKind, gap.GapCategory = workspaceID, "content", model.SupportCoverageGapCategoryKnowledge
		gap.Status, gap.Confidence, gap.FirstSeenAt, gap.LastSeenAt = model.SupportCoverageGapStatusOpen, 0.8, now.Add(-time.Hour), now
		gap.Metadata = json.RawMessage(`{}`)
		if err := db.Omit("Embedding").Create(&gap).Error; err != nil {
			t.Fatalf("seed gap: %v", err)
		}
	}
	judge := &needMatchLLM{match: true}
	checker := NewSupportCoverageClusterRebuildService(repository.NewSupportCoverageRepository(db), titleCoverageEmbeddings{}, "").
		SetNeedJudge(judge)

	result, err := checker.RebuildWorkspace(ctx, workspaceID)

	if err != nil {
		t.Fatalf("RebuildWorkspace: %v", err)
	}
	if result.AutoMerged != 0 || result.SuggestionsCreated != 1 || judge.calls != 1 {
		t.Fatalf("result = %+v, judge calls = %d; want review only", result, judge.calls)
	}
	pairs, err := checker.ListMergeSuggestionsForGap(ctx, workspaceID, source)
	if err != nil || len(pairs) != 1 || !pairs[0].ReviewRequired {
		t.Fatalf("expected a deferred suggestion: %v / %+v", err, pairs)
	}
	if err := checker.ApplyMergeSuggestion(ctx, workspaceID, pairs[0].ID, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := db.Raw(`SELECT status FROM support_coverage_gaps WHERE id = ?`, source).Scan(&status).Error; err != nil {
		t.Fatal(err)
	}
	if status == model.SupportCoverageGapStatusOpen {
		t.Fatal("reviewed duplicate should no longer be open")
	}
}

func TestCoverageObservationsPostgresConcurrentWriters(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	ws, thread := uuid.NewString(), uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	now := time.Now().UTC().Truncate(time.Microsecond)
	seedCoverageRunConversation(t, db, ws, thread, 1, now)
	repo := repository.NewSupportCoverageRepository(db)
	analyses := repository.NewSupportCoverageAnalysisRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").SetCoverageRepositories(repo, analyses).SetEmbeddingProvider(fixedCoverageEmbeddings{}, "")
	var rows []model.SupportCoverageConversationAnalysis
	for i := range 2 {
		row := model.SupportCoverageConversationAnalysis{
			ID: uuid.NewString(), WorkspaceID: ws, RunID: uuid.NewString(), ConversationID: thread,
			HasGap: true, Status: model.SupportCoverageConversationAnalysisStatusAnalyzed,
			GapKind: "content", GapCategory: model.SupportCoverageGapCategoryKnowledge, TranscriptHash: uuid.NewString(),
			AnalyzerVersion: coverageAnalyzerVersion, CustomerNeed: "Turn off renewal", CanonicalTitle: "Turn off renewal",
			Confidence: .95, RawOutput: json.RawMessage(`{}`), CreatedAt: now.Add(time.Duration(i) * time.Minute),
		}
		if err := analyses.RecordConversationAnalysis(ctx, &row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	start := make(chan struct{})
	results := make(chan error, 8)
	for i := range cap(results) {
		go func() {
			<-start
			_, err := analyzer.materializeAnalyses(ctx, ws, []model.SupportCoverageConversationAnalysis{rows[i%len(rows)]})
			results <- err
		}()
	}
	close(start)
	for range cap(results) {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	for _, test := range []struct {
		q    string
		want int64
	}{
		{"SELECT count(*) FROM support_coverage_gaps WHERE workspace_id = ?", 1},
		{"SELECT SUM(evidence_count) FROM support_coverage_gaps WHERE workspace_id = ?", 1},
		{"SELECT count(*) FROM support_coverage_observation_revisions WHERE workspace_id = ?", 2},
		{"SELECT count(DISTINCT evidence_id) FROM support_coverage_observation_revisions WHERE workspace_id = ?", 1},
		{"SELECT count(*) FROM support_coverage_conversation_analyses WHERE workspace_id = ? AND gap_id IS NOT NULL", 2},
	} {
		var got int64
		if err := db.Raw(test.q, ws).Scan(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got != test.want {
			t.Errorf("%s = %d, want %d", test.q, got, test.want)
		}
	}
	if _, err := analyzer.materializeAnalyses(ctx, uuid.NewString(), rows); err == nil {
		t.Fatal("cross-workspace analysis accepted")
	}

	// A new revision must respect the same audience check as the first
	// insert, even if the original conversation already has evidence.
	var existing model.SupportGapEvidence
	if err := db.Where("workspace_id=?", ws).Take(&existing).Error; err != nil {
		t.Fatal(err)
	}
	other := uuid.NewString()
	seedCoverageRunConversation(t, db, ws, other, 2, now)
	if err := repo.CreateEvidence(ctx, &model.SupportGapEvidence{
		ID: uuid.NewString(), ConversationID: &other, WorkspaceID: ws, GapID: existing.GapID, EvidenceType: model.SupportEventHumanReplyAfterAI, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	version, err := repo.ObservationVersion(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	var gap model.SupportCoverageGap
	if err := db.Where("workspace_id=? AND id=?", ws, existing.GapID).Take(&gap).Error; err != nil {
		t.Fatal(err)
	}
	write := repository.CoverageObservationWrite{Version: version, Analysis: rows[0], Target: gap, Evidence: existing, IssueKey: "primary", Fingerprint: "later-revision"}
	if err := db.Exec("UPDATE support_conversations SET mailbox_id=? WHERE workspace_id=? AND id=?", uuid.NewString(), ws, other).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.LinkObservation(ctx, write); !errors.Is(err, repository.ErrCoverageCandidatesChanged) {
		t.Fatalf("reused a previous observation after an inbox move: %v", err)
	}
	if current, err := repo.ObservationVersion(ctx, ws); err != nil || current != version {
		t.Fatal("moved evidence changed the revision history")
	}
	if err := db.Exec("UPDATE support_conversations SET mailbox_id=NULL WHERE workspace_id=? AND id=?", ws, other).Error; err != nil {
		t.Fatal(err)
	}
	if link, err := repo.LinkObservation(ctx, write); err != nil || link.Created || link.Inserted {
		t.Fatalf("could not resume the existing observation: %+v / %v", link, err)
	}
}

type mixedCoverageEmbeddings struct{}

func (mixedCoverageEmbeddings) CreateEmbeddings(_ context.Context, _ llm.EmbeddingRequest) (*llm.EmbeddingResponse, error) {
	valid := make([]float32, coverageEmbeddingDimensions)
	valid[0] = 1
	invalid := slices.Clone(valid)
	invalid[0] = float32(math.NaN())
	return &llm.EmbeddingResponse{Vectors: [][]float32{{1, 2}, invalid, make([]float32, coverageEmbeddingDimensions), valid}}, nil
}

func TestCoverageMaterializationPostgresIsolatesMalformedEmbeddings(t *testing.T) {
	ctx := context.Background()
	db := openCoverageRunPostgres(t)
	now, ws := time.Now().UTC(), uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	analyses := repository.NewSupportCoverageAnalysisRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), analyses).
		SetEmbeddingProvider(mixedCoverageEmbeddings{}, "")
	for i, need := range []string{"Change delivery date", "Recover a receipt", "Order status", "Cancel an order"} {
		thread := uuid.NewString()
		seedCoverageRunConversation(t, db, ws, thread, i+1, now)
		if err := analyses.RecordConversationAnalysis(ctx, &model.SupportCoverageConversationAnalysis{
			ID: uuid.NewString(), WorkspaceID: ws, RunID: uuid.NewString(), ConversationID: thread,
			HasGap: true, Status: model.SupportCoverageConversationAnalysisStatusAnalyzed,
			GapKind: "content", GapCategory: model.SupportCoverageGapCategoryKnowledge, TranscriptHash: uuid.NewString(),
			AnalyzerVersion: coverageAnalyzerVersion, CustomerNeed: need, CanonicalTitle: need,
			Confidence: .9, RawOutput: json.RawMessage(`{}`), CreatedAt: now.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := analyzer.materializePendingFindings(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	if result.NewGapsCreated != 4 || result.EvidenceInserted != 4 || result.MissingEmbeddings != 3 || result.EmbeddingsCreated != 1 {
		t.Fatalf("unexpected materialization: %+v", result)
	}
	var rows, embedded int
	if err := db.Raw(`SELECT count(*) AS rows, count(g.embedding) AS embedded FROM support_coverage_gaps g
		JOIN support_coverage_conversation_analyses a ON a.workspace_id=g.workspace_id AND a.gap_id=g.id
		WHERE g.workspace_id=? AND (g.embedding IS NULL) = (a.embedding IS NULL)`, ws).Row().Scan(&rows, &embedded); err != nil || rows != 4 || embedded != 1 {
		t.Fatalf("saved rows=%d embedded=%d err=%v", rows, embedded, err)
	}
}

func TestCoverageDiscoveryPostgresResumesQuietWorkspaces(t *testing.T) {
	ctx := context.Background()
	db := openCoverageRunPostgres(t)
	now := time.Now().UTC()
	old := now.Add(-2 * coverageAnalysisBootstrapWindow)
	gaps := repository.NewSupportCoverageRepository(db)
	analyses := repository.NewSupportCoverageAnalysisRepository(db)
	judge := &needMatchLLM{match: true}
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(gaps, analyses).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db)).
		SetDuplicateChecker(NewSupportCoverageClusterRebuildService(gaps, nil, "").SetNeedJudge(judge))
	unlinked, queued, ignored := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, ws := range []string{unlinked, queued, ignored} {
		seedCoverageRunWorkspace(t, db, ws)
	}
	for _, ws := range []string{unlinked, ignored} {
		thread := uuid.NewString()
		seedCoverageRunConversation(t, db, ws, thread, 1, old)
		if err := analyses.RecordConversationAnalysis(ctx, &model.SupportCoverageConversationAnalysis{
			ID: uuid.NewString(), WorkspaceID: ws, RunID: uuid.NewString(), ConversationID: thread,
			HasGap: true, Status: model.SupportCoverageConversationAnalysisStatusAnalyzed,
			GapKind: "content", GapCategory: model.SupportCoverageGapCategoryKnowledge, TranscriptHash: uuid.NewString(),
			AnalyzerVersion: coverageAnalyzerVersion, CustomerNeed: "Invoice history", CanonicalTitle: "Invoice history",
			Confidence: coverageGapMinConfidence, RawOutput: json.RawMessage(`{}`), CreatedAt: old,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("UPDATE support_conversations SET status=? WHERE workspace_id=?", model.SupportConversationStatusSpam, ignored).Error; err != nil {
		t.Fatal(err)
	}
	left, right := uuid.NewString(), uuid.NewString()
	for _, id := range []string{left, right} {
		if err := db.Omit("Embedding").Create(&model.SupportCoverageGap{
			ID: id, WorkspaceID: queued, DedupeKey: id, Title: "Edit a reservation", FirstSeenAt: old, LastSeenAt: old,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if created, err := gaps.UpsertMergeSuggestion(ctx, &model.SupportCoverageGapMergeSuggestion{
		WorkspaceID: queued, SourceGapID: left, TargetGapID: right,
	}); err != nil || !created {
		t.Fatalf("seed duplicate pair: %v", err)
	}
	checkDiscovery := func(pending bool) {
		t.Helper()
		ids, err := analyzer.ListWorkspacesForDailyAnalysis(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(ids, unlinked) != pending || slices.Contains(ids, queued) != pending || slices.Contains(ids, ignored) {
			t.Fatalf("pending=%t: found unlinked=%t queued=%t spam=%t", pending, slices.Contains(ids, unlinked), slices.Contains(ids, queued), slices.Contains(ids, ignored))
		}
	}
	checkDiscovery(true)
	for _, ws := range []string{unlinked, queued} {
		if err := analyzer.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-12*time.Hour), now); err != nil {
			t.Fatal(err)
		}
	}
	checkDiscovery(false)
	var linked int64
	if err := db.Model(&model.SupportCoverageConversationAnalysis{}).Where("workspace_id=? AND gap_id IS NOT NULL", unlinked).Count(&linked).Error; err != nil || linked != 1 {
		t.Fatalf("linked=%d err=%v", linked, err)
	}
	var review int64
	if err := db.Model(&model.SupportCoverageGapMergeSuggestion{}).Where("workspace_id=? AND status=? AND review_required", queued, model.SupportCoverageMergeSuggestionStatusPending).Count(&review).Error; err != nil || review != 1 || judge.calls != 1 {
		t.Fatalf("review=%d judge calls=%d err=%v", review, judge.calls, err)
	}
}

func TestCoverageCandidateSearchPostgresAppliesScopeBeforeRanking(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	ws, source, otherInbox := uuid.NewString(), uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	seedCoverageRunWorkspace(t, db, ws)
	seedCoverageRunConversation(t, db, ws, source, 1, now)
	repo := repository.NewSupportCoverageRepository(db)
	vector := make([]float32, 1536)
	vector[0] = 1
	finding := coverageMaterializedFinding{Analysis: model.SupportCoverageConversationAnalysis{
		WorkspaceID: ws, ID: uuid.NewString(), ConversationID: source, GapKind: "content",
		GapCategory: model.SupportCoverageGapCategoryKnowledge, CustomerNeed: "Update my delivery address",
	}, Vector: vector}
	// Put more than a page of higher-scoring results outside the source
	// inbox. None can count toward the shortlist or enter the request.
	var target string
	for i := range 70 {
		thread := uuid.NewString()
		seedCoverageRunConversation(t, db, ws, thread, i+2, now)
		embedding, need := vector, "Other inbox"
		id := uuid.NewString()
		if i == 69 {
			// Sort this result last to exercise the cursor even with random IDs.
			id = "ffffffff-ffff-4fff-bfff-" + id[24:]
			target = id
			embedding = make([]float32, 1536)
			embedding[0], embedding[1] = .8, .6
			need = "Edit    my shipping address"
		} else if err := db.Exec("UPDATE support_conversations SET mailbox_id=? WHERE workspace_id=? AND id=?", otherInbox, ws, thread).Error; err != nil {
			t.Fatal(err)
		}
		if _, _, err := repo.UpsertOpenGapByDedupeKeyNoBump(ctx, &model.SupportCoverageGap{
			ID: id, WorkspaceID: ws, DedupeKey: id, GapKind: "content", GapCategory: model.SupportCoverageGapCategoryKnowledge,
			Title: "Delivery settings", FirstSeenAt: now, LastSeenAt: now, Embedding: coverageVectorLiteral(embedding),
			EmbeddingProvider: coverageEmbeddingProviderName, EmbeddingModel: coverageDefaultEmbeddingModel,
			EmbeddingVersion: coverageGapEmbeddingVersion, EmbeddingDimensions: len(embedding), EmbeddingTextHash: id,
		}); err != nil {
			t.Fatal(err)
		}
		metadata, err := json.Marshal(map[string]string{"customer_need": need})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateEvidence(ctx, &model.SupportGapEvidence{
			ID: uuid.NewString(), ConversationID: &thread, WorkspaceID: ws, GapID: id, EvidenceType: model.SupportCoverageGapSourceDailyConversationAnalysis,
			SourceKey: uuid.NewString(), Metadata: metadata, CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(t *testing.T, closed bool) {
		t.Helper()
		judge := &scriptedSupportPlannerLLM{responses: []llm.ChatResponse{{Content: `{"match_id":"` + target + `","confidence":0.95}`}}}
		analyzer := NewSupportCoverageDailyAnalyzer(judge, "", "").SetCoverageRepositories(repo, repository.NewSupportCoverageAnalysisRepository(db))
		match := analyzer.matchExistingMaterializedGap
		if closed {
			match = analyzer.matchRecentClosedMaterializedGap
		}
		got, err := match(ctx, ws, finding)
		if err != nil {
			t.Fatal(err)
		}
		if got == nil || got.ID != target || len(judge.requests) != 1 {
			t.Fatalf("wanted eligible match and one call, matched=%t calls=%d", got != nil, len(judge.requests))
		}
		var input struct {
			Candidates []struct {
				ID string `json:"id"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal([]byte(judge.requests[0].Messages[0].Content), &input); err != nil {
			t.Fatal(err)
		}
		if len(input.Candidates) != 1 || input.Candidates[0].ID != target {
			t.Fatalf("ineligible candidate reached the judge: %+v", input.Candidates)
		}
	}
	t.Run("open", func(t *testing.T) { check(t, false) })
	if err := db.Exec("UPDATE support_coverage_gaps SET status=?, closed_at=? WHERE workspace_id=?", model.SupportCoverageGapStatusDone, now, ws).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("done", func(t *testing.T) { check(t, true) })
	if err := db.Exec("UPDATE support_coverage_gaps SET embedding=NULL, embedding_dimensions=0 WHERE workspace_id=? AND id=?", ws, target).Error; err != nil {
		t.Fatal(err)
	}
	finding.Analysis.CustomerNeed = "EDIT my shipping address"
	t.Run("exact need without stored vector", func(t *testing.T) { check(t, true) })
	finding.Vector = nil
	t.Run("no vectors", func(t *testing.T) { check(t, true) })
}

func TestCoveragePairsPostgresLeasesAndHumanOverride(t *testing.T) {
	db := openCoverageRunPostgres(t)
	repo := repository.NewSupportCoverageRepository(db)
	ctx := context.Background()
	ws := uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	now := time.Now().UTC()
	left, right := uuid.NewString(), uuid.NewString()
	for _, id := range []string{left, right} {
		_, _, err := repo.UpsertOpenGapByDedupeKeyNoBump(ctx, &model.SupportCoverageGap{ID: id, WorkspaceID: ws, DedupeKey: id, Title: "Scope", FirstSeenAt: now, LastSeenAt: now, Metadata: json.RawMessage(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
	}
	pair := &model.SupportCoverageGapMergeSuggestion{WorkspaceID: ws, SourceGapID: left, TargetGapID: right}
	if ok, err := repo.UpsertMergeSuggestion(ctx, pair); err != nil || !ok {
		t.Fatalf("seed: %v", err)
	}
	expired, err := repo.ClaimCoveragePair(ctx, ws, now.Add(-4*time.Minute))
	if err != nil || expired == nil {
		t.Fatalf("expired: %v", err)
	}
	current, err := repo.ClaimCoveragePair(ctx, ws, now)
	if err != nil || current == nil {
		t.Fatalf("active: %v", err)
	}
	if another, err := repo.ClaimCoveragePair(ctx, ws, now); err != nil || another != nil {
		t.Fatalf("duplicate lease: %v", err)
	}
	if err := repo.DeferCoveragePair(ctx, *expired, true); err == nil {
		t.Fatal("expired lease accepted")
	}
	if err := repo.ResolveCoveragePair(ctx, ws, current.ID, uuid.NewString(), nil, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeferCoveragePair(ctx, *current, false); err == nil {
		t.Fatal("worker replaced reviewer decision")
	}
	if err := repo.ResolveCoveragePair(ctx, ws, current.ID, uuid.NewString(), nil, true); err == nil {
		t.Fatal("stale reviewer overrode exclusion")
	}
	if n, err := repo.CountPendingMergeSuggestions(ctx, ws); err != nil || n != 0 {
		t.Fatalf("pending: %d / %v", n, err)
	}
}
