//go:build integration

package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/temporalapp"
	"gorm.io/gorm"
)

func rebuildFixture(t *testing.T) (*gorm.DB, string, *SupportCoverageDailyAnalyzer, *conversationScriptedLLM) {
	t.Helper()
	db := openCoverageRunPostgres(t)
	ws := uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	provider := &conversationScriptedLLM{failing: make(map[string]bool)}
	analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "").
		SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db)).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db)).
		SetEmbeddingProvider(fixedCoverageEmbeddings{}, "")
	return db, ws, analyzer, provider
}
func completeTestRebuild(t *testing.T, a *SupportCoverageDailyAnalyzer, run *model.ImprovementRebuild) *model.ImprovementRebuildPreview {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		done, err := a.RebuildImprovementBatch(ctx, temporalapp.ImprovementRebuildInput{WorkspaceID: run.WorkspaceID, ID: run.ID, Generation: run.Generation})
		if err != nil {
			t.Fatal(err)
		}
		if done {
			page, err := a.coverageRepo.RebuildPreview(ctx, run.WorkspaceID, 1, "")
			if err != nil {
				t.Fatal(err)
			}
			return page
		}
	}
	t.Fatal("job didn't stop")
	return nil
}

func TestImprovementRebuildPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	old, newer := uuid.NewString(), uuid.NewString()
	now := time.Now().UTC().Truncate(time.Second)
	seedCoverageRunConversation(t, db, ws, newer, 2, now.Add(-3*time.Hour))
	seedCoverageRunConversation(t, db, ws, old, 1, now.AddDate(-1, 0, 0))
	seedCoverageRunConversation(t, db, ws, uuid.NewString(), 3, now)
	if err := a.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	var original model.SupportCoverageGap
	if err := db.Where("workspace_id=? AND status='open'", ws).Take(&original).Error; err != nil {
		t.Fatal(err)
	}
	provider.failing[newer] = true
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString()); !errors.Is(err, repository.ErrRebuildChanged) {
		t.Fatalf("duplicate run %v", err)
	}
	failed := completeTestRebuild(t, a, run)
	if failed.Run.Status != "failed" || failed.Run.Processed != 1 || failed.Run.Total != 2 {
		t.Fatalf("oldest-first checkpoint %+v", failed.Run)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 1, false); !errors.Is(err, repository.ErrRebuildChanged) {
		t.Fatalf("applied failed preview %v", err)
	}
	provider.failing[newer] = false
	if err := repo.ChangeImprovementRebuild(ctx, *failed.Run, "resume"); err != nil {
		t.Fatal(err)
	}
	run.Generation++
	page := completeTestRebuild(t, a, run)
	if page.Run.Status != "ready" || page.Run.Added != 1 || page.Run.Retired != 1 || page.Total != 2 || len(page.Items) != 2 || page.Items[0].Conversations != 2 {
		t.Fatalf("preview %+v %+v", page.Run, page.Items)
	}
	archived, err := repo.RebuildPreview(ctx, ws, 1, "archive")
	if err != nil || archived.Total != 1 || len(archived.Items) != 1 || archived.Items[0].ID != original.ID {
		t.Fatalf("archived view %+v %v", archived, err)
	}
	if archived.Items[0].Reason == "" || archived.Outdated {
		t.Fatal("expected current archive decision with a reason")
	}
	owner := authorization.Actor{WorkspaceID: ws, Role: model.RoleOwner, UserID: uuid.NewString(), WorkspaceMemberID: uuid.NewString()}
	for _, entry := range page.Items {
		sources, err := repo.RebuildSources(ctx, owner, run.ID, 2, entry.ID, 1)
		if err != nil || len(sources) != entry.Conversations || sources[0].ID != newer || sources[0].Number != 2 || sources[0].Subject == "" {
			t.Fatalf("incorrect source conversations %+v %v", sources, err)
		}
	}
	if _, err := repo.RebuildSources(ctx, owner, run.ID, 1, page.Items[0].ID, 1); !errors.Is(err, repository.ErrRebuildChanged) {
		t.Fatalf("wrong generation could read evidence: %v", err)
	}
	owner.WorkspaceID = uuid.NewString()
	if _, err := repo.RebuildSources(ctx, owner, run.ID, 2, page.Items[0].ID, 1); !errors.Is(err, repository.ErrRebuildChanged) {
		t.Fatalf("wrong workspace could read evidence: %v", err)
	}
	var live []model.SupportCoverageGap
	check := func(id string, expected int) {
		t.Helper()
		if err := db.Where("workspace_id=? AND status='open'", ws).Find(&live).Error; err != nil {
			t.Fatal(err)
		}
		if len(live) != 1 || live[0].ID != id || live[0].EvidenceCount != expected {
			t.Fatalf("wrong active queue: count %d want id %s and %d evidence", len(live), id, expected)
		}
	}
	check(original.ID, 1)
	if err := repo.PublishImprovementRebuild(ctx, uuid.NewString(), run.ID, 2, false); !errors.Is(err, repository.ErrRebuildChanged) {
		t.Fatalf("cross workspace %v", err)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 1, false); !errors.Is(err, repository.ErrRebuildChanged) {
		t.Fatalf("old generation %v", err)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	check(page.Items[0].ID, 2)
	if live[0].Embedding == "" || live[0].FirstSeenAt.After(now.AddDate(0, -11, 0)) {
		t.Fatal("missed original timeline or embedding")
	}
	if err := a.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	check(page.Items[0].ID, 2)
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	check(original.ID, 1)
}

func TestImprovementRebuildReopenedPostgres(t *testing.T) {
	db, ws, a, _ := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	old := uuid.NewString()
	now := time.Now().UTC().Truncate(time.Second)
	seedCoverageRunConversation(t, db, ws, old, 1, now.AddDate(-1, 0, 0))
	if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,system_event_type,content,created_at)
 VALUES (gen_random_uuid(),?,?,'system','system',?,'Resolved',?),(gen_random_uuid(),?,?,'customer','reply',NULL,'I need to reconnect this account again. How do I do that.',?)`, ws, old, model.SystemEventResolved, now.AddDate(0, -6, 0), ws, old, now.Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	page := completeTestRebuild(t, a, run)
	if page.Run.Status != "ready" || page.Run.Total != 2 || page.Run.Added != 1 || page.Items[0].Conversations != 1 {
		t.Fatalf("unexpected preview %+v", page.Run)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 1, false); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int64{"support_coverage_observation_revisions": 2, "support_gap_evidence": 1, "support_coverage_conversation_analyses": 2} {
		var count int64
		if err := db.Table(table).Where("workspace_id=?", ws).Count(&count).Error; err != nil || count != want {
			t.Fatalf("%s count %d want %d %v", table, count, want, err)
		}
	}
}
func TestImprovementRebuildStaleAndProtectedPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	thread := uuid.NewString()
	now := time.Now().UTC().Truncate(time.Second)
	seedCoverageRunConversation(t, db, ws, thread, 1, now.Add(-3*time.Hour))
	if err := a.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	var original model.SupportCoverageGap
	if err := db.Where("workspace_id=? AND status='open'", ws).Take(&original).Error; err != nil {
		t.Fatal(err)
	}
	seedCoverageRunConversation(t, db, ws, uuid.NewString(), 2, now.Add(-2*time.Hour))
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	page := completeTestRebuild(t, a, run)
	if page.Run.Retired != 1 {
		t.Fatalf("expected replacement %+v", page.Run)
	}
	if err := db.Exec("UPDATE support_conversations SET linked_task_id=? WHERE workspace_id=? AND id=?", uuid.NewString(), ws, thread).Error; err != nil {
		t.Fatal(err)
	}
	stale, err := repo.RebuildPreview(ctx, ws, 1, "archive")
	if err != nil || !stale.Outdated || len(stale.Items) != 0 || stale.Total != 0 {
		t.Fatalf("old totals shown for changed work %+v %v", stale, err)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 1, false); !errors.Is(err, repository.ErrRebuildOutdated) {
		t.Fatalf("accepted stale approval %v", err)
	}
	calls := len(provider.models)
	if err := repo.ChangeImprovementRebuild(ctx, *page.Run, "refresh"); err != nil {
		t.Fatal(err)
	}
	run.Generation++
	page = completeTestRebuild(t, a, run)
	if page.Run.Status != "ready" || page.Run.Added != 0 || page.Run.Preserved != 1 || page.Run.Retired != 0 || len(provider.models) != calls {
		t.Fatalf("protected %+v %+v", page.Run, page.Items)
	}
	if len(page.Items) == 0 || page.Items[0].MatchedID != original.ID || page.Items[0].MatchedTitle != original.Title {
		t.Fatal("review must identify the existing improvement receiving the evidence")
	}
	kept, err := repo.RebuildPreview(ctx, ws, 1, "keep")
	if err != nil || kept.Outdated || len(kept.Items) != 1 || !strings.Contains(kept.Items[0].Reason, "task") {
		t.Fatalf("missing linked task reason %+v %v", kept, err)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	var gap model.SupportCoverageGap
	if err := db.Where("id=?", original.ID).Take(&gap).Error; err != nil || gap.Status != "open" || gap.EvidenceCount != 2 {
		t.Fatalf("preserved state %s count %d %v", gap.Status, gap.EvidenceCount, err)
	}
	if err := db.Exec("UPDATE support_coverage_gaps SET status='done',closed_at=now() WHERE id=?", original.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 2, true); !errors.Is(err, repository.ErrRebuildOutdated) {
		t.Fatalf("unsafe undo %v", err)
	}
}

func TestImprovementRebuildDiscardPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	empty := completeTestRebuild(t, a, run)
	if empty.Run.Status != "ready" || empty.Total != 0 {
		t.Fatal("empty workspace")
	}
	if err := repo.ChangeImprovementRebuild(ctx, *run, "discard"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i := 1; i <= 3; i++ {
		seedCoverageRunConversation(t, db, ws, uuid.NewString(), i, now.Add(-10*time.Hour))
	}
	if err := db.Exec("UPDATE support_conversations SET status=CASE display_id WHEN 1 THEN 'spam' ELSE 'open' END WHERE workspace_id=?", ws).Error; err != nil {
		t.Fatal(err)
	}
	other, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ChangeImprovementRebuild(ctx, *other, "discard"); err != nil {
		t.Fatal(err)
	}
	if got := completeTestRebuild(t, a, other); got.Run != nil {
		t.Fatal("discarded run visible")
	}
	third, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if got := completeTestRebuild(t, a, third); got.Run.Total != 0 || len(provider.models) > 0 {
		t.Fatal("included spam or active thread")
	}
}

// Simulate the stricter ignore comparison independently of the broader
// grouping judge so both general decisions and one-off exceptions are tested.
type rebuildIgnoreProvider struct {
	*conversationScriptedLLM
	checks       int
	appliesToAll bool
}

func (p *rebuildIgnoreProvider) ChatCompletion(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	if strings.Contains(req.SystemPrompt, "ignore a specific improvement") {
		p.checks++
		answer := ignoredRepeatAnswer
		if !p.appliesToAll && p.checks > 1 {
			answer = strings.Replace(answer, `"reason_applies":true`, `"reason_applies":false`, 1)
		}
		return &llm.ChatResponse{Content: answer}, nil
	}
	return p.conversationScriptedLLM.ChatCompletion(ctx, req)
}
func TestImprovementRebuildIgnoreAppliesToOneReportPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	now := time.Now().UTC().Truncate(time.Second)
	seedCoverageRunConversation(t, db, ws, uuid.NewString(), 1, now.Add(-4*time.Hour))
	if err := a.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	var original model.SupportCoverageGap
	if err := db.Where("workspace_id=? AND status='open'", ws).Take(&original).Error; err != nil {
		t.Fatal(err)
	}
	reason := "One customer exception"
	if err := repo.MarkGapRejected(ctx, ws, original.ID, uuid.NewString(), &reason); err != nil {
		t.Fatal(err)
	}
	seedCoverageRunConversation(t, db, ws, uuid.NewString(), 2, now.Add(-2*time.Hour))
	judge := &rebuildIgnoreProvider{conversationScriptedLLM: provider}
	a.llmProvider = judge
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	page := completeTestRebuild(t, a, run)
	if page.Run.Status != "ready" || page.Run.Added != 1 || page.Run.Groups != 2 || page.Run.Retired != 0 || judge.checks != 2 {
		t.Fatalf("group hid an unrelated report: %d checks %+v", judge.checks, page.Run)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); err != nil {
		t.Fatal(err)
	}
	var ignored model.SupportCoverageGap
	if err := db.Where("workspace_id=? AND id=?", ws, original.ID).Take(&ignored).Error; err != nil || ignored.Status != "rejected" || ignored.EvidenceCount != 1 || derefString(ignored.RejectionReason) != reason {
		t.Fatalf("ignored history changed: %v", err)
	}
}
func TestImprovementRebuildNoLongerActionablePostgres(t *testing.T) {
	for _, disposition := range []string{"untouched", "draft", "resolved"} {
		t.Run(disposition, func(t *testing.T) {
			db, ws, a, _ := rebuildFixture(t)
			repo := a.coverageRepo
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			thread := uuid.NewString()
			seedCoverageRunConversation(t, db, ws, thread, 1, now.Add(-4*time.Hour))
			if err := a.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now); err != nil {
				t.Fatal(err)
			}
			var old model.SupportCoverageGap
			if err := db.Where("workspace_id=? AND status='open'", ws).Take(&old).Error; err != nil {
				t.Fatal(err)
			}
			switch disposition {
			case "draft":
				if _, err := repo.CreateActiveDraftSuggestion(ctx, &model.SupportGapSuggestion{WorkspaceID: ws, GapID: old.ID, Status: "draft", Title: "Update billing information", SuggestionType: "create_article"}); err != nil {
					t.Fatal(err)
				}
			case "resolved":
				user := uuid.NewString()
				if err := db.Exec("INSERT INTO users (id,email,full_name,password_hash) VALUES (?,?,'Reviewer','fixture')", user, user+"@example.test").Error; err != nil {
					t.Fatal(err)
				}
				if err := repo.ResolveImprovement(ctx, ws, user, old.ID); err != nil {
					t.Fatal(err)
				}
			}
			a.llmProvider = &scriptedSupportPlannerLLM{responses: []llm.ChatResponse{{Content: `{"is_support_query":true,"conversation_type":"support_query","classification_reason":"support question","has_gap":false,"gap_kind":"","gap_category":"","canonical_title":"","customer_need":"Billing help","ai_failure":"","human_resolution":"","decision_reason":"Covered by current knowledge","search_query":"","should_run_retrieval":false,"recommended_fixes":[],"confidence":0.9}`}}}
			run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
			if err != nil {
				t.Fatal(err)
			}
			got := completeTestRebuild(t, a, run)
			if got.Run.Status != "ready" || got.Run.Added != 0 || got.Run.Processed != 1 {
				t.Fatalf("incomplete %+v", got.Run)
			}
			if disposition != "untouched" {
				if got.Run.Retired != 0 || (disposition == "draft" && got.Run.Preserved != 1) {
					t.Fatalf("lost previous work %+v", got.Run)
				}
				return
			}
			if got.Run.Retired != 1 {
				t.Fatalf("stale item retained %+v", got.Run)
			}
			if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); err != nil {
				t.Fatal(err)
			}
			var archived model.SupportCoverageGap
			if err := db.Where("id=?", old.ID).Take(&archived).Error; err != nil || archived.Status != "archived_v1" || archived.ClosedAt != nil {
				t.Fatalf("archival incorrectly recorded as a resolution %v", err)
			}
			if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, true); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestImprovementRebuildIsolationAndChangedMessagesPostgres(t *testing.T) {
	db, ws, a, _ := rebuildFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for i := 1; i <= 2; i++ {
		seedCoverageRunConversation(t, db, ws, uuid.NewString(), i, now.Add(-time.Duration(i)*time.Hour))
	}
	if err := db.Exec("UPDATE support_conversations SET mailbox_id=gen_random_uuid() WHERE workspace_id=?", ws).Error; err != nil {
		t.Fatal(err)
	}
	repo := a.coverageRepo
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	page := completeTestRebuild(t, a, run)
	if page.Run.Status != "ready" || page.Run.Added != 2 {
		t.Fatalf("combined different mailboxes %+v", page.Run)
	}
	if err := db.Exec(`UPDATE support_messages SET updated_at=now(),content='Redacted' WHERE workspace_id=? AND conversation_id IN
  (SELECT id FROM support_conversations WHERE workspace_id=? AND display_id=1)`, ws, ws).Error; err != nil {
		t.Fatal(err)
	}
	stale, err := repo.RebuildPreview(ctx, ws, 1, "findings")
	if err != nil || !stale.Outdated || stale.Total != 0 || len(stale.Items) != 0 {
		t.Fatalf("stale source shown in preview %+v %v", stale, err)
	}
	if _, err := repo.RebuildSources(ctx, authorization.Actor{WorkspaceID: ws, Role: model.RoleOwner}, run.ID, 1, page.Items[0].ID, 1); !errors.Is(err, repository.ErrRebuildOutdated) {
		t.Fatalf("source links exposed on obsolete run %v", err)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 1, false); !errors.Is(err, repository.ErrRebuildOutdated) {
		t.Fatalf("stale transcript published %v", err)
	}
	if err := repo.ChangeImprovementRebuild(ctx, *page.Run, "refresh"); err != nil {
		t.Fatal(err)
	}
	run.Generation++
	page = completeTestRebuild(t, a, run)
	if page.Run.Status != "ready" || page.Run.Added != 1 || page.Run.Excluded != 1 {
		t.Fatalf("stale transcript after refresh %+v", page.Run)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); err != nil {
		t.Fatal(err)
	}
}
func TestImprovementRebuildConfirmedRepeatsStayIgnoredPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	now := time.Now().UTC().Truncate(time.Second)
	seedCoverageRunConversation(t, db, ws, uuid.NewString(), 1, now.Add(-4*time.Hour))
	if err := a.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	var original model.SupportCoverageGap
	if err := db.Where("workspace_id=? AND status='open'", ws).Take(&original).Error; err != nil {
		t.Fatal(err)
	}
	// An optional explanation is not required for a repeat to remain ignored.
	if err := repo.MarkGapRejected(ctx, ws, original.ID, uuid.NewString(), nil); err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 3; i++ {
		seedCoverageRunConversation(t, db, ws, uuid.NewString(), i, now.Add(-time.Duration(i)*time.Hour))
	}
	a.llmProvider = &rebuildIgnoreProvider{conversationScriptedLLM: provider, appliesToAll: true}
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	preview := completeTestRebuild(t, a, run)
	if preview.Run.Status != "ready" || preview.Run.Added != 0 || preview.Run.Groups != 1 || len(preview.Items) != 1 || preview.Items[0].Action != "ignored" || preview.Items[0].Conversations != 3 {
		t.Fatalf("confirmed repeats resurfaced %+v %+v", preview.Run, preview.Items)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); err != nil {
		t.Fatal(err)
	}
	checkIgnored := func(want int) {
		t.Helper()
		var gaps []model.SupportCoverageGap
		if err := db.Where("workspace_id=? AND status IN ('open','rejected')", ws).Find(&gaps).Error; err != nil {
			t.Fatal(err)
		}
		if len(gaps) != 1 || gaps[0].ID != original.ID || gaps[0].Status != "rejected" || gaps[0].EvidenceCount != want {
			t.Fatalf("wanted only the original ignored issue with %d conversations, got %d rows", want, len(gaps))
		}
	}
	checkIgnored(3)
	// A repeat arriving after approval should find the same ignored origin.
	seedCoverageRunConversation(t, db, ws, uuid.NewString(), 4, now.Add(-time.Hour))
	if err := a.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-24*time.Hour), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	checkIgnored(4)
}

func TestImprovementRebuildAutomatedReportPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-2 * time.Hour)
	id := uuid.NewString()
	if err := db.Exec(`INSERT INTO support_conversations (id,workspace_id,display_id,subject,channel,customer_email,status,updated_at,created_at,resolved_at)
	VALUES (?,?,1,'Report Domain: example.org Submitter: example.net Report-ID: 9','email','dmarc-noreply@example.net','resolved',?,?,?)`, id, ws, at, at, at).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at)
	VALUES (gen_random_uuid(),?,?,'customer','reply','DMARC data is attached',?)`, ws, id, at).Error; err != nil {
		t.Fatal(err)
	}
	pitch := uuid.NewString()
	if err := db.Exec(`INSERT INTO support_conversations (id,workspace_id,display_id,subject,channel,status,updated_at,created_at,resolved_at)
	VALUES (?,?,2,'Placement','email','resolved',?,?,?)`, pitch, ws, at, at.Add(-time.Hour), at).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at)
	VALUES (gen_random_uuid(),?,?,'customer','reply',?,?),
	(gen_random_uuid(),?,?,'ai','reply','Routing to the team',?)`, ws, pitch,
		"What are your rates for a guest post on your site?", at.Add(-time.Minute), ws, pitch, at).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.RunWorkspaceDailyAnalysis(ctx, ws, at.Add(-time.Hour), at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var analysis model.SupportCoverageConversationAnalysis
	if err := db.Where("workspace_id=? AND conversation_id=?", ws, id).Take(&analysis).Error; err != nil || analysis.IsSupportQuery || analysis.ConversationType != "transactional" {
		t.Fatalf("daily report classification %s %v", analysis.ConversationType, err)
	}
	var outreach model.SupportCoverageConversationAnalysis
	if err := db.Where("workspace_id=? AND conversation_id=?", ws, pitch).Take(&outreach).Error; err != nil || outreach.IsSupportQuery || outreach.ConversationType != "cold_outreach" {
		t.Fatalf("daily placement classification %s %v", outreach.ConversationType, err)
	}
	run, err := a.coverageRepo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	preview := completeTestRebuild(t, a, run)
	if preview.Run.Processed != 2 || preview.Run.Groups != 0 || preview.Total != 0 || preview.Outdated || len(provider.models) != 0 {
		t.Fatalf("report reached analysis %+v calls %d", preview.Run, len(provider.models))
	}
	// A no-change preview must not replace the previous undo point.
	if err := a.coverageRepo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); !errors.Is(err, repository.ErrRebuildChanged) {
		t.Fatalf("published an empty preview: %v", err)
	}
	if err := a.coverageRepo.ChangeImprovementRebuild(ctx, *preview.Run, "discard"); err != nil {
		t.Fatal(err)
	}
	seedCoverageRunConversation(t, db, ws, uuid.NewString(), 3, at.Add(time.Minute))
	run, err = a.coverageRepo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	preview = completeTestRebuild(t, a, run)
	if preview.Run.Groups != 1 || len(provider.models) != 1 {
		t.Fatalf("unexpected support groups or calls %+v", preview.Run)
	}
	if err := a.coverageRepo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); err != nil {
		t.Fatal(err)
	}
	var skipped int64
	err = db.Table("support_coverage_conversation_analyses a").
		Joins("JOIN support_coverage_analysis_runs r ON r.workspace_id=a.workspace_id AND r.id=a.run_id").
		Where("a.workspace_id=? AND r.metadata->>'rebuild_id'=? AND a.status='skipped' AND NOT a.is_support_query AND NOT a.has_gap AND a.transcript_hash<>''", ws, run.ID).Count(&skipped).Error
	if err != nil || skipped != 2 {
		t.Fatalf("missing classified results after approval, got %d err=%v", skipped, err)
	}
	if err := a.coverageRepo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, true); err != nil {
		t.Fatal(err)
	}
}

func TestImprovementRebuildObservedHandoffPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	now := time.Now().UTC().Truncate(time.Second)
	// Separate inboxes force separate improvements despite equivalent scripted findings.
	id := uuid.NewString()
	at := now.Add(-4 * time.Hour)
	seedCoverageRunConversation(t, db, ws, id, 1, at)
	if err := db.Exec("UPDATE support_conversations SET mailbox_id=gen_random_uuid() WHERE id=?", id).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE support_messages SET sender_type='ai' WHERE conversation_id=? AND sender_type='agent'", id).Error; err != nil {
		t.Fatal(err)
	}
	replyID := uuid.NewString()
	provider.responses = map[string]string{id: strings.Replace(coverageTestGapJSON, "{", `{"avoidable_reply_id":"`+replyID+`",`, 1)}
	if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at)
	VALUES (?,?,?,'user','reply','Open the settings page and update the billing address.',?)`, replyID, ws, id, at).Error; err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 22; i++ {
		seedCoverageRunConversation(t, db, ws, uuid.NewString(), i, now.Add(-time.Hour))
	}
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	page := completeTestRebuild(t, a, run)
	if page.Outdated || len(page.Items) != 2 || page.Items[0].HumanAfterAI != 1 || page.Items[1].HumanAfterAI != 0 || page.Items[1].Conversations != 21 {
		t.Fatalf("incorrect grouping or handoffs %+v", page.Items)
	}
	owner := authorization.Actor{WorkspaceID: ws, Role: model.RoleOwner, UserID: uuid.NewString(), WorkspaceMemberID: uuid.NewString()}
	sources, err := repo.RebuildSources(ctx, owner, run.ID, run.Generation, page.Items[1].ID, 2)
	if err != nil || len(sources) != 1 || sources[0].Number != 2 {
		t.Fatalf("unexpected second source page %+v %v", sources, err)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); err != nil {
		t.Fatal(err)
	}
	for _, sort := range []string{"priority", "newest"} {
		results, err := repo.ImprovementList(ctx, owner, model.ImprovementFilter{View: "needs_action", Sort: sort, Page: 1}, repository.ImprovementMatches{})
		if err != nil || len(results.Items) != 2 {
			t.Fatalf("priority results %+v %v", results, err)
		}
		want := 0
		if sort == "newest" {
			want = 1
		}
		if results.Items[want].ID != page.Items[0].ID || results.Items[want].HumanAfterAI30d != 1 || results.Items[1-want].HumanAfterAI30d != 0 {
			t.Fatalf("incorrect ordering for %s: %s %d", sort, results.Items[0].ID, results.Items[0].HumanAfterAI30d)
		}
	}
	// A new analysis of an old exchange must not count as a recent handoff.
	if err := db.Exec(`UPDATE support_coverage_conversation_analyses SET created_at=now(),
		materialization_metadata=jsonb_set(materialization_metadata,'{human_after_ai_at}',to_jsonb(?::text))
		WHERE workspace_id=? AND conversation_id=?`, at.AddDate(0, 0, -31).Format(time.RFC3339), ws, id).Error; err != nil {
		t.Fatal(err)
	}
	historical, err := repo.ImprovementList(ctx, owner, model.ImprovementFilter{View: "needs_action", Sort: "priority", Page: 1}, repository.ImprovementMatches{})
	if err != nil || len(historical.Items) != 2 || historical.Items[0].HumanAfterAI30d != 0 || historical.Items[1].HumanAfterAI30d != 0 {
		t.Fatalf("historic handoff counted today: %v", err)
	}
}

func TestImprovementRebuildFixRetrievalPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	repo := a.coverageRepo
	ctx := context.Background()
	at := time.Now().UTC().Add(-3 * time.Hour)
	id := uuid.NewString()
	seedCoverageRunConversation(t, db, ws, id, 1, at)
	provider.responses = map[string]string{id: strings.Replace(coverageTestGapJSON, "AI did not know", "For ERR_4192 during invoice address validation, AI did not know", 1)}
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	page := completeTestRebuild(t, a, run)
	if page.Outdated || len(page.Items) != 1 {
		t.Fatalf("expected one seed, got %+v", page)
	}
	var seed repository.RebuildSource
	if err := db.Table("support_improvement_rebuild_sources").Where("rebuild_id=? AND is_seed", run.ID).Take(&seed).Error; err != nil {
		t.Fatal(err)
	}
	var original model.SupportCoverageConversationAnalysis
	if err := json.Unmarshal(seed.Analysis, &original); err != nil {
		t.Fatal(err)
	}
	newID := uuid.NewString()
	item := repository.RebuildSource{WorkspaceID: ws, RebuildID: run.ID, Seq: 2, ConversationID: newID, ID: uuid.NewString()}
	seedCoverageRunConversation(t, db, ws, newID, 2, at.Add(time.Hour))
	for _, phase := range []string{"rebuild", "daily"} {
		if phase == "daily" {
			if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, 1, false); err != nil {
				t.Fatal(err)
			}
		}
		for _, test := range []struct {
			name                string
			title, change, kind string
			accept, ask         bool
		}{
			{"same correction", "Change payment settings", "CREATE a billing update article", "create_article", true, true},
			{"same title", "BILLING UPDATE STEPS", "Describe the billing flow", "create_article", true, true},
			{"same code", "What to do after ERR_4192", "Describe how to recover from save errors", "create_article", true, true},
			{"same code but conflicting change", "ERR_4192 in payments", "Require approval for an exception", "create_article", false, true},
			{"different code", "How to fix ERR_4137", "Handle payment failure", "create_article", true, false},
			{"different fix", "Billing update steps", "Provide account details", "add_data", true, false},
			{"negative judgment", "Billing update steps", "Describe a distinct billing exception", "create_article", false, true},
			{"no signal", "Unrelated title", "Another correction", "create_article", true, false},
		} {
			t.Run(phase+"/"+test.name, func(t *testing.T) {
				incoming := original
				incoming.ID = item.ID
				incoming.ConversationID = newID
				incoming.CustomerNeed = "Where can I edit my details?"
				incoming.AIFailure = "Could not answer the question."
				incoming.CanonicalTitle = test.title
				incoming.PrimaryRecommendationType = test.kind
				incoming.RawOutput, err = json.Marshal(CoverageConversationAnalysisResult{RecommendedFixes: []CoverageRecommendedFix{{
					Type: test.kind, Priority: "primary", TargetType: coverageFixTargetTypes[test.kind], SuggestedChange: test.change,
				}}})
				if err != nil {
					t.Fatal(err)
				}
				judge := &needMatchLLM{match: test.accept}
				a.llmProvider = judge
				finding := coverageMaterializedFinding{Analysis: incoming}
				search := coverageObservationSearch(finding, "")
				var matched string
				if phase == "rebuild" {
					matched, err = a.matchRebuildCandidate(ctx, item, finding, search)
				} else {
					var gap *model.SupportCoverageGapListItem
					gap, err = a.matchMaterializedGap(ctx, ws, finding, search)
					if gap != nil {
						matched = gap.ID
					}
				}
				want := ""
				if test.ask && test.accept {
					want = page.Items[0].ID
				}
				if err != nil || matched != want || (judge.calls > 0) != test.ask {
					t.Fatalf("matched %q expected %q calls %d err %v", matched, want, judge.calls, err)
				}
			})
		}
	}
}
