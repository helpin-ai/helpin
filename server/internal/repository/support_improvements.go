package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

func improvementQueue(q *gorm.DB, alias string, filter model.SupportCoverageGapFilter) *gorm.DB {
	if filter.ImprovementView == "" {
		return q
	}
	if actor := authorization.GetActor(q.Statement.Context); actor != nil {
		if actor.UserID != filter.ReviewerID {
			return q.Where("1=0")
		}
		q = readableImprovements(q, alias, *actor)
	}
	if filter.ImprovementID != "" {
		q = q.Where(alias+".id = ?", filter.ImprovementID)
	}
	// Shared queues depend only on the workspace decision. Personal follows
	// and saved drafts must never hide an open improvement.
	switch filter.ImprovementView {
	case "needs_action":
		return q.Where(alias+".status = ?", model.SupportCoverageGapStatusOpen)
	case "resolved":
		return q.Where(alias+".status = ?", model.SupportCoverageGapStatusDone)
	case "ignored":
		return q.Where(alias+".status = ?", model.SupportCoverageGapStatusRejected)
	case "review", "following":
		// Existing personal views are still available at their original URLs.
	default:
		return q.Where("1=0")
	}
	join := fmt.Sprintf("JOIN support_improvement_follows f ON f.workspace_id = %s.workspace_id AND f.gap_id = %s.id AND f.user_id = ?", alias, alias)
	if filter.ImprovementView == "following" {
		return q.Joins(join, filter.ReviewerID)
	}
	return q.Joins("LEFT "+join, filter.ReviewerID).Where(alias+".status = ? AND f.gap_id IS NULL", model.SupportCoverageGapStatusOpen)
}

func (r *SupportCoverageRepository) SetImprovementFollow(ctx context.Context, workspaceID, userID, gapID string, follow bool, decision string) error {
	db := r.db.WithContext(ctx)
	if !follow {
		return db.Where("workspace_id = ? AND user_id = ? AND gap_id = ?", workspaceID, userID, gapID).Delete(&model.SupportImprovementFollow{}).Error
	}
	// A retry preserves the original observation window. The SELECT checks workspace and gap together.
	tx := db.Exec(`INSERT INTO support_improvement_follows (workspace_id, user_id, gap_id, followed_at, decision)
        SELECT workspace_id, ?, id, ?, ? FROM support_coverage_gaps WHERE workspace_id = ? AND id = ? AND status <> ?
        ON CONFLICT (workspace_id, user_id, gap_id) DO UPDATE SET decision = excluded.decision
        WHERE excluded.decision = 'kept_answer' AND support_improvement_follows.decision <> excluded.decision`, userID, time.Now().UTC(), decision, workspaceID, gapID, model.SupportCoverageGapStatusMerged)
	if tx.Error != nil || tx.RowsAffected > 0 {
		return tx.Error
	}
	var n int64
	if err := db.Model(&model.SupportImprovementFollow{}).Where("workspace_id = ? AND user_id = ? AND gap_id = ?", workspaceID, userID, gapID).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
