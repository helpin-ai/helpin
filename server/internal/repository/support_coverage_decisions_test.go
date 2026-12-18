package repository

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func newDecisionFixture(t *testing.T) (*gorm.DB, *SupportCoverageRepository) {
	t.Helper()
	db := setupSupportCoverageTestDB(t)
	if err := db.AutoMigrate(&model.SupportImprovementFollow{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE docs_documents (id TEXT PRIMARY KEY, workspace_id TEXT, deleted_at DATETIME);
		INSERT INTO docs_documents VALUES ('doc','w',NULL),('other','w',NULL),('foreign','w2',NULL),('deleted','w',CURRENT_TIMESTAMP);`).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewSupportCoverageRepository(db)
	now := time.Now().UTC()
	_, _, err := repo.UpsertGapByDedupeKey(context.Background(), &model.SupportCoverageGap{
		WorkspaceID: "w", ID: "gap", DedupeKey: "test", FirstSeenAt: now, LastSeenAt: now,
		Metadata: json.RawMessage(`{"observation_signature":"keep","split_review_needed":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, repo
}

func readDecision(t *testing.T, db *gorm.DB) model.SupportCoverageGap {
	t.Helper()
	var gap model.SupportCoverageGap
	if err := db.Where("id = ?", "gap").Take(&gap).Error; err != nil {
		t.Fatal(err)
	}
	return gap
}

func TestSupportCoverageResolutionLifecycle(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		resolve func(*SupportCoverageRepository) error
	}{
		{"coverage", func(r *SupportCoverageRepository) error {
			return r.UpdateGapStatus(ctx, "w", "gap", "reviewer", model.SupportCoverageStatusUpdate{Status: "done", FromStatus: "open"})
		}},
		{"improvements", func(r *SupportCoverageRepository) error {
			return r.ResolveImprovement(ctx, "w", "reviewer", "gap")
		}},
		{"document", func(r *SupportCoverageRepository) error {
			return r.MarkGapDone(ctx, "w", "gap", "doc", time.Now())
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, repo := newDecisionFixture(t)
			if initial := readDecision(t, db); initial.IssueResolved != nil {
				t.Fatal("new issue must have no review decision")
			}
			now := time.Now().UTC()
			for _, ev := range []struct {
				ws string
				at time.Time
			}{
				{"w", now}, {"w", now.AddDate(0, 0, -31)}, {"w2", now},
			} {
				if err := repo.CreateEvidence(ctx, &model.SupportGapEvidence{
					WorkspaceID: ev.ws, GapID: "gap", EvidenceType: "test", CreatedAt: ev.at,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := tc.resolve(repo); err != nil {
				t.Fatal(err)
			}
			closed := readDecision(t, db)
			if closed.Status != "done" || closed.IssueResolved == nil || !*closed.IssueResolved || closed.ClosedAt == nil ||
				closed.StatusChangedAt == nil || closed.ClosedEvidenceCount == nil || *closed.ClosedEvidenceCount != 1 {
				t.Fatalf("inconsistent decision: %+v", closed)
			}
			if err := repo.MarkGapRejected(ctx, "w", "gap", "late", nil); !errors.Is(err, ErrGapAlreadyClosed) {
				t.Fatalf("late ignore: %v", err)
			}
			if err := repo.RestoreImprovement(ctx, "w", "late", "gap", "rejected"); !errors.Is(err, ErrGapAlreadyClosed) {
				t.Fatalf("stale restore: %v", err)
			}
			if err := repo.LinkOpenGapDocument(ctx, "w", "gap", "other"); !errors.Is(err, ErrGapAlreadyClosed) {
				t.Fatalf("late draft: %v", err)
			}
			// A legacy false flag must not let new reports reopen the issue.
			if err := db.Exec("UPDATE support_coverage_gaps SET issue_resolved=false").Error; err != nil {
				t.Fatal(err)
			}
			for i := range 6 {
				if err := repo.MarkGapRecurrenceWatch(ctx, "w", "gap", closed.ClosedAt.Add(time.Duration(i)*time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.ResolveImprovement(ctx, "w", "retry", "gap"); err != nil {
				t.Fatal(err)
			}
			retry := readDecision(t, db)
			if retry.Status != "done" || retry.IssueResolved == nil || !*retry.IssueResolved || retry.ClosedAt == nil || !retry.ClosedAt.Equal(*closed.ClosedAt) ||
				retry.StatusChangedAt == nil || !retry.StatusChangedAt.Equal(*closed.StatusChangedAt) {
				t.Fatal("repeat changed the original resolution")
			}
			if tc.name == "document" {
				if retry.ResultDocumentID == nil || *retry.ResultDocumentID != "doc" || retry.StatusChangedBy != nil {
					t.Fatal("retry replaced the document decision")
				}
			} else if retry.StatusChangedBy == nil || *retry.StatusChangedBy != "reviewer" {
				t.Fatal("retry replaced the original actor")
			}
			var meta map[string]any
			if err := json.Unmarshal(retry.Metadata, &meta); err != nil || meta["post_close_evidence_count"] != float64(5) {
				t.Fatalf("only later reports should count: %s (%v)", retry.Metadata, err)
			}
			if err := repo.RestoreImprovement(ctx, "w", "opener", "gap", "done"); err != nil {
				t.Fatal(err)
			}
			open := readDecision(t, db)
			if open.Status != "open" || open.IssueResolved == nil || *open.IssueResolved || open.ClosedAt != nil ||
				open.ClosedEvidenceCount != nil || open.ResultDocumentID != nil || open.RejectionReason != nil ||
				open.StatusChangedBy == nil || *open.StatusChangedBy != "opener" {
				t.Fatalf("stale decision state on reopen: %+v", open)
			}
			meta = nil
			if err := json.Unmarshal(open.Metadata, &meta); err != nil || len(meta) != 2 || meta["observation_signature"] != "keep" || meta["split_review_needed"] != true {
				t.Fatalf("metadata on reopen: %s (%v)", open.Metadata, err)
			}
			if tc.name == "document" {
				var links int64
				if err := db.Table("support_coverage_gap_articles").Where("document_id='doc'").Count(&links).Error; err != nil || links != 1 {
					t.Fatalf("lost historical article: %d (%v)", links, err)
				}
			}
		})
	}
}

func TestSupportCoverageResolutionDocumentIsAtomic(t *testing.T) {
	ctx := context.Background()
	db, repo := newDecisionFixture(t)
	for _, id := range []string{"missing", "foreign", "deleted"} {
		if err := repo.MarkGapDone(ctx, "w", "gap", id, time.Now()); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("document %q: %v", id, err)
		}
	}
	if err := db.Exec(`CREATE TRIGGER fail_decision BEFORE UPDATE OF status ON support_coverage_gaps
		BEGIN SELECT RAISE(ABORT, 'fixture failure'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkGapDone(ctx, "w", "gap", "doc", time.Now()); err == nil {
		t.Fatal("expected a failed decision")
	}
	var links int64
	if err := db.Table("support_coverage_gap_articles").Count(&links).Error; err != nil || links != 0 || readDecision(t, db).Status != "open" {
		t.Fatalf("partial document resolution: links=%d err=%v", links, err)
	}
}

func TestSupportCoverageResolutionPreservesNonActionableStates(t *testing.T) {
	ctx := context.Background()
	db, repo := newDecisionFixture(t)
	for _, status := range []string{"rejected", "merged", "archived_v1"} {
		if err := db.Exec("UPDATE support_coverage_gaps SET status=?", status).Error; err != nil {
			t.Fatal(err)
		}
		if err := repo.ResolveImprovement(ctx, "w", "user", "gap"); !errors.Is(err, ErrGapAlreadyClosed) {
			t.Fatalf("resolving %s: %v", status, err)
		}
		if err := repo.RestoreImprovement(ctx, "w", "user", "gap", "done"); !errors.Is(err, ErrGapAlreadyClosed) {
			t.Fatalf("reopening %s: %v", status, err)
		}
	}
}
