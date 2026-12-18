package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxCoveragePairAttempts = 4

// Only compare items with a single, matching inbox. A missing, merged,
// spam or foreign conversation invalidates the whole item. An unassigned
// inbox is a real scope, distinct from a non-conversation signal.
func (r *SupportCoverageRepository) pairScopes(ctx context.Context, ws string, ids []string) *gorm.DB {
	q := r.db.WithContext(ctx).Table("support_coverage_gaps AS g").
		Where("g.workspace_id = ? AND g.status = ?", ws, model.SupportCoverageGapStatusOpen)
	q = applyHideRawEventDetectionGaps(q, "g")
	if len(ids) != 0 {
		q = q.Where("g.id IN ?", ids)
	}
	if r.db.Dialector.Name() == "sqlite" && !r.db.Migrator().HasColumn("support_conversations", "mailbox_id") {
		// In-memory fixtures without an inbox schema.
		return q.Select("g.id, 'signal' AS audience")
	}
	// Keep one row per gap in the aggregate. A HAVING filter makes the
	// planner estimate one *total* row and cross-join large inboxes.
	// Null scopes cannot satisfy the equality join, even with one another.
	return q.Select(`g.id, CASE
			WHEN COUNT(e.id) <> COUNT(c.id) THEN NULL
			WHEN COUNT(e.id) = 0 AND g.source_signal = ? THEN NULL
			WHEN COUNT(e.id) = 0 THEN 'signal'
			WHEN MIN(COALESCE(CAST(c.mailbox_id AS TEXT), '')) = MAX(COALESCE(CAST(c.mailbox_id AS TEXT), ''))
				THEN 'inbox:' || MIN(COALESCE(CAST(c.mailbox_id AS TEXT), ''))
			END AS audience`, model.SupportCoverageGapSourceDailyConversationAnalysis).
		Joins(`LEFT JOIN support_gap_evidence e ON e.workspace_id=g.workspace_id AND e.gap_id=g.id
			AND (e.conversation_id IS NOT NULL OR e.evidence_type=?)`, model.SupportCoverageGapSourceDailyConversationAnalysis).
		Joins(`LEFT JOIN support_conversations c ON c.workspace_id=g.workspace_id AND c.id=e.conversation_id
			AND c.merged_into_id IS NULL AND c.status <> ?`, model.SupportConversationStatusSpam).
		Group("g.id, g.source_signal")
}

// Share the exact eligibility predicate across the list, count, filter and
// claim paths. Invalid pairs must not consume any of the worker's budget.
func (r *SupportCoverageRepository) livePairIDs(ctx context.Context, ws string) *gorm.DB {
	// Calculate scope once per gap, regardless of how many pairs include
	// it. Materialize eligible IDs too so a cold plan cannot re-run both
	// inbox joins for every row of the surrounding list or count.
	return r.db.WithContext(ctx).Raw(`WITH scopes AS MATERIALIZED (?), valid_pairs AS MATERIALIZED (
		SELECT ms.id FROM support_coverage_gap_merge_suggestions ms
		JOIN scopes src ON src.id = ms.source_gap_id
		JOIN scopes dst ON dst.id = ms.target_gap_id AND dst.audience = src.audience
		WHERE ms.workspace_id = ? AND ms.status = ? AND ms.source_gap_id <> ms.target_gap_id
		AND NOT EXISTS (SELECT 1 FROM support_coverage_gap_pair_decisions sep
			WHERE sep.workspace_id = ms.workspace_id AND sep.pair_key = ms.pair_key
				AND sep.decision = 'keep_separate' AND sep.decided_by IS NOT NULL))
		SELECT id FROM valid_pairs`,
		r.pairScopes(ctx, ws, nil), ws, model.SupportCoverageMergeSuggestionStatusPending)
}

func (r *SupportCoverageRepository) pendingPairs(ctx context.Context, ws string) *gorm.DB {
	return r.db.WithContext(ctx).Model(&model.SupportCoverageGapMergeSuggestion{}).
		Where("workspace_id = ? AND status = ? AND id IN (?)", ws, model.SupportCoverageMergeSuggestionStatusPending, r.livePairIDs(ctx, ws))
}

const coveragePairReady = `NOT review_required AND (available_at IS NULL OR available_at <= ?) AND (lease_until IS NULL OR lease_until <= ?)`

// Include due pairs even if the workspace has no recent conversations.
// The worker retires obsolete suggestions before claiming any live pairs.
func (r *SupportCoverageRepository) ListDuePairWorkspacesAfter(ctx context.Context, after string, due time.Time, limit int) ([]string, error) {
	q := r.db.WithContext(ctx).Model(&model.SupportCoverageGapMergeSuggestion{}).
		Where("status = ?", model.SupportCoverageMergeSuggestionStatusPending).
		Where(coveragePairReady, due, due)
	return coverageWorkspaceIDsAfter(q, after, limit)
}

func coverageWorkspaceIDsAfter(q *gorm.DB, after string, limit int) ([]string, error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	if after != "" {
		q = q.Where("workspace_id > ?", after)
	}
	var ids []string
	err := q.Distinct("workspace_id").Order("workspace_id ASC").Limit(limit).Pluck("workspace_id", &ids).Error
	return ids, err
}

func (r *SupportCoverageRepository) readyPairs(ctx context.Context, ws string, now time.Time) *gorm.DB {
	return r.pendingPairs(ctx, ws).Where(coveragePairReady, now, now)
}

func (r *SupportCoverageRepository) CountReadyPairs(ctx context.Context, ws string) (int64, error) {
	var count int64
	err := r.readyPairs(ctx, ws, time.Now().UTC()).Count(&count).Error
	return count, err
}

func (r *SupportCoverageRepository) RetireStalePairs(ctx context.Context, ws string) (int64, error) {
	// Limit housekeeping writes separately. The live predicate is independent
	// of how many stale records have already been retired.
	ids := r.db.WithContext(ctx).Model(&model.SupportCoverageGapMergeSuggestion{}).Select("id").
		Where("workspace_id = ? AND status = ? AND id NOT IN (?)", ws, model.SupportCoverageMergeSuggestionStatusPending, r.livePairIDs(ctx, ws)).
		Order("created_at ASC, id ASC").Limit(500)
	changed := r.db.WithContext(ctx).Model(&model.SupportCoverageGapMergeSuggestion{}).
		Where("workspace_id = ? AND status = ? AND id IN (?)", ws, model.SupportCoverageMergeSuggestionStatusPending, ids).
		Updates(map[string]any{"status": "obsolete", "lease_id": nil, "lease_until": nil})
	return changed.RowsAffected, changed.Error
}

// Claim one at a time in stable creation order. Processed rows leave the ready
// set, so progress never relies on an offset or on the top 1,000 open gaps.
func (r *SupportCoverageRepository) ClaimCoveragePair(ctx context.Context, ws string, now time.Time) (*model.SupportCoverageGapMergeSuggestion, error) {
	var pair model.SupportCoverageGapMergeSuggestion
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := r.WithTx(tx).readyPairs(ctx, ws, now).Order("created_at ASC, id ASC").Limit(1)
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		if err := q.Find(&pair).Error; err != nil || pair.ID == "" {
			return err
		}
		lease, until := uuid.NewString(), now.Add(3*time.Minute)
		pair.LeaseID, pair.LeaseUntil = &lease, &until
		return tx.Model(&pair).Updates(map[string]any{"lease_id": lease, "lease_until": until}).Error
	})
	if err != nil || pair.ID == "" {
		return nil, err
	}
	return &pair, nil
}

var ErrCoveragePairLeaseLost = errors.New("coverage pair changed or lease expired")

// A worker can defer only its own claim. Exhausted retries remain visible
// for human review, without occupying another automation slot.
func (r *SupportCoverageRepository) DeferCoveragePair(ctx context.Context, pair model.SupportCoverageGapMergeSuggestion, technicalFailure bool) error {
	if pair.LeaseID == nil {
		return ErrCoveragePairLeaseLost
	}
	attempts := pair.AttemptCount + 1
	now := time.Now().UTC()
	changes := map[string]any{"lease_id": nil, "lease_until": nil, "attempt_count": attempts,
		"review_required": !technicalFailure || attempts >= maxCoveragePairAttempts,
		"available_at":    now.Add(time.Minute << min(2*attempts, 10))}
	update := r.db.WithContext(ctx).Model(&model.SupportCoverageGapMergeSuggestion{}).
		Where("workspace_id = ? AND id = ? AND status = ? AND lease_id = ? AND lease_until > ?", pair.WorkspaceID, pair.ID, model.SupportCoverageMergeSuggestionStatusPending, *pair.LeaseID, now).Updates(changes)
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected == 0 {
		return ErrCoveragePairLeaseLost
	}
	return nil
}

// Apply a review decision atomically. Stale suggestions and expired workers
// may never overrule a newer review or merge into a closed destination.
func (r *SupportCoverageRepository) ResolveCoveragePair(ctx context.Context, ws, id, userID string, claim *model.SupportCoverageGapMergeSuggestion, merge bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := r.WithTx(tx)
		q := repo.pendingPairs(ctx, ws).Where("id = ?", id)
		if claim != nil {
			if merge || claim.LeaseID == nil {
				return ErrCoveragePairLeaseLost
			}
			q = q.Where("lease_id = ? AND lease_until > ?", *claim.LeaseID, time.Now().UTC())
		} else if userID == "" {
			return fmt.Errorf("reviewer required")
		}
		var current model.SupportCoverageGapMergeSuggestion
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrCoveragePairLeaseLost
			}
			return err
		}
		if claim != nil {
			if claim.SourceGap == nil || claim.TargetGap == nil {
				return ErrCoveragePairLeaseLost
			}
			var gaps []model.SupportCoverageGap
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "updated_at", "status").
				Where("workspace_id = ? AND id IN ? AND status = ?", ws, []string{current.SourceGapID, current.TargetGapID}, model.SupportCoverageGapStatusOpen).
				Order("id ASC").Find(&gaps).Error; err != nil {
				return err
			}
			if len(gaps) != 2 {
				return ErrCoveragePairLeaseLost
			}
			for _, gap := range gaps {
				expected := claim.SourceGap
				if gap.ID == current.TargetGapID {
					expected = claim.TargetGap
				}
				if gap.ID != expected.ID || !gap.UpdatedAt.Equal(expected.UpdatedAt) {
					return ErrCoveragePairLeaseLost
				}
			}
		}
		if !merge {
			return repo.KeepSeparateMergeSuggestion(ctx, ws, current.ID, userID)
		}
		if err := repo.MergeGaps(ctx, ws, current.SourceGapID, current.TargetGapID); err != nil {
			return err
		}
		return repo.MarkMergeSuggestionReviewed(ctx, ws, id, model.SupportCoverageMergeSuggestionStatusApplied, userID)
	})
}
