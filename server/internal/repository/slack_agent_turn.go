package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// AnswerClientID finds the user request immediately preceding this answer.
// Later requests may already be present when a runtime event is replayed.
func (r *SlackRepository) AnswerClientID(ctx context.Context, answer *model.AgentRunMessage) (string, error) {
	var turn struct{ ClientMessageID string }
	err := r.db.WithContext(ctx).Table("agent_run_messages").Select("client_message_id").
		Where("workspace_id=? AND dock_chat_id=? AND run_id=? AND role='user' AND dock_chat_sequence < ?",
			answer.WorkspaceID, answer.DockChatID, answer.RunID, answer.DockChatSequence).
		Order("dock_chat_sequence DESC").Limit(1).Scan(&turn).Error
	return turn.ClientMessageID, err
}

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
