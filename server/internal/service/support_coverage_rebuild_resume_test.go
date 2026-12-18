package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type rebuildTestEmbeddings struct {
	calls, inputs int
	broken        bool
	onRequest     func()
}

func (f *rebuildTestEmbeddings) CreateEmbeddings(_ context.Context, req llm.EmbeddingRequest) (*llm.EmbeddingResponse, error) {
	f.calls++
	if f.onRequest != nil {
		f.onRequest()
	}
	f.inputs += len(req.Inputs)
	out := make([][]float32, len(req.Inputs))
	for i, text := range req.Inputs {
		if f.broken && text == "Late shipment" {
			continue
		}
		out[i] = coverageTestVector(1)
	}
	return &llm.EmbeddingResponse{Vectors: out}, nil
}

func TestCoverageRebuildResumeHonorsCrossPageKeepSeparate(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	for _, id := range []string{"a", "b", "c"} {
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: id, Status: "open"})
	}
	reviewer := "reviewer"
	if err := repo.UpsertGapPairDecision(ctx, &model.SupportCoverageGapPairDecision{WorkspaceID: "ws-1", GapAID: "a", GapBID: "c", DecidedBy: &reviewer}); err != nil {
		t.Fatal(err)
	}
	checker := NewSupportCoverageClusterRebuildService(repo, &rebuildTestEmbeddings{}, "")
	now := time.Now().UTC()
	job, err := repo.ClaimCoverageRebuild(ctx, "ws-1", true, true, now, checker.rebuildPolicy())
	if err != nil {
		t.Fatal(err)
	}
	forest, err := checker.rebuildForest(ctx, "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	// Stop between c:a and c:b. The first page already linked a:b.
	for range 6 {
		block, err := repo.NextCoverageRebuildBlock(ctx, job, now, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := checker.rebuildBlock(ctx, job, "first", block, forest, &coverageClusterEmbeddingSummary{}); err != nil {
			t.Fatal(err)
		}
	}
	if job.AfterGapID == nil || *job.AfterGapID != "a" {
		t.Fatalf("missing cross-page cursor: %+v", job)
	}
	if p, err := repo.FinishCoverageRebuild(ctx, job, false, nil); err != nil || p.Checked != 2 || p.Next == nil {
		t.Fatalf("checkpoint: %+v / %v", p, err)
	}
	resumed := NewSupportCoverageClusterRebuildService(repository.NewSupportCoverageRepository(db), nil, "")
	result, err := resumed.RebuildScheduled(ctx, "ws-1", false)
	if err != nil || result.Progress.Checked != 3 || result.Progress.Next != nil || result.SuggestionsCreated != 1 {
		t.Fatalf("resume: %+v / %v", result, err)
	}
	if pairs, err := repo.ListMergeSuggestionsForGap(ctx, "ws-1", "c"); err != nil || len(pairs) != 0 {
		t.Fatalf("indirectly linked a and c: %+v / %v", pairs, err)
	}
}

func TestCoverageRebuildStorageFailureRollsBackAndStops(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	for _, id := range []string{"a", "b"} {
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: id, Status: "open"})
	}
	if err := db.Exec(`CREATE TRIGGER reject_pair BEFORE INSERT ON support_coverage_gap_merge_suggestions
  BEGIN SELECT RAISE(ABORT, 'storage unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	provider := &rebuildTestEmbeddings{}
	checker := NewSupportCoverageClusterRebuildService(repo, provider, "")
	for attempt := 1; attempt <= 4; attempt++ {
		if _, err := checker.RebuildScheduled(ctx, "ws-1", attempt == 1); err == nil {
			t.Fatal("write error should surface")
		}
		var job repository.CoverageRebuildJob
		if err := db.Table("support_coverage_rebuild_jobs").Take(&job).Error; err != nil {
			t.Fatal(err)
		}
		if job.Failures != attempt || job.LeaseID != nil || (job.DueAt == nil) != (attempt == 4) {
			t.Fatalf("attempt %d: %+v", attempt, job)
		}
		if err := db.Exec("UPDATE support_coverage_rebuild_jobs SET due_at=? WHERE due_at IS NOT NULL", time.Now().UTC().Add(-time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("DROP TRIGGER reject_pair").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := checker.RebuildScheduled(ctx, "ws-1", false); err != nil || provider.inputs != 8 {
		t.Fatalf("automatic attempts: %d / %v", provider.inputs, err)
	}
	if result, err := checker.RebuildWorkspace(ctx, "ws-1"); err != nil || result.SuggestionsCreated != 1 || result.EmbeddingsCreated != 2 {
		t.Fatalf("partial page committed or explicit retry failed: %+v / %v", result, err)
	}
}

func TestCoverageRebuildFailureSavingSummaryRetainsCommittedPages(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: "a", WorkspaceID: "ws-1", DedupeKey: "a", Title: "No search results: ?", Status: "open"})
	if err := db.Exec(`CREATE TRIGGER reject_summary BEFORE UPDATE ON support_coverage_cluster_rebuild_runs WHEN NEW.status='completed'
   BEGIN SELECT RAISE(ABORT, 'summary write failed'); END`).Error; err != nil {
		t.Fatal(err)
	}
	provider := &rebuildTestEmbeddings{}
	checker := NewSupportCoverageClusterRebuildService(repo, provider, "")
	if _, err := checker.RebuildWorkspace(ctx, "ws-1"); err == nil {
		t.Fatal("expected summary write failure")
	}
	var count int64
	if err := db.Table("support_coverage_rebuild_items").Where("state='done'").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("lost page after summary failure: %d / %v", count, err)
	}
	if err := db.Exec("DROP TRIGGER reject_summary").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE support_coverage_rebuild_jobs SET due_at=? WHERE due_at IS NOT NULL", time.Now().UTC().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	result, err := checker.RebuildScheduled(ctx, "ws-1", false)
	if err != nil || result.Progress == nil || result.Progress.Next != nil || result.Progress.Checked != 1 || provider.inputs != 1 {
		t.Fatalf("summary retry: %+v / %v, inputs %d", result, err, provider.inputs)
	}
}

func TestCoverageRebuildRechecksOpenGapsAfterProviderCall(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	for _, id := range []string{"a", "b"} {
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: id, Status: "open"})
	}
	provider := &rebuildTestEmbeddings{onRequest: func() {
		if err := db.Exec("UPDATE support_coverage_gaps SET status='done' WHERE id='b'").Error; err != nil {
			t.Fatal(err)
		}
	}}
	checker := NewSupportCoverageClusterRebuildService(repo, provider, "")
	if _, err := checker.RebuildWorkspace(ctx, "ws-1"); err == nil {
		t.Fatal("stale page should be retried")
	}
	var touched int64
	if err := db.Table("support_coverage_gaps").Where("embedding_text_hash <> ''").Count(&touched).Error; err != nil || touched != 0 {
		t.Fatalf("stale embedding writes: %d / %v", touched, err)
	}
	provider.onRequest = nil
	result, err := checker.RebuildWorkspace(ctx, "ws-1")
	if err != nil || result.SuggestionsCreated != 0 || result.GapsScanned != 1 || result.EmbeddingsCreated != 1 {
		t.Fatalf("stale item not removed: %+v / %v", result, err)
	}
}

func TestCoverageRebuildResumesAcrossHistoricalBoundary(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	// Every vector is orthogonal except the first and last. The only
	// suggestion crosses both a comparison page and the old 1,000-row cap.
	now := time.Now().UTC()
	for i := range 1003 {
		v := make([]float32, coverageEmbeddingDimensions)
		v[i%1002] = 1
		id := fmt.Sprintf("gap-%04d", i)
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{
			ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: id, Status: "open", FirstSeenAt: now, LastSeenAt: now,
			Embedding: coverageVectorLiteral(v), EmbeddingDimensions: len(v), EmbeddingProvider: coverageEmbeddingProviderName,
			EmbeddingModel: coverageDefaultEmbeddingModel, EmbeddingVersion: coverageGapEmbeddingVersion, EmbeddingTextHash: coverageEmbeddingTextHash(id),
		})
	}
	checker := NewSupportCoverageClusterRebuildService(repo, nil, "")
	result, err := checker.RebuildWorkspace(ctx, "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Progress == nil || result.Progress.Checked != coverageRebuildSliceSize || result.Progress.Total != 1003 || result.Progress.Next == nil {
		t.Fatalf("incomplete first page not reported: %+v", result.Progress)
	}
	if result.SuggestionsCreated != 0 {
		t.Fatal("unexpected match on first slice")
	}
	var jobs int64
	if err := db.Table("support_coverage_rebuild_jobs").Where("workspace_id=? AND due_at IS NOT NULL", "ws-1").Count(&jobs).Error; err != nil || jobs != 1 {
		t.Fatalf("no resumable work after first slice: %d / %v", jobs, err)
	}
	// A different worker resumes without a new conversation or model call.
	checker = NewSupportCoverageClusterRebuildService(repository.NewSupportCoverageRepository(db), nil, "").SetNeedJudge(&needMatchLLM{match: true})
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").SetCoverageRepositories(repo, nil).SetDuplicateChecker(checker)
	for range 8 {
		ids, err := analyzer.ListWorkspacesForDailyAnalysis(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) == 0 {
			break
		}
		analyzer.checkDuplicatesAfterRun(ctx, "ws-1", &CoverageMaterializationResult{})
	}
	ids, err := analyzer.ListWorkspacesForDailyAnalysis(ctx)
	if err != nil || len(ids) > 0 {
		t.Fatalf("sweep did not finish: %v / %v", ids, err)
	}
	var pairs []model.SupportCoverageGapMergeSuggestion
	if err := db.Find(&pairs).Error; err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 || pairs[0].PairKey != repository.CoverageGapPairKey("gap-0000", "gap-1002") {
		t.Fatalf("cross-page pairs: %+v", pairs)
	}
}

func TestCoverageRebuildAutomaticRetryIsTargetedAndBounded(t *testing.T) {
	for _, recovers := range []bool{true, false} {
		t.Run(fmt.Sprintf("recovers=%t", recovers), func(t *testing.T) {
			ctx := context.Background()
			_, _, db := setupCoverageTestEnv(t)
			repo := repository.NewSupportCoverageRepository(db)
			for i, title := range []string{"Late shipment", "Shipment overdue"} {
				id := fmt.Sprint(i)
				seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: title, Status: "open"})
			}
			provider := &rebuildTestEmbeddings{broken: true}
			checker := NewSupportCoverageClusterRebuildService(repo, provider, "").SetNeedJudge(&needMatchLLM{match: true})
			analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").SetCoverageRepositories(repo, nil).SetDuplicateChecker(checker)
			initial, err := checker.RebuildWorkspace(ctx, "ws-1")
			if err != nil || initial.MissingEmbeddings != 1 {
				t.Fatalf("initial=%+v err=%v", initial, err)
			}
			run := func() { analyzer.checkDuplicatesAfterRun(ctx, "ws-1", &CoverageMaterializationResult{}) }
			run()
			if provider.calls != 1 {
				t.Fatal("ignored backoff")
			}
			provider.broken = !recovers
			for range 6 {
				for _, q := range []string{
					"UPDATE support_coverage_rebuild_jobs SET due_at=? WHERE due_at IS NOT NULL",
					"UPDATE support_coverage_rebuild_items SET retry_at=? WHERE retry_at IS NOT NULL",
				} {
					if err := db.Exec(q, time.Now().UTC().Add(-time.Hour)).Error; err != nil {
						t.Fatal(err)
					}
				}
				run()
			}
			wantInputs, wantPairs := 5, int64(0)
			if recovers {
				wantInputs, wantPairs = 3, 1
			}
			count, err := repo.CountPendingMergeSuggestions(ctx, "ws-1")
			if err != nil || count != wantPairs || provider.inputs != wantInputs {
				t.Fatalf("inputs=%d suggestions=%d err=%v", provider.inputs, count, err)
			}
			if ids, err := analyzer.ListWorkspacesForDailyAnalysis(ctx); err != nil || len(ids) != 0 {
				t.Fatalf("unexpected remaining work: %v / %v", ids, err)
			}
		})
	}
}
