package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	rebuildJobs          = "support_coverage_rebuild_jobs"
	rebuildItems         = "support_coverage_rebuild_items"
	rebuildLeaseDuration = 5 * time.Minute
	maxRebuildAttempts   = 4
)

var ErrCoverageRebuildLeaseLost = errors.New("coverage rebuild lease expired or replaced")
var ErrCoverageRebuildBusy = errors.New("coverage rebuild already running")

type CoverageRebuildJob struct {
	WorkspaceID      string
	DueAt            *time.Time
	LeaseID          *string
	LeaseUntil       *time.Time
	AfterGapID       *string
	Failures         int
	RefreshRequested bool
	Policy           CoverageRebuildPolicy `gorm:"-"`
	HasBaseline      bool                  `gorm:"-"`
}

type CoverageRebuildProgress struct {
	Total     int        `json:"total"`
	Reused    int        `json:"reused,omitempty"`
	Checked   int        `json:"checked"`
	Waiting   int        `json:"waiting"`
	Exhausted int        `json:"exhausted"`
	Next      *time.Time `json:"next,omitempty"`
}

func (r *SupportCoverageRepository) ListDueRebuildWorkspacesAfter(ctx context.Context, after string, due time.Time, limit int) ([]string, error) {
	q := r.db.WithContext(ctx).Table(rebuildJobs).Where("due_at <= ? AND (lease_until IS NULL OR lease_until <= ?)", due, due)
	return coverageWorkspaceIDsAfter(q, after, limit)
}

// ClaimCoverageRebuild stores IDs and input hashes. Titles, inboxes,
// decisions and embeddings come from live rows on each comparison.
// New work joins a sweep without resetting unchanged items' retry budgets.
func (r *SupportCoverageRepository) ClaimCoverageRebuild(ctx context.Context, ws string, start, manual bool, now time.Time, policy CoverageRebuildPolicy) (*CoverageRebuildJob, error) {
	if ws == "" {
		return nil, errors.New("coverage rebuild workspace required")
	}
	var claimed *CoverageRebuildJob
	busy := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if start {
			if err := tx.Exec("INSERT INTO "+rebuildJobs+" (workspace_id, due_at) VALUES (?,?) ON CONFLICT (workspace_id) DO NOTHING", ws, now).Error; err != nil {
				return err
			}
		}
		var job CoverageRebuildJob
		if err := tx.Table(rebuildJobs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id=?", ws).Limit(1).Find(&job).Error; err != nil {
			return err
		}
		if job.WorkspaceID == "" || (!start && (job.DueAt == nil || job.DueAt.After(now))) {
			return nil
		}
		busy = job.LeaseUntil != nil && job.LeaseUntil.After(now)
		if busy {
			// Never rewrite the current page out from under its worker. Make
			// observations arriving mid-sweep discoverable after it releases.
			if start && !manual {
				return tx.Table(rebuildJobs).Where("workspace_id=?", ws).Update("refresh_requested", true).Error
			}
			return nil
		}
		job.Policy = policy
		fresh := manual && job.DueAt == nil
		if manual {
			// A deliberate retry may run immediately. A completed sweep starts
			// over only on a fresh request, never just because a worker woke up.
			if fresh {
				job.AfterGapID = nil
			}
			job.Failures = 0
		}
		repo := r.WithTx(tx)
		if err := repo.reconcileRebuildInputs(ctx, ws, policy); err != nil {
			return err
		}
		if fresh {
			// Compare against the previous keys before clearing them, so an
			// explicit check retires stale suggestions just like a scheduled one.
			if err := tx.Table(rebuildItems).Where("workspace_id=?", ws).Updates(resetRebuildItem()).Error; err != nil {
				return err
			}
		} else if manual {
			if err := tx.Table(rebuildItems).Where("workspace_id=? AND state='pending'", ws).Update("retry_at", nil).Error; err != nil {
				return err
			}
		}
		var n struct {
			Baseline    int
			Outstanding int
		}
		if err := tx.Table(rebuildItems).Where("workspace_id=?", ws).Select("COUNT(CASE WHEN baseline THEN 1 END) AS baseline, COUNT(CASE WHEN NOT baseline AND state<>'exhausted' THEN 1 END) AS outstanding").Scan(&n).Error; err != nil {
			return err
		}
		job.HasBaseline = n.Baseline > 0
		if !manual && job.DueAt == nil && n.Outstanding == 0 {
			return nil
		}
		token, until := uuid.NewString(), now.Add(rebuildLeaseDuration)
		job.LeaseID, job.LeaseUntil = &token, &until
		if err := tx.Table(rebuildJobs).Where("workspace_id=?", ws).Updates(map[string]any{
			"lease_id": token, "lease_until": until, "refresh_requested": false, "due_at": now, "after_gap_id": job.AfterGapID, "failures": job.Failures,
		}).Error; err != nil {
			return err
		}
		claimed = &job
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("claim coverage rebuild: %w", err)
	}
	if busy {
		return nil, ErrCoverageRebuildBusy
	}
	return claimed, nil
}

type CoverageRebuildEdge struct{ SourceGapID, TargetGapID string }

// Keep only IDs from earlier pages so the new links respect existing
// groups without loading a workspace's entire set of vectors into memory.
func (r *SupportCoverageRepository) ListCoverageRebuildEdges(ctx context.Context, ws string) ([]CoverageRebuildEdge, error) {
	var edges []CoverageRebuildEdge
	err := r.pendingPairs(ctx, ws).Select("source_gap_id,target_gap_id").Scan(&edges).Error
	return edges, err
}

// WithRebuildLease fences both the page writes and the cursor in one
// transaction. Model calls are always made before taking this row lock.
func (r *SupportCoverageRepository) WithRebuildLease(ctx context.Context, job *CoverageRebuildJob, fn func(*SupportCoverageRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		lock := tx.Table(rebuildJobs).Where("workspace_id=? AND lease_id=? AND lease_until>?", job.WorkspaceID, job.LeaseID, now).Update("lease_until", now.Add(rebuildLeaseDuration))
		if lock.Error != nil {
			return lock.Error
		}
		if lock.RowsAffected != 1 {
			return ErrCoverageRebuildLeaseLost
		}
		return fn(r.WithTx(tx))
	})
}

// The current batch is scored once internally, then against each page
// of completed gaps. The two sets are disjoint, even on retry.
type CoverageRebuildBlock struct {
	IDs     []string
	Earlier []string
	Cross   bool
	More    bool
}

func (r *SupportCoverageRepository) NextCoverageRebuildBlock(ctx context.Context, job *CoverageRebuildJob, cutoff time.Time, size int) (CoverageRebuildBlock, error) {
	var b CoverageRebuildBlock
	ids := func(state string) *gorm.DB {
		return r.db.WithContext(ctx).Table(rebuildItems).Where("workspace_id=? AND state=?", job.WorkspaceID, state).Order("gap_id ASC")
	}
	if err := ids("active").Pluck("gap_id", &b.IDs).Error; err != nil {
		return b, err
	}
	if len(b.IDs) == 0 {
		err := ids("pending").Where("retry_at IS NULL OR retry_at<=?", cutoff).Limit(size).Pluck("gap_id", &b.IDs).Error
		return b, err
	}
	b.Cross = true
	earlier, err := r.earlierRebuildIDs(ctx, job, size)
	if err != nil {
		return b, err
	}
	b.Earlier = earlier
	if len(b.Earlier) > size {
		b.Earlier = b.Earlier[:size]
		b.More = true
	}
	return b, nil
}

func rebuildDelay(attempt int) time.Duration { return 15 * time.Minute << min(2*(attempt-1), 6) }

// AdvanceCoverageRebuild runs inside WithRebuildLease after saving the
// suggestions. A bad vector retries independently of the rest of its page.
func (r *SupportCoverageRepository) AdvanceCoverageRebuild(ctx context.Context, job *CoverageRebuildJob, block CoverageRebuildBlock, missing, obsolete []string, now time.Time) error {
	update := func(ids []string, fields map[string]any) error {
		if len(ids) == 0 {
			return nil
		}
		return r.db.WithContext(ctx).Table(rebuildItems).Where("workspace_id=? AND gap_id IN ?", job.WorkspaceID, ids).Updates(fields).Error
	}
	if len(obsolete) > 0 {
		if err := r.db.WithContext(ctx).Exec("DELETE FROM "+rebuildItems+" WHERE workspace_id=? AND gap_id IN ?", job.WorkspaceID, obsolete).Error; err != nil {
			return err
		}
	}
	state := "active"
	var after *string
	if block.Cross {
		if block.More {
			after = &block.Earlier[len(block.Earlier)-1]
		} else {
			state = "done"
		}
	}
	if err := update(block.IDs, map[string]any{"state": state, "retry_at": nil}); err != nil {
		return err
	}
	if len(missing) > 0 {
		for attempt := maxRebuildAttempts; attempt > 0; attempt-- {
			fields := map[string]any{"baseline": false, "attempts": attempt, "state": "pending", "retry_at": now.Add(rebuildDelay(attempt))}
			if attempt == maxRebuildAttempts {
				fields["state"] = "exhausted"
				fields["retry_at"] = nil
			}
			if err := r.db.WithContext(ctx).Table(rebuildItems).Where("workspace_id=? AND gap_id IN ? AND attempts=?", job.WorkspaceID, missing, attempt-1).Updates(fields).Error; err != nil {
				return err
			}
		}
	}
	job.AfterGapID = after
	job.Failures = 0
	return r.db.WithContext(ctx).Table(rebuildJobs).Where("workspace_id=?", job.WorkspaceID).Updates(map[string]any{"after_gap_id": after, "failures": 0}).Error
}

// FinishCoverageRebuild saves the run receipt and releases the lease in
// one transaction. If the receipt cannot be written the page state remains
// resumable, including the last fully checked page.
func (r *SupportCoverageRepository) FinishCoverageRebuild(ctx context.Context, job *CoverageRebuildJob, interrupted bool, save func(*SupportCoverageRepository, CoverageRebuildProgress) error) (CoverageRebuildProgress, error) {
	var progress CoverageRebuildProgress
	err := r.WithRebuildLease(ctx, job, func(repo *SupportCoverageRepository) error {
		db := repo.db.WithContext(ctx)
		if err := db.Table(rebuildItems).Select(`COUNT(CASE WHEN NOT baseline THEN 1 END) AS total,
    COUNT(CASE WHEN baseline THEN 1 END) AS reused,
    COUNT(CASE WHEN NOT baseline AND state='done' THEN 1 END) AS checked,
    COUNT(CASE WHEN state='pending' AND retry_at IS NOT NULL THEN 1 END) AS waiting,
    COUNT(CASE WHEN state='exhausted' THEN 1 END) AS exhausted`).Where("workspace_id=?", job.WorkspaceID).Scan(&progress).Error; err != nil {
			return err
		}
		var current CoverageRebuildJob
		if err := db.Table(rebuildJobs).Select("refresh_requested").Where("workspace_id=?", job.WorkspaceID).Take(&current).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		switch {
		case interrupted:
			job.Failures++
			if job.Failures < maxRebuildAttempts {
				due := now.Add(rebuildDelay(job.Failures))
				progress.Next = &due
			}
		case current.RefreshRequested || progress.Total > progress.Checked+progress.Waiting+progress.Exhausted:
			progress.Next = &now
		case progress.Waiting > 0:
			var row struct{ RetryAt time.Time }
			if err := db.Table(rebuildItems).Select("retry_at").Where("workspace_id=? AND state='pending'", job.WorkspaceID).Order("retry_at ASC").Take(&row).Error; err != nil {
				return err
			}
			progress.Next = &row.RetryAt
		}
		if save != nil {
			if err := save(repo, progress); err != nil {
				return err
			}
		}
		if progress.Next == nil && !interrupted {
			if err := db.Table(rebuildItems).Where("workspace_id=? AND state='done' AND NOT baseline", job.WorkspaceID).Update("baseline", true).Error; err != nil {
				return err
			}
		}
		return db.Table(rebuildJobs).Where("workspace_id=?", job.WorkspaceID).Updates(map[string]any{
			"lease_id": nil, "lease_until": nil, "due_at": progress.Next, "failures": job.Failures,
		}).Error
	})
	return progress, err
}
