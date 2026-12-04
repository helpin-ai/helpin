package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// GetSlackTurn binds a delivery request to the authenticated human turn in its chat.
func (r *AgentRunMessageRepository) GetSlackTurn(ctx context.Context, workspaceID, chatID, turnID, userID string) (*model.AgentRunMessage, error) {
	var message model.AgentRunMessage
	err := r.db.WithContext(ctx).Where("workspace_id = ? AND dock_chat_id = ? AND id = ? AND role = 'user' AND actor_user_id = ? AND delivery_status <> 'failed'", workspaceID, chatID, turnID, userID).First(&message).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get Slack turn: %w", err)
	}
	return &message, nil
}
