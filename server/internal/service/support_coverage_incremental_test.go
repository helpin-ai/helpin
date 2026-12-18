package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestCoverageIncrementalRechecksChangedInputsOnly(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	provider := &rebuildTestEmbeddings{}
	checker := NewSupportCoverageClusterRebuildService(repo, provider, "").SetNeedJudge(&needMatchLLM{match: true})
	add := func(id string) {
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: id, Status: "open"})
	}
	add("a")
	add("b")
	run := func(checked, reused, created int) {
		t.Helper()
		result, err := checker.RebuildScheduled(ctx, "ws-1", true)
		if err != nil {
			t.Fatal(err)
		}
		if result.Progress == nil || result.Progress.Total != checked || result.Progress.Checked != checked || result.Progress.Reused != reused ||
			result.EmbeddingsCreated != created || result.Progress.Next != nil || result.AutoMerged != 0 {
			t.Fatalf("want %d checked, %d reused, %d embedded; got %+v and %+v", checked, reused, created, result, result.Progress)
		}
	}
	run(2, 0, 2)
	// Updating counters cannot change the matching rules.
	if err := db.Exec("UPDATE support_coverage_gaps SET evidence_count=20 WHERE id='a'").Error; err != nil {
		t.Fatal(err)
	}
	if result, err := checker.RebuildScheduled(ctx, "ws-1", true); err != nil || result.Progress != nil || provider.calls != 1 {
		t.Fatalf("unnecessary rescan: %+v / %v", result, err)
	}
	add("c")
	run(1, 2, 1)
	// Changing evidence can change the customer need without changing g.updated_at.
	seedCoverageEvidenceForRebuild(t, db, model.SupportGapEvidence{
		ID: "new-need", GapID: "b", WorkspaceID: "ws-1", EvidenceType: "search", Metadata: []byte(`{"customer_need":"change billing address"}`), CreatedAt: time.Now().UTC(),
	})
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").SetCoverageRepositories(repo, nil).SetDuplicateChecker(checker)
	analyzer.checkDuplicatesAfterRun(ctx, "ws-1", &CoverageMaterializationResult{EvidenceInserted: 1})
	latest, err := checker.LatestRun(ctx, "ws-1")
	if err != nil || latest.GapsScanned != 1 || provider.inputs != 4 {
		t.Fatalf("evidence-only change missed: %+v / %v, inputs %d", latest, err, provider.inputs)
	}
	if err := db.Exec("UPDATE support_coverage_gaps SET gap_kind='action' WHERE id='c'").Error; err != nil {
		t.Fatal(err)
	}
	run(1, 2, 0)
	if err := db.Exec("UPDATE support_coverage_gaps SET status='done' WHERE id='a'").Error; err != nil {
		t.Fatal(err)
	}
	add("d")
	run(1, 2, 1)
	if err := db.Exec("UPDATE support_coverage_gaps SET status='open' WHERE id='a'").Error; err != nil {
		t.Fatal(err)
	}
	run(1, 3, 0)
	// A deployment using a different model must never reuse the old baseline.
	checker = NewSupportCoverageClusterRebuildService(repo, provider, "other-model")
	run(4, 0, 4)
	if result, err := checker.RebuildWorkspace(ctx, "ws-1"); err != nil || result.GapsScanned != 4 || result.Progress.Reused != 0 || result.EmbeddingsCreated != 0 {
		t.Fatalf("manual exhaustive check: %+v / %v", result, err)
	}
}

func TestCoverageIncrementalReplacesStaleSuggestionsAndRechecksNeighbors(t *testing.T) {
	for _, change := range []struct {
		name, query string
		remaining   int
	}{
		{"category changed", "UPDATE support_coverage_gaps SET gap_kind='action' WHERE id='a'", 3},
		{"gap closed", "UPDATE support_coverage_gaps SET status='done' WHERE id='a'", 2},
	} {
		t.Run(change.name, func(t *testing.T) {
			ctx := context.Background()
			_, _, db := setupCoverageTestEnv(t)
			repo := repository.NewSupportCoverageRepository(db)
			provider := &rebuildTestEmbeddings{}
			checker := NewSupportCoverageClusterRebuildService(repo, provider, "").SetNeedJudge(&needMatchLLM{match: true})
			for _, id := range []string{"a", "b", "c", "unrelated"} {
				kind := "content"
				if id == "unrelated" {
					kind = "data"
				}
				seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: id, GapKind: kind, Status: "open"})
			}
			initial, err := checker.RebuildScheduled(ctx, "ws-1", true)
			if err != nil || initial.SuggestionsCreated != 2 {
				t.Fatalf("expected a:b and a:c, got %+v / %v", initial, err)
			}
			first, err := repo.ListMergeSuggestionsForGap(ctx, "ws-1", "a")
			if err != nil || len(first) != 2 {
				t.Fatalf("missing bridge: %d / %v", len(first), err)
			}
			if err := db.Exec(change.query).Error; err != nil {
				t.Fatal(err)
			}
			result, err := checker.RebuildScheduled(ctx, "ws-1", true)
			if err != nil || result.Progress == nil || result.Progress.Reused != 1 || result.GapsScanned != change.remaining || result.SuggestionsCreated != 1 || provider.inputs != 4 {
				t.Fatalf("unrelated gaps rescanned or surviving pair missed: %+v / %v", result, err)
			}
			pairs, err := repo.ListMergeSuggestionsForGap(ctx, "ws-1", "b")
			if err != nil || len(pairs) != 1 || pairs[0].PairKey != repository.CoverageGapPairKey("b", "c") {
				t.Fatalf("expected b:c, got %+v / %v", pairs, err)
			}
			if err := checker.ApplyMergeSuggestion(ctx, "ws-1", first[0].ID, "reviewer"); !errors.Is(err, repository.ErrCoveragePairLeaseLost) {
				t.Fatalf("old pair still actionable: %v", err)
			}
		})
	}
}

func TestCoverageIncrementalArrivalDuringLeaseIsNotLost(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	add := func(id string) {
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: id, Status: "open"})
	}
	add("a")
	provider := &rebuildTestEmbeddings{}
	checker := NewSupportCoverageClusterRebuildService(repo, provider, "")
	provider.onRequest = func() {
		add("b")
		if _, err := checker.RebuildScheduled(ctx, "ws-1", true); !errors.Is(err, repository.ErrCoverageRebuildBusy) {
			t.Fatalf("concurrent job: %v", err)
		}
	}
	result, err := checker.RebuildScheduled(ctx, "ws-1", true)
	if err != nil || result.Progress.Next == nil || provider.inputs != 1 {
		t.Fatalf("missing continuation: %+v / %v", result, err)
	}
	provider.onRequest = nil
	result, err = checker.RebuildScheduled(ctx, "ws-1", false)
	if err != nil || result.Progress.Next != nil || result.SuggestionsCreated != 1 || provider.inputs != 2 {
		t.Fatalf("did not incorporate new item: %+v / %v, inputs %d", result, err, provider.inputs)
	}
}

func TestCoverageIncrementalRetryDoesNotResetOnNewEvidenceElsewhere(t *testing.T) {
	ctx := context.Background()
	_, _, db := setupCoverageTestEnv(t)
	repo := repository.NewSupportCoverageRepository(db)
	provider := &rebuildTestEmbeddings{broken: true}
	checker := NewSupportCoverageClusterRebuildService(repo, provider, "")
	for _, title := range []string{"Late shipment", "Account help", "Card replacement"} {
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: title, WorkspaceID: "ws-1", DedupeKey: title, Title: title, Status: "open"})
		if title == "Late shipment" {
			continue
		}
		result, err := checker.RebuildScheduled(ctx, "ws-1", true)
		if err != nil || result.Progress.Waiting != 1 || result.Progress.Next == nil {
			t.Fatalf("waiting: %+v / %v", result, err)
		}
	}
	if provider.inputs != 3 {
		t.Fatalf("unrelated changes bypassed retry delay, embedded %d inputs", provider.inputs)
	}
}
