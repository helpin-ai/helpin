package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

const maxFileSize = 50 * 1024 * 1024 // 50 MB

var allowedMIMETypes = map[string]bool{
	// Images
	"image/jpeg": true, "image/png": true, "image/gif": true,
	"image/webp": true, "image/svg+xml": true,
	// Video
	"video/mp4": true, "video/quicktime": true, "video/webm": true,
	"video/mpeg": true, "video/x-msvideo": true, "video/x-matroska": true,
	// Documents
	"application/pdf":    true,
	"application/msword": true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": true,
	// Spreadsheets
	"application/vnd.ms-excel": true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": true,
	// Text
	"text/plain": true, "text/csv": true, "text/markdown": true,
	"application/json": true,
	// Archives
	"application/zip": true, "application/gzip": true,
	"application/x-tar": true,
}

// entityTypeEditorUpload marks an attachment created by an inline rich-text editor upload
// rather than attached to a specific entity by one person.
const entityTypeEditorUpload = "editor_upload"

var allowedEntityTypes = map[string]bool{
	"task": true, "task_template": true, "epic": true, "objective": true, "sprint": true, "comment": true, entityTypeEditorUpload: true,
}

// PMAttachmentService contains attachment business logic.
type PMAttachmentService struct {
	attachmentRepo *repository.PMAttachmentRepository
	s3Client       pmAttachmentObjectStore
	wsPublisher    *websocket.Publisher
}

type pmAttachmentObjectStore interface {
	HasPublicURL() bool
	PublicURL(key string) string
	GeneratePresignedPutURL(key, contentType string, size int64, publicRead bool) (string, error)
	PutObject(ctx context.Context, key, contentType string, size int64, body io.Reader, publicRead bool) error
	GeneratePresignedGetURL(key, filename string) (string, error)
	GeneratePresignedInlineGetURL(key string) (string, error)
	GetObject(ctx context.Context, key string) ([]byte, error)
	DeleteObject(ctx context.Context, key string) error
}

// NewPMAttachmentService creates a new PMAttachmentService.
func NewPMAttachmentService(attachmentRepo *repository.PMAttachmentRepository, s3Client pmAttachmentObjectStore, wsPublisher *websocket.Publisher) *PMAttachmentService {
	return &PMAttachmentService{
		attachmentRepo: attachmentRepo,
		s3Client:       s3Client,
		wsPublisher:    wsPublisher,
	}
}

// Create validates file metadata, creates a DB record, and returns a presigned PUT URL.
func (s *PMAttachmentService) Create(ctx context.Context, req model.CreateAttachmentRequest, workspaceID, userID string) (*model.AttachmentResponse, error) {
	attachment, err := s.prepareAttachment(ctx, req, workspaceID, userID)
	if err != nil {
		return nil, err
	}

	publicRead := s.s3Client.HasPublicURL() && !req.Private
	uploadURL, err := s.s3Client.GeneratePresignedPutURL(attachment.StorageKey, attachment.ContentType, attachment.FileSize, publicRead)
	if err != nil {
		return nil, fmt.Errorf("generate upload URL: %w", err)
	}

	resp := &model.AttachmentResponse{
		Attachment: *attachment,
		URL:        uploadURL,
	}
	if publicRead {
		resp.PublicURL = s.s3Client.PublicURL(attachment.StorageKey)
	}
	return resp, nil
}

// SupportsPublicURL reports whether imported attachments can be rewritten to stable public URLs.
func (s *PMAttachmentService) SupportsPublicURL() bool {
	return s.s3Client != nil && s.s3Client.HasPublicURL()
}

// CreateImported uploads a file directly from the server and marks it as uploaded.
func (s *PMAttachmentService) CreateImported(ctx context.Context, req model.CreateAttachmentRequest, workspaceID, userID string, body io.Reader) (*model.AttachmentResponse, error) {
	attachment, err := s.prepareAttachment(ctx, req, workspaceID, userID)
	if err != nil {
		return nil, err
	}

	if err := s.s3Client.PutObject(ctx, attachment.StorageKey, attachment.ContentType, attachment.FileSize, body, s.s3Client.HasPublicURL()); err != nil {
		_ = s.attachmentRepo.Delete(ctx, attachment.ID)
		return nil, fmt.Errorf("upload attachment: %w", err)
	}
	if err := s.attachmentRepo.ConfirmUpload(ctx, attachment.ID); err != nil {
		_ = s.s3Client.DeleteObject(ctx, attachment.StorageKey)
		_ = s.attachmentRepo.Delete(ctx, attachment.ID)
		return nil, err
	}
	attachment.IsUploaded = true

	resp := &model.AttachmentResponse{Attachment: *attachment}
	if s.s3Client.HasPublicURL() {
		resp.PublicURL = s.s3Client.PublicURL(attachment.StorageKey)
	} else {
		downloadURL, err := s.s3Client.GeneratePresignedGetURL(attachment.StorageKey, attachment.FileName)
		if err == nil {
			resp.URL = downloadURL
		}
	}
	if s.wsPublisher != nil {
		s.wsPublisher.Publish(websocket.Event{Action: "created", Entity: "attachment", EntityID: attachment.ID, WorkspaceID: attachment.WorkspaceID, ParentType: attachment.EntityType, ParentID: attachment.EntityID})
	}
	return resp, nil
}

// AgentAttachmentUpload is a server-side upload of a file delivered by an agent.
type AgentAttachmentUpload struct {
	// Stable for retried imports from the same authorized source.
	attachmentID string
	WorkspaceID  string
	TaskID       string
	FileName     string
	ContentType  string
	Size         int64
	// MaxSize replaces the interactive upload limit for agent deliverables.
	MaxSize int64
	// UserID is the member accountable for the file (uploaded_by_id).
	UserID  string
	AgentID string
	Body    io.Reader
}

// CreateAgentTaskAttachment stores an agent-delivered file on a task and
// attributes it to the agent.
func (s *PMAttachmentService) CreateAgentTaskAttachment(ctx context.Context, upload AgentAttachmentUpload) (*model.PMAttachment, error) {
	if upload.MaxSize > 0 && upload.Size > upload.MaxSize {
		return nil, fmt.Errorf("file exceeds maximum size of %s", formatByteLimit(upload.MaxSize))
	}
	agentID := strings.TrimSpace(upload.AgentID)
	var agentIDPtr *string
	if agentID != "" {
		agentIDPtr = &agentID
	}
	attachment, err := s.prepareAttachmentWithLimit(ctx, model.CreateAttachmentRequest{
		EntityType: "task", EntityID: upload.TaskID, FileName: upload.FileName,
		FileSize: upload.Size, ContentType: upload.ContentType, Private: true,
	}, upload.WorkspaceID, upload.UserID, agentIDPtr, max(upload.MaxSize, maxFileSize), upload.attachmentID)
	if err != nil {
		return nil, err
	}
	if err := s.s3Client.PutObject(ctx, attachment.StorageKey, attachment.ContentType, attachment.FileSize, upload.Body, false); err != nil {
		_ = s.attachmentRepo.Delete(ctx, attachment.ID)
		return nil, fmt.Errorf("upload attachment: %w", err)
	}
	if err := s.attachmentRepo.ConfirmUpload(ctx, attachment.ID); err != nil {
		_ = s.s3Client.DeleteObject(ctx, attachment.StorageKey)
		_ = s.attachmentRepo.Delete(ctx, attachment.ID)
		return nil, err
	}
	attachment.IsUploaded = true
	if s.wsPublisher != nil {
		s.wsPublisher.Publish(websocket.Event{Action: "created", Entity: "attachment", EntityID: attachment.ID, WorkspaceID: attachment.WorkspaceID, ParentType: attachment.EntityType, ParentID: attachment.EntityID})
	}
	return attachment, nil
}

func (s *PMAttachmentService) prepareAttachment(ctx context.Context, req model.CreateAttachmentRequest, workspaceID, userID string) (*model.PMAttachment, error) {
	return s.prepareAttachmentWithLimit(ctx, req, workspaceID, userID, nil, maxFileSize, "")
}

func (s *PMAttachmentService) prepareAttachmentWithLimit(ctx context.Context, req model.CreateAttachmentRequest, workspaceID, userID string, agentID *string, sizeLimit int64, attachmentID string) (*model.PMAttachment, error) {
	if s.s3Client == nil {
		return nil, fmt.Errorf("file storage is not configured")
	}
	if req.EntityType == "" || req.EntityID == "" {
		return nil, fmt.Errorf("entity_type and entity_id are required")
	}
	if !allowedEntityTypes[req.EntityType] {
		return nil, fmt.Errorf("invalid entity_type: must be task, task, task_template, epic, objective, sprint, comment, or editor_upload")
	}
	if strings.TrimSpace(req.FileName) == "" {
		return nil, fmt.Errorf("file_name is required")
	}
	if req.FileSize <= 0 {
		return nil, fmt.Errorf("file_size must be positive")
	}
	if req.FileSize > sizeLimit {
		return nil, fmt.Errorf("file exceeds maximum size of %s", formatByteLimit(sizeLimit))
	}
	if req.ContentType == "" {
		return nil, fmt.Errorf("content_type is required")
	}
	if !allowedMIMETypes[req.ContentType] {
		return nil, fmt.Errorf("file type %s is not allowed", req.ContentType)
	}

	attachment := &model.PMAttachment{
		ID:                attachmentID,
		WorkspaceID:       workspaceID,
		EntityType:        req.EntityType,
		EntityID:          req.EntityID,
		FileName:          strings.TrimSpace(req.FileName),
		FileSize:          req.FileSize,
		ContentType:       req.ContentType,
		UploadedByID:      userID,
		UploadedByAgentID: agentID,
	}

	if err := s.attachmentRepo.Create(ctx, attachment); err != nil {
		return nil, err
	}

	// Build storage key: {workspace_id}/{attachment_id}-{filename}
	attachment.StorageKey = fmt.Sprintf("%s/%s-%s", workspaceID, attachment.ID, attachment.FileName)
	if err := s.attachmentRepo.UpdateStorageKey(ctx, attachment.ID, attachment.StorageKey); err != nil {
		return nil, err
	}
	return attachment, nil
}

func formatByteLimit(bytes int64) string {
	if bytes > 0 && bytes%(1024*1024) == 0 {
		return fmt.Sprintf("%dMB", bytes/(1024*1024))
	}
	return fmt.Sprintf("%d bytes", bytes)
}

var (
	// ErrAttachmentUploadMissing indicates that no object exists for a pending upload.
	ErrAttachmentUploadMissing = errors.New("attachment upload was not found in storage")
	// ErrAttachmentUploadSizeMismatch indicates that the stored object differs from the declared size.
	ErrAttachmentUploadSizeMismatch = errors.New("attachment upload size does not match the declared size")
)

type pmAttachmentObjectHeader interface {
	HeadObject(ctx context.Context, key string) (int64, error)
}

// Get returns one attachment record, or nil when it does not exist.
func (s *PMAttachmentService) Get(ctx context.Context, id string) (*model.PMAttachment, error) {
	return s.attachmentRepo.GetByID(ctx, id)
}

// VerifyAndConfirmUpload confirms a client-side upload only after storage
// reports an object of the declared size, when the store can report it.
func (s *PMAttachmentService) VerifyAndConfirmUpload(ctx context.Context, id string) error {
	attachment, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if attachment == nil {
		return fmt.Errorf("attachment not found")
	}
	if attachment.IsUploaded {
		return nil
	}
	if header, ok := s.s3Client.(pmAttachmentObjectHeader); ok {
		size, err := header.HeadObject(ctx, attachment.StorageKey)
		if err != nil {
			return ErrAttachmentUploadMissing
		}
		if size != attachment.FileSize {
			return ErrAttachmentUploadSizeMismatch
		}
	}
	return s.ConfirmUpload(ctx, id)
}

// ConfirmUpload marks an attachment as successfully uploaded.
func (s *PMAttachmentService) ConfirmUpload(ctx context.Context, id string) error {
	attachment, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if attachment == nil {
		return fmt.Errorf("attachment not found")
	}
	if attachment.IsUploaded {
		return nil // Already confirmed, idempotent
	}
	if err := s.attachmentRepo.ConfirmUpload(ctx, id); err != nil {
		return err
	}
	if s.wsPublisher != nil {
		s.wsPublisher.Publish(websocket.Event{Action: "created", Entity: "attachment", EntityID: id, WorkspaceID: attachment.WorkspaceID, ParentType: attachment.EntityType, ParentID: attachment.EntityID})
	}
	return nil
}

func (s *PMAttachmentService) UploadedAttachment(ctx context.Context, id string) (*model.PMAttachment, error) {
	a, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil || a == nil || !a.IsUploaded || a.StorageKey == "" {
		return nil, err
	}
	return a, nil
}

// ReadableParent applies the parent resource's visibility rules before issuing a private file URL.
func (s *PMAttachmentService) ReadableParent(ctx context.Context, kind, id string, spaces *DocsSpaceService) (authorization.Permission, bool, error) {
	actor := authorization.GetActor(ctx)
	ws := middleware.GetWorkspaceID(ctx)
	if actor == nil || ws == "" || ws != actor.WorkspaceID {
		return "", false, nil
	}
	db := s.attachmentRepo.DB().WithContext(ctx)
	if kind == "comment" {
		comment, err := repository.NewPMCommentRepository(db).GetByID(ctx, id)
		if err != nil || comment == nil {
			return "", false, err
		}
		kind, id = comment.EntityType, comment.EntityID
	}
	if kind == "editor_upload" && id == ws {
		return authorization.PermPMRead, true, nil
	}
	if kind == "doc" || kind == "editor_upload" {
		doc, err := repository.NewDocsDocumentRepository(db).GetByID(ctx, id)
		if err != nil || doc == nil || doc.WorkspaceID != ws || spaces == nil {
			return "", false, err
		}
		visible, err := spaces.CanAccess(ctx, ws, doc.SpaceID, actor)
		return authorization.PermDocsRead, visible, err
	}
	var parent any
	switch kind {
	case "task":
		parent = &model.PMTask{}
	case "task_template":
		parent = &model.PMTaskTemplate{}
	case "sprint":
		parent = &model.PMSprint{}
	case "epic":
		parent = &model.PMEpic{}
	case "objective":
		parent = &model.PMObjective{}
	default:
		return "", false, nil
	}
	var row struct{ TeamID *string }
	column := "team_id"
	if kind == "objective" {
		column = "id"
	}
	result := db.Model(parent).Select(column).Where("workspace_id = ? AND id = ?", ws, id).Limit(1).Find(&row)
	if result.Error != nil || result.RowsAffected == 0 {
		return "", false, result.Error
	}
	if kind == "task_template" {
		return authorization.PermPMRead, canViewTaskTemplate(ctx, row.TeamID), nil
	}
	return authorization.PermPMRead, kind == "objective" || canAccessTeam(ctx, row.TeamID), nil
}

// List returns uploaded attachments for an entity with presigned GET URLs.
func (s *PMAttachmentService) List(ctx context.Context, workspaceID, entityType, entityID string) ([]model.AttachmentResponse, error) {
	if entityType == "" || entityID == "" {
		return nil, fmt.Errorf("entity_type and entity_id are required")
	}
	attachments, err := s.attachmentRepo.List(ctx, workspaceID, entityType, entityID)
	if err != nil {
		return nil, err
	}

	result := make([]model.AttachmentResponse, 0, len(attachments))
	for _, a := range attachments {
		if entityType == "editor_upload" && entityID == workspaceID && a.UploadedByID != middleware.GetUserID(ctx) {
			continue
		}
		resp := model.AttachmentResponse{Attachment: a}
		if middleware.IsImpersonating(ctx) {
			resp.Attachment.StorageKey = ""
		} else if s.s3Client != nil && a.StorageKey != "" {
			downloadURL, err := s.s3Client.GeneratePresignedGetURL(a.StorageKey, a.FileName)
			if err == nil {
				resp.URL = downloadURL
			}
			if s.s3Client.HasPublicURL() {
				resp.PublicURL = s.s3Client.PublicURL(a.StorageKey)
			}
		}
		result = append(result, resp)
	}
	return result, nil
}

// Delete deletes an attachment (S3 object + DB record).
func (s *PMAttachmentService) Delete(ctx context.Context, id, userID string, pendingOnly ...bool) error {
	attachment, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if attachment == nil {
		return fmt.Errorf("attachment not found")
	}
	// Inline editor uploads are document content rather than personal files. The route already
	// requires workspace pm.edit, and anyone holding it can remove the image from the document
	// anyway. Restricting object deletion to the original uploader would leave the stored file
	// behind — which breaks redaction, where the un-redacted original must not survive.
	if attachment.UploadedByID != userID && attachment.EntityType != entityTypeEditorUpload {
		return fmt.Errorf("only the uploader can delete this attachment")
	}

	onlyPending := len(pendingOnly) > 0 && pendingOnly[0]
	if onlyPending {
		deleted, err := s.attachmentRepo.DeleteEditorUpload(ctx, id)
		if err != nil {
			return err
		}
		if !deleted {
			return nil
		}
		if s.shouldDeleteStorageObject(ctx, attachment) {
			_ = s.s3Client.DeleteObject(ctx, attachment.StorageKey)
		}
		if s.wsPublisher != nil {
			s.wsPublisher.Publish(websocket.Event{Action: "deleted", Entity: "attachment", EntityID: id, WorkspaceID: attachment.WorkspaceID, ActorID: userID, ParentType: attachment.EntityType, ParentID: attachment.EntityID})
		}
		return nil
	}

	// Delete from S3 if uploaded
	if s.shouldDeleteStorageObject(ctx, attachment) {
		_ = s.s3Client.DeleteObject(ctx, attachment.StorageKey)
	}

	if err := s.attachmentRepo.Delete(ctx, id); err != nil {
		return err
	}
	if s.wsPublisher != nil {
		s.wsPublisher.Publish(websocket.Event{Action: "deleted", Entity: "attachment", EntityID: id, WorkspaceID: attachment.WorkspaceID, ActorID: userID, ParentType: attachment.EntityType, ParentID: attachment.EntityID})
	}
	return nil
}

// ContentURL returns a fresh inline content URL for an uploaded attachment.
func (s *PMAttachmentService) ContentURL(ctx context.Context, attachment *model.PMAttachment) (string, error) {
	if s.s3Client == nil {
		return "", fmt.Errorf("file storage is not configured")
	}
	if attachment == nil || !attachment.IsUploaded || attachment.StorageKey == "" {
		return "", fmt.Errorf("attachment not found")
	}
	downloadURL, err := s.s3Client.GeneratePresignedInlineGetURL(attachment.StorageKey)
	if err != nil {
		return "", fmt.Errorf("generate content URL: %w", err)
	}
	return downloadURL, nil
}

// ReadForAskAttachment returns an explicitly attached Ask file only after
// verifying workspace ownership and its temporary editor-upload origin.
func (s *PMAttachmentService) ReadForAskAttachment(ctx context.Context, workspaceID, userID, id string) (*model.PMAttachment, []byte, error) {
	if s == nil || s.attachmentRepo == nil || s.s3Client == nil {
		return nil, nil, fmt.Errorf("file storage is not configured")
	}
	attachment, err := s.attachmentRepo.GetByID(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, nil, err
	}
	if attachment == nil || attachment.WorkspaceID != workspaceID || attachment.UploadedByID != userID || attachment.EntityType != entityTypeEditorUpload || !attachment.IsUploaded {
		return nil, nil, fmt.Errorf("Ask attachment is unavailable")
	}
	body, err := s.s3Client.GetObject(ctx, attachment.StorageKey)
	if err != nil {
		return nil, nil, fmt.Errorf("read Ask attachment: %w", err)
	}
	return attachment, body, nil
}

// ContentBytes streams an attachment's bytes through the API instead of redirecting to the
// object store.
//
// Canvas features (image annotation) need a same-origin, CORS-clean image: a redirect to a
// presigned object-store URL makes the bucket's CORS policy govern the load, and a bucket
// without one either blocks the request or taints the canvas so the export fails.
func (s *PMAttachmentService) ContentBytes(ctx context.Context, attachment *model.PMAttachment) ([]byte, string, error) {
	if s.s3Client == nil {
		return nil, "", fmt.Errorf("file storage is not configured")
	}
	if attachment == nil || !attachment.IsUploaded || attachment.StorageKey == "" {
		return nil, "", fmt.Errorf("attachment not found")
	}
	data, err := s.s3Client.GetObject(ctx, attachment.StorageKey)
	if err != nil {
		return nil, "", fmt.Errorf("read attachment object: %w", err)
	}
	contentType := attachment.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return data, contentType, nil
}

// SourceURL returns a provider-readable URL for a document editor image.
func (s *PMAttachmentService) SourceURL(ctx context.Context, id, workspaceID, entityID string) (string, error) {
	if s.s3Client == nil {
		return "", fmt.Errorf("file storage is not configured")
	}
	attachment, err := s.attachmentRepo.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	if attachment == nil || !attachment.IsUploaded || attachment.WorkspaceID != workspaceID || attachment.EntityType != entityTypeEditorUpload || attachment.EntityID != entityID || !strings.HasPrefix(attachment.ContentType, "image/") {
		return "", fmt.Errorf("image attachment not found")
	}
	if s.s3Client.HasPublicURL() {
		return s.s3Client.PublicURL(attachment.StorageKey), nil
	}
	url, err := s.s3Client.GeneratePresignedGetURL(attachment.StorageKey, attachment.FileName)
	if err != nil {
		return "", fmt.Errorf("generate source image URL: %w", err)
	}
	return url, nil
}

func (s *PMAttachmentService) shouldDeleteStorageObject(ctx context.Context, attachment *model.PMAttachment) bool {
	if s.s3Client == nil || attachment == nil || attachment.StorageKey == "" || !attachment.IsUploaded {
		return false
	}
	if s.attachmentRepo == nil {
		return true
	}
	count, err := s.attachmentRepo.CountByStorageKey(ctx, attachment.StorageKey)
	if err != nil {
		return false
	}
	return count <= 1
}
