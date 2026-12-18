//go:build integration

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestCoverageResolutionPostgresConcurrentReviewers(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ws, resolver, ignorer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	for _, id := range []string{resolver, ignorer} {
		if err := db.Exec("INSERT INTO users (id,email,full_name,password_hash) VALUES (?,?,'Reviewer','fixture')", id, id+"@example.test").Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	repo := repository.NewSupportCoverageRepository(db)
	now := time.Now().UTC()
	gap, _, err := repo.UpsertGapByDedupeKey(ctx, &model.SupportCoverageGap{
		WorkspaceID: ws, DedupeKey: "test", FirstSeenAt: now, LastSeenAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	resolved, ignored := make(chan error, 1), make(chan error, 1)
	go func() {
		<-gate
		resolved <- repo.ResolveImprovement(ctx, ws, resolver, gap.ID)
	}()
	go func() {
		<-gate
		reason := "Transfer to billing"
		ignored <- repo.MarkGapRejected(ctx, ws, gap.ID, ignorer, &reason)
	}()
	close(gate)
	resolveErr, ignoreErr := <-resolved, <-ignored
	var saved model.SupportCoverageGap
	if err := db.Where("id = ?", gap.ID).Take(&saved).Error; err != nil {
		t.Fatal(err)
	}
	var follows int64
	if err := db.Model(&model.SupportImprovementFollow{}).Where("gap_id = ?", gap.ID).Count(&follows).Error; err != nil {
		t.Fatal(err)
	}
	if saved.ClosedAt == nil || saved.IssueResolved == nil || saved.StatusChangedBy == nil {
		t.Fatalf("missing decision fields: resolve=%v ignore=%v", resolveErr, ignoreErr)
	}
	switch {
	case resolveErr == nil && errors.Is(ignoreErr, repository.ErrGapAlreadyClosed):
		if saved.Status != "done" || !*saved.IssueResolved || *saved.StatusChangedBy != resolver || saved.RejectionReason != nil || follows != 1 {
			t.Fatal("the losing Ignore changed the resolution")
		}
	case ignoreErr == nil && errors.Is(resolveErr, repository.ErrGapAlreadyClosed):
		if saved.Status != "rejected" || *saved.IssueResolved || *saved.StatusChangedBy != ignorer || saved.RejectionReason == nil || follows != 0 {
			t.Fatal("the losing Resolve changed the ignore decision or created a follow")
		}
		if err := repo.RestoreImprovement(ctx, ws, resolver, gap.ID, "rejected"); err != nil {
			t.Fatal(err)
		}
		if err := repo.ResolveImprovement(ctx, ws, resolver, gap.ID); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("expected exactly one winning decision: resolve=%v ignore=%v", resolveErr, ignoreErr)
	}

	// Concurrent post-resolution evidence must neither lose increments nor
	// reopen the item. The latest evidence time is independent of arrival order.
	const reports = 8
	results := make(chan error, reports+1)
	go func() {
		results <- repo.MarkGapSplitReviewNeeded(ctx, ws, gap.ID, "Two possible fixes")
	}()
	latest := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
	for i := range reports {
		go func() {
			results <- repo.MarkGapRecurrenceWatch(ctx, ws, gap.ID, latest.Add(-time.Duration(i)*time.Minute))
		}()
	}
	for range reports + 1 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var after model.SupportCoverageGap
	if err := db.Where("id = ?", gap.ID).Take(&after).Error; err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Split  bool      `json:"split_review_needed"`
		Count  int       `json:"post_close_evidence_count"`
		Latest time.Time `json:"last_post_close_evidence_at"`
	}
	if err := json.Unmarshal(after.Metadata, &meta); err != nil {
		t.Fatal(err)
	}
	if after.Status != "done" || !meta.Split || meta.Count != reports || !meta.Latest.Equal(latest) || !after.LastSeenAt.Equal(latest) {
		t.Fatalf("status=%s last_seen_at=%v recurrence=%+v", after.Status, after.LastSeenAt, meta)
	}
}
