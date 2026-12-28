package repository

import (
	"context"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm/clause"
)

const verificationReady = "verification_ready"

// FinishVerificationOffer settles the current turn alongside its invitation.
// An ignored invitation must never cause a retry, nudge, or automatic email.
func (r *AIMessageProcessingRepository) FinishVerificationOffer(ctx context.Context, turn *model.AIMessageProcessing) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("workspace_id=? AND conversation_id=? AND source_message_id=? AND id=? AND status='processing' AND reply_message_id IS NULL", turn.WorkspaceID, turn.ConversationID, turn.SourceMessageID, turn.ID).
		Updates(map[string]any{"status": "completed", "updated_at": time.Now().UTC()})
	return result.RowsAffected == 1, result.Error
}

// QueueVerificationResult runs inside ChangeVerification. Only a terminal
// visitor transition can reopen the exact question Echo paused. No code,
// address, or synthetic visitor message enters the processing queue.
func (r *AIMessageProcessingRepository) QueueVerificationResult(ctx context.Context, c *model.SupportConversation, p model.SupportEmailVerification) (bool, error) {
	if p.AISourceMessageID == nil || p.AIRunID == nil || c.AIActiveRunID == nil || *p.AIRunID != *c.AIActiveRunID ||
		c.LastPublicMessageID == nil || *c.LastPublicMessageID != *p.AISourceMessageID || c.AIControlVersion != p.AIControlVersion ||
		c.WorkspaceID != p.WorkspaceID || c.ID != p.ConversationID || model.SupportAIConversationBlocked(c) {
		return false, nil
	}
	result := r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("workspace_id=? AND conversation_id=? AND source_message_id=? AND status='completed' AND reply_message_id IS NULL", p.WorkspaceID, p.ConversationID, *p.AISourceMessageID).
		Updates(map[string]any{"status": verificationReady, "updated_at": time.Now().UTC()})
	return result.RowsAffected == 1, result.Error
}

func (r *AIMessageProcessingRepository) ReadyVerifications(ctx context.Context, cutoff time.Time, limit int) ([]model.AIMessageProcessing, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []model.AIMessageProcessing
	err := r.db.WithContext(ctx).Where("status = ? AND updated_at < ?", verificationReady, cutoff).Order("updated_at,id").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *AIMessageProcessingRepository) RetireVerifiedQuestion(ctx context.Context, workspace, conversation, source string) error {
	return r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("workspace_id=? AND conversation_id=? AND source_message_id=? AND status=?", workspace, conversation, source, verificationReady).
		Update("status", "completed").Error
}

// ClaimVerifiedQuestion arbitrates between the widget callback and the sweep.
func (r *AIMessageProcessingRepository) ClaimVerifiedQuestion(ctx context.Context, workspace, conversation, source string) (*model.AIMessageProcessing, error) {
	var row model.AIMessageProcessing
	result := r.db.WithContext(ctx).Model(&row).Clauses(clause.Returning{}).
		Where("workspace_id=? AND conversation_id=? AND source_message_id=? AND status=? AND reply_message_id IS NULL", workspace, conversation, source, verificationReady).
		Updates(map[string]any{"status": "processing", "attempts": 1, "updated_at": time.Now().UTC()})
	if result.Error != nil || result.RowsAffected != 1 {
		return nil, result.Error
	}
	return &row, nil
}
