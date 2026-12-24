package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// CheckSubmissionBurst serializes attempts within one workspace and source bucket.
// Caller must save the message in the same transaction. No cross-workspace blacklist.
func CheckSubmissionBurst(ctx context.Context, tx *gorm.DB, workspace string, d *model.SupportScreeningDecision, limit int) error {
	if d.Bucket == "" || limit <= 0 {
		return nil
	}
	db := tx.WithContext(ctx)
	selector := screeningField(db, "support_messages", "bucket") + " = ?"
	if db.Dialector.Name() == "postgres" {
		if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "support-screen:"+workspace+":"+d.Bucket).Error; err != nil {
			return fmt.Errorf("serialize support submissions: %w", err)
		}
	}
	var previous []string
	err := db.Model(&model.SupportMessage{}).Where("workspace_id = ? AND sender_type = 'customer' AND created_at >= ?", workspace, time.Now().UTC().Add(-2*time.Minute)).
		Where(selector, d.Bucket).Limit(limit).Pluck("id", &previous).Error
	if err != nil {
		return fmt.Errorf("check recent submissions: %w", err)
	}
	if len(previous) >= limit {
		d.Action = model.ScreeningReview
		d.Reason = "repeated_submission"
	}
	return nil
}

// ScreeningInterrupted returns true for a held source or a later customer
// request that needs review. A new legitimate turn doesn't revive stale work.
// Callers delivering a reply must check again under the conversation lock.
func (r *SupportMessageRepository) ScreeningInterrupted(ctx context.Context, source *model.SupportMessage) (bool, error) {
	if source == nil || source.StopsAutomation() {
		return true, nil
	}
	cutoff, err := r.ScreeningCutoff(ctx, source.WorkspaceID, source.ConversationID, source.CreatedAt)
	return !cutoff.IsZero(), err
}

// ScreeningCutoff finds the last interruption since a batch began. An audit
// decision or soft deletion must not reinstate previously cancelled work.
func (r *SupportMessageRepository) ScreeningCutoff(ctx context.Context, workspace, conversation string, since time.Time) (time.Time, error) {
	var held model.SupportMessage
	err := r.db.WithContext(ctx).Unscoped().Select("created_at").
		Where("workspace_id = ? AND conversation_id = ? AND sender_type = 'customer' AND NOT is_internal", workspace, conversation).
		Where("created_at >= ?", since).
		Where(screeningField(r.db, "support_messages", "action")+" = ?", model.ScreeningReview).
		Order("created_at DESC").Limit(1).Find(&held).Error
	if err != nil {
		return time.Time{}, fmt.Errorf("read support screening: %w", err)
	}
	return held.CreatedAt, nil
}

// Invalidate in-flight AI work under the same routing lock as message creation.
// Human ownership and recipient policy are independent. Later safe messages
// can start a fresh turn without reopening the old one.
func interruptScreenedTurn(tx *gorm.DB, m *model.SupportMessage) error {
	result := tx.Model(&model.SupportConversation{}).
		Where("workspace_id = ? AND id = ?", m.WorkspaceID, m.ConversationID).
		Where("ai_active_run_id IS NOT NULL OR ai_state = 'pending' OR assigned_agent_id IS NOT NULL").
		Where("NOT coalesce(human_takeover,false) AND assigned_user_id IS NULL AND opened_by_user_id IS NULL AND customer_requested_human_at IS NULL AND ai_paused_at IS NULL AND coalesce(ai_state,'') <> 'escalated' AND status <> 'spam'").
		Updates(map[string]any{"ai_control_version": gorm.Expr("ai_control_version + 1"), "ai_active_run_id": nil,
			"assigned_agent_id": nil, "ai_state": nil, "flow_state": model.SupportConversationFlowStateWaitingForHuman})
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	return tx.Model(&model.AIMessageProcessing{}).Where("workspace_id=? AND conversation_id=? AND status IN ?", m.WorkspaceID, m.ConversationID, []string{"processing", "waiting_for_result"}).
		Updates(map[string]any{"status": "completed", "updated_at": time.Now().UTC()}).Error
}
