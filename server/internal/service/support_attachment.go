package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/storage"
)

const maxSupportFileSize = 100 * 1024 * 1024 // 100 MiB, displayed as 100 MB.

// SupportAttachmentService contains support attachment business logic.
type SupportAttachmentService struct {
	attachmentRepo *repository.SupportAttachmentRepository
	s3Client       *storage.S3Client
	emailLinks     *supportEmailAttachmentLinks
}

// NewSupportAttachmentService creates a new SupportAttachmentService.
func NewSupportAttachmentService(
	attachmentRepo *repository.SupportAttachmentRepository,
	s3Client *storage.S3Client,
) *SupportAttachmentService {
	return &SupportAttachmentService{
		attachmentRepo: attachmentRepo,
		s3Client:       s3Client,
	}
}

// Create validates file metadata, creates a DB record, and returns a presigned PUT URL.
func (s *SupportAttachmentService) Create(
	ctx context.Context,
	req model.CreateSupportAttachmentRequest,
	workspaceID, conversationID, uploaderType string,
	uploaderUserID, sessionID *string,
) (*model.SupportAttachmentResponse, error) {
	if s.s3Client == nil {
		return nil, fmt.Errorf("file storage is not configured")
	}
	if strings.TrimSpace(req.FileName) == "" {
		return nil, rejectSupportAttachment("file_name is required")
	}
	if req.FileSize <= 0 {
		return nil, rejectSupportAttachment("%s is empty", req.FileName)
	}
	if req.FileSize > maxSupportFileSize {
		return nil, rejectSupportAttachment("%s exceeds the maximum size of %s", req.FileName, formatByteLimit(maxSupportFileSize))
	}
	if req.ContentType == "" {
		return nil, rejectSupportAttachment("the file type of %s could not be determined", req.FileName)
	}
	if !supportAttachmentTypeAllowed(req.ContentType, uploaderType) {
		return nil, refuseSupportAttachmentType(req.FileName, req.ContentType)
	}

	conversationID = strings.TrimSpace(conversationID)
	var conversationIDPtr *string
	storageScope := ""
	if conversationID != "" {
		conversationIDPtr = &conversationID
		storageScope = conversationID
	} else if uploaderType == "user" && strings.TrimSpace(derefString(uploaderUserID)) != "" {
		storageScope = "drafts/" + strings.TrimSpace(*uploaderUserID)
	} else {
		if sessionID == nil || strings.TrimSpace(*sessionID) == "" {
			return nil, fmt.Errorf("conversation_id is required")
		}
		storageScope = "sessions/" + strings.TrimSpace(*sessionID)
	}

	attachment := &model.SupportAttachment{
		WorkspaceID:    workspaceID,
		ConversationID: conversationIDPtr,
		FileName:       strings.TrimSpace(req.FileName),
		FileSize:       req.FileSize,
		ContentType:    req.ContentType,
		UploadedByType: uploaderType,
		UploadedByID:   uploaderUserID,
		SessionID:      sessionID,
	}

	if err := s.attachmentRepo.Create(ctx, attachment); err != nil {
		return nil, err
	}

	// Draft uploads stay private to their uploader until the first message claims them.
	storageKey := fmt.Sprintf("workspaces/%s/support/%s/%s-%s",
		workspaceID, storageScope, attachment.ID, attachment.FileName)

	// Customer attachments remain private. URLs are minted for authorized
	// readers and never stored as permanent public object URLs.
	publicURL, err := s.s3Client.GeneratePresignedInlineGetURL(storageKey)
	if err != nil {
		return nil, err
	}

	if err := s.attachmentRepo.UpdateStorageKey(ctx, attachment.ID, storageKey, ""); err != nil {
		return nil, err
	}
	attachment.StorageKey = storageKey
	attachment.PublicURL = ""

	uploadURL, err := s.s3Client.GeneratePresignedPutURL(storageKey, attachment.ContentType, attachment.FileSize, false)
	if err != nil {
		return nil, fmt.Errorf("generate upload URL: %w", err)
	}

	return &model.SupportAttachmentResponse{
		Attachment: *attachment,
		UploadURL:  uploadURL,
		PublicURL:  publicURL,
	}, nil
}

// ConfirmUpload marks a support attachment as successfully uploaded.
func (s *SupportAttachmentService) ConfirmUpload(ctx context.Context, id, uploaderType string, uploaderUserID, sessionID *string) error {
	attachment, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if attachment == nil {
		return fmt.Errorf("attachment not found")
	}
	if err := authorizeSupportAttachment(attachment, uploaderType, uploaderUserID, sessionID); err != nil {
		return err
	}
	if attachment.IsUploaded {
		return nil // idempotent for the owning uploader
	}
	if err := s.checkUploadedContent(ctx, attachment); err != nil {
		return err
	}
	return s.attachmentRepo.ConfirmUpload(ctx, id)
}

// ValidateWidgetAttachments confirms that every requested attachment is an
// uploaded, unconsumed attachment owned by this widget session. A staged
// attachment has no conversation; an attachment uploaded in an existing
// thread must belong to that exact active conversation.
func (s *SupportAttachmentService) ValidateWidgetAttachments(
	ctx context.Context,
	attachmentIDs []string,
	workspaceID, sessionID string,
	conversationID *string,
) error {
	if len(attachmentIDs) == 0 {
		return nil
	}
	return s.attachmentRepo.ValidateWidgetAttachments(ctx, attachmentIDs, workspaceID, sessionID, conversationID)
}

// LinkWidgetAttachments atomically claims staged widget uploads for the
// successful message and its newly-created (or existing) conversation.
func (s *SupportAttachmentService) LinkWidgetAttachments(
	ctx context.Context,
	attachmentIDs []string,
	workspaceID, sessionID, conversationID, messageID string,
	expectedConversationID *string,
) error {
	if len(attachmentIDs) == 0 {
		return nil
	}
	return s.attachmentRepo.LinkWidgetAttachments(
		ctx, attachmentIDs, workspaceID, sessionID, conversationID, messageID, expectedConversationID,
	)
}

func (s *SupportAttachmentService) ValidatePortalAttachments(ctx context.Context, ids []string, workspaceID, sessionID, conversationID string) error {
	return s.attachmentRepo.ValidatePortalAttachments(ctx, ids, workspaceID, sessionID, conversationID)
}

func (s *SupportAttachmentService) PortalAttachmentOwned(ctx context.Context, id, workspaceID, sessionID, conversationID string) bool {
	return s.attachmentRepo.PortalAttachmentOwned(ctx, id, workspaceID, sessionID, conversationID)
}

func (s *SupportAttachmentService) LinkPortalAttachments(ctx context.Context, ids []string, workspaceID, sessionID, conversationID, messageID string) error {
	return s.attachmentRepo.LinkPortalAttachments(ctx, ids, workspaceID, sessionID, conversationID, conversationID, messageID)
}

// LinkToMessage associates uploaded attachments with a message.
func (s *SupportAttachmentService) LinkToMessage(ctx context.Context, attachmentIDs []string, conversationID, messageID string) error {
	if len(attachmentIDs) == 0 {
		return nil
	}
	return s.attachmentRepo.LinkToMessage(ctx, attachmentIDs, conversationID, messageID)
}

// StoreInboundEmailAttachment decodes a Postmark inbound attachment, uploads it,
// and creates a message-linked support attachment record.
func (s *SupportAttachmentService) StoreInboundEmailAttachment(ctx context.Context, req supportInboundEmailAttachmentRequest) (*model.SupportAttachmentPayload, error) {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.Base64Content))
	if err != nil {
		return nil, fmt.Errorf("decode inbound attachment: %w", err)
	}
	return s.StoreInboundAttachmentBytes(ctx, req, data)
}

// StoreInboundAttachmentBytes stores a customer file that was received from a
// provider (an email attachment, a Telegram download) with the same type,
// size and content checks.
func (s *SupportAttachmentService) StoreInboundAttachmentBytes(ctx context.Context, req supportInboundEmailAttachmentRequest, data []byte) (*model.SupportAttachmentPayload, error) {
	if s == nil || s.s3Client == nil {
		return nil, fmt.Errorf("file storage is not configured")
	}
	fileName := strings.TrimSpace(req.FileName)
	if fileName == "" {
		fileName = "attachment"
	}
	contentType := strings.TrimSpace(req.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if !supportAttachmentTypeAllowed(contentType, supportUploaderCustomer) {
		if contentType == "image/svg+xml" {
			return nil, rejectSupportAttachment("%s was not saved because SVG files from customers aren't accepted", fileName)
		}
		return nil, rejectSupportAttachment("%s was not saved because this file type isn't accepted", fileName)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("attachment content is empty")
	}
	fileSize := int64(len(data))
	if fileSize > maxSupportFileSize {
		return nil, fmt.Errorf("file exceeds maximum size of %s", formatByteLimit(maxSupportFileSize))
	}
	if !supportAttachmentContentMatches(contentType, data[:min(len(data), supportAttachmentSniffBytes)]) {
		slog.WarnContext(ctx, "inbound support attachment refused: content does not match its type",
			"workspace_id", req.WorkspaceID, "attachment_id", req.AttachmentID, "content_type", contentType)
		return nil, rejectSupportAttachment("%s was not saved because its contents don't match its file type", fileName)
	}

	messageID := strings.TrimSpace(req.MessageID)
	attachmentID := strings.TrimSpace(req.AttachmentID)
	if attachmentID == "" {
		attachmentID = uuid.NewString()
	}
	storageKey := fmt.Sprintf("workspaces/%s/support/%s/%s-%s",
		strings.TrimSpace(req.WorkspaceID), strings.TrimSpace(req.ConversationID), attachmentID, fileName)
	publicURL := ""
	if err := s.s3Client.PutObject(ctx, storageKey, contentType, fileSize, bytes.NewReader(data), false); err != nil {
		return nil, err
	}

	attachment := &model.SupportAttachment{
		ID:             attachmentID,
		WorkspaceID:    strings.TrimSpace(req.WorkspaceID),
		ConversationID: supportAttachmentStringPtr(strings.TrimSpace(req.ConversationID)),
		MessageID:      &messageID,
		FileName:       fileName,
		FileSize:       fileSize,
		ContentType:    contentType,
		StorageKey:     storageKey,
		PublicURL:      publicURL,
		UploadedByType: "customer",
		IsUploaded:     true,
	}

	// Queued inbound files already have a placeholder. Its worker commits the
	// uploaded metadata after storage succeeds; legacy callers create a row here.
	if req.AttachmentID == "" {
		if err := s.attachmentRepo.Create(ctx, attachment); err != nil {
			return nil, err
		}
	}

	return &model.SupportAttachmentPayload{
		ID:       attachment.ID,
		FileKey:  storageKey,
		FileName: attachment.FileName,
		FileType: attachment.ContentType,
		FileSize: attachment.FileSize,
		URL:      publicURL,
	}, nil
}

// DownloadContent returns the stored bytes for a support attachment payload.
func (s *SupportAttachmentService) DownloadContent(ctx context.Context, attachment model.SupportAttachmentPayload) ([]byte, error) {
	if s == nil || s.s3Client == nil {
		return nil, fmt.Errorf("file storage is not configured")
	}
	key := strings.TrimSpace(attachment.FileKey)
	if key == "" {
		return nil, fmt.Errorf("attachment storage key is required")
	}
	return s.s3Client.GetObject(ctx, key)
}

// HydrateMessages populates the Attachments field on each message.
func (s *SupportAttachmentService) HydrateMessages(ctx context.Context, messages []model.SupportMessage) error {
	if middleware.IsImpersonating(ctx) {
		for i := range messages {
			messages[i].Attachments = nil
		}
	}
	if len(messages) == 0 {
		return nil
	}

	messageIDs := make([]string, len(messages))
	for i, m := range messages {
		messageIDs[i] = m.ID
	}

	byMsg, err := s.PayloadsByMessage(ctx, messageIDs)
	if err != nil {
		return err
	}

	for i := range messages {
		if payloads, ok := byMsg[messages[i].ID]; ok {
			messages[i].Attachments = payloads
		}
	}
	return nil
}

// PayloadsByMessage returns signed attachment payloads grouped by message ID.
func (s *SupportAttachmentService) PayloadsByMessage(ctx context.Context, messageIDs []string) (map[string][]model.SupportAttachmentPayload, error) {
	if len(messageIDs) == 0 {
		return nil, nil
	}
	attachments, err := s.attachmentRepo.ListByMessageIDs(ctx, messageIDs)
	if err != nil {
		return nil, err
	}

	byMsg := make(map[string][]model.SupportAttachmentPayload, len(attachments))
	for _, a := range attachments {
		if a.MessageID == nil {
			continue
		}
		attachmentURL := a.PublicURL
		key := a.StorageKey
		if middleware.IsImpersonating(ctx) {
			attachmentURL = ""
			key = ""
		} else if s.s3Client != nil && a.IsUploaded && a.StorageKey != "" {
			attachmentURL, err = s.s3Client.GeneratePresignedInlineGetURL(a.StorageKey)
			if err != nil {
				return nil, fmt.Errorf("sign support attachment: %w", err)
			}
		}
		byMsg[*a.MessageID] = append(byMsg[*a.MessageID], model.SupportAttachmentPayload{
			ID:               a.ID,
			ProcessingStatus: a.ProcessingStatus, ProcessingError: a.ProcessingError, ContentID: a.ContentID,
			FileKey:  key,
			FileName: a.FileName,
			FileType: a.ContentType,
			FileSize: a.FileSize,
			URL:      attachmentURL,
		})
	}
	return byMsg, nil
}

// DiscardDraft deletes storage only when the upload was still unclaimed.
func (s *SupportAttachmentService) DiscardDraft(ctx context.Context, workspaceID, userID, id string) error {
	key, err := s.attachmentRepo.DiscardDraft(ctx, workspaceID, userID, id)
	if err != nil || key == "" || s.s3Client == nil {
		return err
	}
	return s.s3Client.DeleteObject(ctx, key)
}

// Delete deletes a support attachment (S3 object + DB record).
func (s *SupportAttachmentService) Delete(ctx context.Context, id, uploaderType string, uploaderUserID, sessionID *string) error {
	attachment, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if attachment == nil {
		return fmt.Errorf("attachment not found")
	}

	if err := authorizeSupportAttachment(attachment, uploaderType, uploaderUserID, sessionID); err != nil {
		return err
	}

	// A PUT can reach storage even when the confirmation fails.
	if s.s3Client != nil && attachment.StorageKey != "" {
		if err := s.s3Client.DeleteObject(ctx, attachment.StorageKey); err != nil {
			slog.ErrorContext(ctx, "delete support attachment from S3", "error", err, "storage_key", attachment.StorageKey)
		}
	}

	return s.attachmentRepo.Delete(ctx, id)
}

func authorizeSupportAttachment(attachment *model.SupportAttachment, uploaderType string, uploaderUserID, sessionID *string) error {
	switch uploaderType {
	case "user":
		if uploaderUserID == nil || attachment.UploadedByID == nil || *attachment.UploadedByID != *uploaderUserID {
			return fmt.Errorf("only the uploader can modify this attachment")
		}
	case "customer":
		if sessionID == nil || attachment.SessionID == nil || *attachment.SessionID != *sessionID {
			return fmt.Errorf("only the uploader can modify this attachment")
		}
	default:
		return fmt.Errorf("invalid uploader type")
	}
	return nil
}

func supportAttachmentStringPtr(value string) *string {
	return &value
}

// DeleteUnsentWidget removes only an attachment owned by this session that has
// never been sent. Storage cleanup is required even if confirmation failed.
func (s *SupportAttachmentService) DeleteUnsentWidget(ctx context.Context, id, sessionID string) error {
	attachment, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if attachment == nil {
		return nil
	}
	if err := authorizeSupportAttachment(attachment, "customer", nil, &sessionID); err != nil {
		return err
	}
	if attachment.MessageID != nil {
		return fmt.Errorf("sent attachments cannot be removed")
	}
	if s.s3Client != nil && attachment.StorageKey != "" {
		if err := s.s3Client.DeleteObject(ctx, attachment.StorageKey); err != nil {
			return fmt.Errorf("delete attachment storage: %w", err)
		}
	}
	return s.attachmentRepo.Delete(ctx, id)
}

// PendingReplyAttachments validates ownership before a private queued reply can
// retain or display uploaded files. It does not attach them to a public message.
func (s *SupportAttachmentService) PendingReplyAttachments(ctx context.Context, workspaceID, conversationID, userID string, ids []string) ([]model.SupportAttachmentPayload, error) {
	result := make([]model.SupportAttachmentPayload, 0, len(ids))
	for _, id := range ids {
		a, err := s.attachmentRepo.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if a == nil || a.WorkspaceID != workspaceID || (a.ConversationID != nil && *a.ConversationID != conversationID) || a.UploadedByID == nil || *a.UploadedByID != userID || !a.IsUploaded {
			return nil, fmt.Errorf("attachment unavailable")
		}
		url := a.PublicURL
		if s.s3Client != nil && a.StorageKey != "" {
			url, err = s.s3Client.GeneratePresignedInlineGetURL(a.StorageKey)
			if err != nil {
				return nil, err
			}
		}
		result = append(result, model.SupportAttachmentPayload{ID: a.ID, FileKey: a.StorageKey, FileName: a.FileName, FileType: a.ContentType, FileSize: a.FileSize, URL: url})
	}
	return result, nil
}
