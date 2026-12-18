//go:build integration

package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestCoverageRebuildPostgresLeaseFencesStaleWorkers(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	repo := repository.NewSupportCoverageRepository(db)
	ws, other := uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	for _, id := range []string{ws, other} {
		seedCoverageRunWorkspace(t, db, id)
		for _, title := range []string{"Late shipment", "Shipment overdue"} {
			gap := model.SupportCoverageGap{
				ID: uuid.NewString(), WorkspaceID: id, DedupeKey: uuid.NewString(), Title: title,
				GapKind: "content", GapCategory: model.SupportCoverageGapCategoryKnowledge, Status: model.SupportCoverageGapStatusOpen,
				FirstSeenAt: now, LastSeenAt: now, Metadata: []byte("{}"),
			}
			if err := db.Omit("Embedding").Create(&gap).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	type claim struct {
		job *repository.CoverageRebuildJob
		err error
	}
	policy := NewSupportCoverageClusterRebuildService(repo, nil, "").rebuildPolicy()
	attempts := make(chan claim, 2)
	for range 2 {
		go func() {
			job, err := repo.ClaimCoverageRebuild(ctx, ws, true, true, now, policy)
			attempts <- claim{job, err}
		}()
	}
	var original *repository.CoverageRebuildJob
	busy := 0
	for range 2 {
		got := <-attempts
		if errors.Is(got.err, repository.ErrCoverageRebuildBusy) {
			busy++
			continue
		}
		if got.err != nil {
			t.Fatal(got.err)
		}
		original = got.job
	}
	if original == nil || busy != 1 {
		t.Fatalf("expected one running job and one busy, got %v/%d", original, busy)
	}
	block, err := repo.NextCoverageRebuildBlock(ctx, original, now, 1)
	if err != nil || len(block.IDs) != 1 {
		t.Fatalf("first block: %+v / %v", block, err)
	}
	if err := db.Exec("UPDATE support_coverage_rebuild_jobs SET lease_until=? WHERE workspace_id=?", now.Add(-time.Hour), ws).Error; err != nil {
		t.Fatal(err)
	}
	replacement, err := repo.ClaimCoverageRebuild(ctx, ws, false, false, time.Now().UTC(), policy)
	if err != nil || replacement == nil {
		t.Fatalf("claim expired lease: %v / %v", replacement, err)
	}
	err = repo.WithRebuildLease(ctx, original, func(*repository.SupportCoverageRepository) error {
		t.Fatal("stale worker could write")
		return nil
	})
	if !errors.Is(err, repository.ErrCoverageRebuildLeaseLost) {
		t.Fatalf("expected stale writer, got %v", err)
	}
	if _, err := repo.FinishCoverageRebuild(ctx, original, false, nil); !errors.Is(err, repository.ErrCoverageRebuildLeaseLost) {
		t.Fatalf("stale release: %v", err)
	}
	// Roll back a page after updating its cursor, then resume on a new worker.
	rollback := errors.New("simulated failure")
	err = repo.WithRebuildLease(ctx, replacement, func(tx *repository.SupportCoverageRepository) error {
		if err := tx.AdvanceCoverageRebuild(ctx, replacement, block, nil, nil, time.Now().UTC()); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	progress, err := repo.FinishCoverageRebuild(ctx, replacement, false, nil)
	if err != nil || progress.Next == nil || progress.Total != 2 || progress.Checked != 0 {
		t.Fatalf("unexpected progress: %+v / %v", progress, err)
	}
	provider := &rebuildTestEmbeddings{broken: true}
	checker := NewSupportCoverageClusterRebuildService(repo, provider, "").SetNeedJudge(&needMatchLLM{match: true})
	result, err := checker.RebuildScheduled(ctx, ws, false)
	if err != nil || result.Progress == nil || result.Progress.Waiting != 1 || result.Progress.Checked != 1 || result.Progress.Next == nil || provider.inputs != 2 {
		t.Fatalf("first pass: %+v / %v, inputs %d", result, err, provider.inputs)
	}
	for _, query := range []string{
		"UPDATE support_coverage_rebuild_jobs SET due_at=? WHERE workspace_id=?",
		"UPDATE support_coverage_rebuild_items SET retry_at=? WHERE workspace_id=? AND state='pending'",
	} {
		if err := db.Exec(query, now, ws).Error; err != nil {
			t.Fatal(err)
		}
	}
	provider.broken = false
	// No conversations arrive to trigger the retry. Exercise the full
	// scheduled path from workspace discovery through queue settlement.
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(repo, repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(repository.NewCoverageV2Repository(db)).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db)).
		SetDuplicateChecker(checker)
	ids, err := analyzer.ListWorkspacesForDailyAnalysis(ctx)
	if err != nil || !slices.Contains(ids, ws) {
		t.Fatalf("quiet workspace missing: %v", err)
	}
	if err := analyzer.RunWorkspaceDailyAnalysis(ctx, ws, now.Add(-12*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	run, err := checker.LatestRun(ctx, ws)
	if err != nil || run == nil || run.GapsScanned != 2 || run.SuggestionsCreated != 1 || provider.inputs != 3 {
		t.Fatalf("retry: %+v / %v, inputs %d", run, err, provider.inputs)
	}
	ids, err = analyzer.ListWorkspacesForDailyAnalysis(ctx)
	if err != nil || slices.Contains(ids, ws) {
		t.Fatalf("finished workspace rediscovered: %v", err)
	}
	var changed int64
	if err := db.Table("support_coverage_gaps").Where("workspace_id=? AND embedding IS NOT NULL", other).Count(&changed).Error; err != nil || changed != 0 {
		t.Fatalf("foreign gaps affected: %d / %v", changed, err)
	}
}
