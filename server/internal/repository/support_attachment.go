package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// SupportAttachmentRepository handles DB operations for support attachments.
type SupportAttachmentRepository struct {
	db *gorm.DB
}

// NewSupportAttachmentRepository creates a new SupportAttachmentRepository.
func NewSupportAttachmentRepository(db *gorm.DB) *SupportAttachmentRepository {
	return &SupportAttachmentRepository{db: db}
}

// Create inserts a support attachment record.
func (r *SupportAttachmentRepository) Create(ctx context.Context, attachment *model.SupportAttachment) error {
	if err := r.db.WithContext(ctx).Create(attachment).Error; err != nil {
		return fmt.Errorf("create support attachment: %w", err)
	}
	return nil
}

// GetByID returns a support attachment by its ID.
func (r *SupportAttachmentRepository) GetByID(ctx context.Context, id string) (*model.SupportAttachment, error) {
	var attachment model.SupportAttachment
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&attachment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get support attachment: %w", err)
	}
	return &attachment, nil
}

// GetForEmailDownload rechecks the original public reply and its attachment on
// each visit. A link must not follow a file reassigned to another message.
func (r *SupportAttachmentRepository) GetForEmailDownload(
	ctx context.Context, workspaceID, conversationID, messageID, attachmentID string,
) (*model.SupportAttachment, error) {
	var file model.SupportAttachment
	err := r.db.WithContext(ctx).Table("support_attachments AS a").
		Select("a.storage_key, a.file_name, a.content_type").
		Joins("JOIN support_messages AS m ON m.id = a.message_id AND m.workspace_id = a.workspace_id AND m.conversation_id = a.conversation_id").
		Joins("JOIN support_conversations AS c ON c.id = m.conversation_id AND c.workspace_id = m.workspace_id").
		Joins("JOIN workspaces AS w ON w.id = c.workspace_id").
		Where("a.workspace_id = ? AND a.conversation_id = ? AND a.message_id = ? AND a.id = ?",
			workspaceID, conversationID, messageID, attachmentID).
		Where("a.is_uploaded = true AND a.storage_key <> '' AND c.anonymized_at IS NULL").
		Where("m.deleted_at IS NULL AND m.is_internal = false AND m.system_event_type IS NULL").
		Where("m.message_type = 'reply' AND m.sender_type IN ?", []string{"user", "agent", "ai"}).
		Take(&file).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get support email attachment: %w", err)
	}
	return &file, nil
}

// EmailLinkDelivery returns the original To address only while that same
// customer and public reply still belong to the unmerged conversation.
func (r *SupportAttachmentRepository) EmailLinkDelivery(
	ctx context.Context, workspaceID, conversationID, messageID, deliveryID, linkSuffix string,
) (*model.SupportEmailLog, error) {
	query := r.db.WithContext(ctx).Table("support_email_logs AS l").
		Joins("JOIN support_conversations AS c ON c.workspace_id = l.workspace_id AND c.id = l.conversation_id").
		Joins("JOIN support_messages AS m ON m.workspace_id = c.workspace_id AND m.conversation_id = c.id AND m.id = ?", messageID).
		Where("l.workspace_id = ? AND l.conversation_id = ? AND l.direction = 'outbound'", workspaceID, conversationID).
		Where("l.postmark_message_id IS NOT NULL AND l.bounced_at IS NULL AND l.status IN ?", []string{"sent", "delivered", "opened"}).
		Where("c.merged_into_id IS NULL AND c.merge_revision = m.merge_revision AND c.anonymized_at IS NULL").
		Where("c.status <> 'spam' AND c.email_unsubscribed = false AND c.primary_recipient_state <> ?", model.SupportPrimaryRecipientStateUnconfirmed).
		Where("lower(trim(l.to_email)) = lower(trim(c.customer_email)) AND trim(l.to_email) <> ''")
	if deliveryID != "" {
		query = query.Select("l.id, l.to_email, l.message_ids").Where("l.id = ?", deliveryID)
	} else {
		// The first version of managed links predates the sealed delivery ID.
		// Match the exact link in memory to keep the token out of SQL logs.
		query = query.Select("l.id, l.to_email, l.message_ids, l.stripped_text").Order("l.created_at ASC")
		if r.db.Dialector.Name() == "postgres" {
			query = query.Where("? = ANY(l.message_ids)", messageID)
		}
	}
	var rows []model.SupportEmailLog
	if err := query.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lookup attachment email delivery: %w", err)
	}
	for i := range rows {
		if !slices.Contains(rows[i].MessageIDs, messageID) {
			continue
		}
		if deliveryID != "" || (linkSuffix != "" && strings.Contains(rows[i].StrippedText+"\n", linkSuffix+"\n")) {
			return &rows[i], nil
		}
	}
	return nil, nil
}

// ConfirmUpload marks a support attachment as uploaded.
func (r *SupportAttachmentRepository) ConfirmUpload(ctx context.Context, id string) error {
	result := r.db.WithContext(ctx).
		Model(&model.SupportAttachment{}).
		Where("id = ?", id).
		Update("is_uploaded", true)
	if result.Error != nil {
		return fmt.Errorf("confirm support attachment upload: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("support attachment not found")
	}
	return nil
}

// UpdateStorageKey sets the storage key and public URL on a support attachment.
func (r *SupportAttachmentRepository) UpdateStorageKey(ctx context.Context, id, storageKey, publicURL string) error {
	result := r.db.WithContext(ctx).
		Model(&model.SupportAttachment{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"storage_key": storageKey,
			"public_url":  publicURL,
		})
	if result.Error != nil {
		return fmt.Errorf("update support attachment storage key: %w", result.Error)
	}
	return nil
}

// LinkToMessage sets the message_id on the given attachment IDs.
func (r *SupportAttachmentRepository) LinkToMessage(ctx context.Context, attachmentIDs []string, conversationID, messageID string) error {
	if len(attachmentIDs) == 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).
		Model(&model.SupportAttachment{}).
		Where("id IN ? AND conversation_id = ? AND is_uploaded = true", attachmentIDs, conversationID).
		Update("message_id", messageID).Error; err != nil {
		return fmt.Errorf("link support attachments to message: %w", err)
	}
	return nil
}

// DiscardDraft removes an unclaimed file owned by the teammate. A competing
// successful send wins ownership of the file if it claims the row first.
func (r *SupportAttachmentRepository) DiscardDraft(ctx context.Context, workspaceID, userID, id string) (string, error) {
	var file model.SupportAttachment
	result := r.db.WithContext(ctx).Clauses(clause.Returning{}).
		Where("id = ? AND workspace_id = ? AND uploaded_by_id = ? AND uploaded_by_type = 'user' AND conversation_id IS NULL AND message_id IS NULL", id, workspaceID, userID).
		Delete(&file)
	return file.StorageKey, result.Error
}

// ClaimDraftAttachments assigns the entire set of staged teammate uploads to
// the first outbound message. The caller owns the message creation transaction.
func (r *SupportAttachmentRepository) ClaimDraftAttachments(ctx context.Context, ids []string, msg *model.SupportMessage) error {
	result := r.db.WithContext(ctx).Model(&model.SupportAttachment{}).
		Where("id IN ? AND workspace_id = ? AND uploaded_by_type = ? AND uploaded_by_id = ? AND is_uploaded = ? AND conversation_id IS NULL AND message_id IS NULL",
			ids, msg.WorkspaceID, "user", msg.SenderUserID, true).
		Updates(map[string]any{"conversation_id": msg.ConversationID, "message_id": msg.ID})
	if result.Error != nil {
		return fmt.Errorf("claim draft attachments: %w", result.Error)
	}
	if result.RowsAffected != int64(len(ids)) {
		return fmt.Errorf("one or more attachments are unavailable")
	}
	return nil
}

// ValidateWidgetAttachments verifies that the complete set belongs to one
// widget session and has not already been consumed by another message.
func (r *SupportAttachmentRepository) ValidateWidgetAttachments(
	ctx context.Context,
	attachmentIDs []string,
	workspaceID, sessionID string,
	conversationID *string,
) error {
	ids := uniqueNonEmptyStrings(attachmentIDs)
	if len(ids) == 0 {
		return fmt.Errorf("attachment_ids are invalid")
	}
	query := r.widgetAttachmentScope(ctx, ids, workspaceID, sessionID, conversationID)
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return fmt.Errorf("validate widget attachments: %w", err)
	}
	if count != int64(len(ids)) {
		return fmt.Errorf("one or more attachments are unavailable")
	}
	return nil
}

// LinkWidgetAttachments claims all validated uploads for one message. The
// scoped update prevents attachment IDs from crossing sessions or threads.
func (r *SupportAttachmentRepository) LinkWidgetAttachments(
	ctx context.Context,
	attachmentIDs []string,
	workspaceID, sessionID, conversationID, messageID string,
	expectedConversationID *string,
) error {
	ids := uniqueNonEmptyStrings(attachmentIDs)
	if len(ids) == 0 {
		return fmt.Errorf("attachment_ids are invalid")
	}
	result := r.widgetAttachmentScope(ctx, ids, workspaceID, sessionID, expectedConversationID).
		Updates(map[string]any{"conversation_id": conversationID, "message_id": messageID})
	if result.Error != nil {
		return fmt.Errorf("link widget attachments: %w", result.Error)
	}
	if result.RowsAffected != int64(len(ids)) {
		return fmt.Errorf("one or more attachments are unavailable")
	}
	return nil
}

func (r *SupportAttachmentRepository) widgetAttachmentScope(
	ctx context.Context,
	attachmentIDs []string,
	workspaceID, sessionID string,
	conversationID *string,
) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&model.SupportAttachment{}).
		Where("id IN ? AND workspace_id = ? AND session_id = ? AND uploaded_by_type = ? AND is_uploaded = ? AND message_id IS NULL",
			attachmentIDs, workspaceID, sessionID, "customer", true)
	if conversationID == nil || strings.TrimSpace(*conversationID) == "" {
		return query.Where("conversation_id IS NULL")
	}
	return query.Where("conversation_id IS NULL OR conversation_id = ?", strings.TrimSpace(*conversationID))
}

// Portal uploads are bound to intake or exactly one request conversation.
func (r *SupportAttachmentRepository) PortalAttachmentOwned(ctx context.Context, id, workspaceID, sessionID, conversationID string) bool {
	query := r.db.WithContext(ctx).Model(&model.SupportAttachment{}).
		Where("id = ? AND workspace_id = ? AND session_id = ? AND uploaded_by_type = ? AND message_id IS NULL", id, workspaceID, sessionID, "customer")
	if conversationID == "" {
		query = query.Where("conversation_id IS NULL")
	} else {
		query = query.Where("conversation_id = ?", conversationID)
	}
	var count int64
	return query.Count(&count).Error == nil && count == 1
}

func (r *SupportAttachmentRepository) portalScope(ctx context.Context, ids []string, workspaceID, sessionID, conversationID string) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&model.SupportAttachment{}).
		Where("id IN ? AND workspace_id = ? AND session_id = ? AND uploaded_by_type = ? AND is_uploaded = ? AND message_id IS NULL", ids, workspaceID, sessionID, "customer", true)
	if conversationID == "" {
		return query.Where("conversation_id IS NULL")
	}
	return query.Where("conversation_id = ?", conversationID)
}

func (r *SupportAttachmentRepository) ValidatePortalAttachments(ctx context.Context, ids []string, workspaceID, sessionID, conversationID string) error {
	if len(ids) == 0 || len(uniqueNonEmptyStrings(ids)) != len(ids) {
		return fmt.Errorf("attachment_ids are invalid")
	}
	var count int64
	if err := r.portalScope(ctx, ids, workspaceID, sessionID, conversationID).Count(&count).Error; err != nil {
		return err
	}
	if count != int64(len(ids)) {
		return fmt.Errorf("one or more attachments are unavailable")
	}
	return nil
}

func (r *SupportAttachmentRepository) LinkPortalAttachments(ctx context.Context, ids []string, workspaceID, sessionID, expectedConversationID, conversationID, messageID string) error {
	if len(ids) == 0 || len(uniqueNonEmptyStrings(ids)) != len(ids) {
		return fmt.Errorf("attachment_ids are invalid")
	}
	result := r.portalScope(ctx, ids, workspaceID, sessionID, expectedConversationID).Updates(map[string]any{"conversation_id": conversationID, "message_id": messageID})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(len(ids)) {
		return fmt.Errorf("one or more attachments are unavailable")
	}
	return nil
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// ListByMessageIDs returns uploaded attachments for a batch of message IDs.
func (r *SupportAttachmentRepository) ListByMessageIDs(ctx context.Context, messageIDs []string) ([]model.SupportAttachment, error) {
	if len(messageIDs) == 0 {
		return nil, nil
	}
	var attachments []model.SupportAttachment
	if err := r.db.WithContext(ctx).
		Where("message_id IN ? AND (is_uploaded = true OR processing_status <> '')", messageIDs).
		Order("created_at ASC").
		Find(&attachments).Error; err != nil {
		return nil, fmt.Errorf("list support attachments by message IDs: %w", err)
	}
	return attachments, nil
}

// Delete removes a support attachment record.
func (r *SupportAttachmentRepository) Delete(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.SupportAttachment{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("delete support attachment: %w", err)
	}
	return nil
}

// CompleteInbound updates the placeholder created atomically with the message.
func (r *SupportAttachmentRepository) CompleteInbound(ctx context.Context, a *model.SupportAttachment) error {
	result := r.db.WithContext(ctx).Model(&model.SupportAttachment{}).
		Where("id = ? AND workspace_id = ? AND message_id = ?", a.ID, a.WorkspaceID, a.MessageID).
		Updates(map[string]any{"file_name": gorm.Expr("COALESCE(NULLIF(?, ''), file_name)", a.FileName), "storage_key": a.StorageKey, "public_url": a.PublicURL, "file_size": a.FileSize, "content_type": a.ContentType, "is_uploaded": true, "processing_status": "", "processing_error": ""})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
