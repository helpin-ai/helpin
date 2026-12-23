package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// LatestVerificationTurn scopes verification advice to a visitor's current request.
func (r *SupportMessageRepository) LatestVerificationTurn(ctx context.Context, workspace, conversation string) (*model.SupportMessage, error) {
	var m model.SupportMessage
	err := r.db.WithContext(ctx).Select("id, content, metadata, created_at").Where(
		"workspace_id = ? AND conversation_id = ? AND sender_type = 'customer' AND message_type = 'reply' AND NOT is_internal", workspace, conversation).
		Order("created_at DESC, id DESC").Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}
