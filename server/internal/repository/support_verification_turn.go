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

// VerificationTurnAnswered concerns inbox guidance only. A public answer
// clears the prompt, but does not clear delivery restrictions on that turn.
func (r *SupportMessageRepository) VerificationTurnAnswered(ctx context.Context, workspace, conversation string) (bool, error) {
	var last model.SupportMessage
	err := r.db.WithContext(ctx).Select("sender_type").Where(
		"workspace_id = ? AND conversation_id = ? AND sender_type IN ? AND message_type = 'reply' AND NOT is_internal",
		workspace, conversation, []string{"customer", "user", "agent", "ai"}).
		Order("created_at DESC, id DESC").Take(&last).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil && last.SenderType != "customer", err
}

// VerificationAttachmentNames reads the stored filenames rather than trusting
// message text or a client-supplied filename.
func VerificationAttachmentNames(ctx context.Context, db *gorm.DB, workspace, id string, ids []string) ([]model.SupportAttachmentPayload, error) {
	var files []model.SupportAttachmentPayload
	err := db.WithContext(ctx).Model(&model.SupportAttachment{}).Select("id, file_name").Where("workspace_id = ? AND (conversation_id = ? OR conversation_id IS NULL) AND id IN ?", workspace, id, ids).Scan(&files).Error
	return files, err
}
