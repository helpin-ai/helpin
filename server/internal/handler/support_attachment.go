package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/requestmeta"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// SupportAttachmentHandler handles support attachment HTTP endpoints.
type SupportAttachmentHandler struct {
	attachmentService *service.SupportAttachmentService
	inboxService      *service.SupportInboxService
}

// Policy handles GET /api/support/inbox/attachments/policy: the size and
// type rules the composer applies before uploading.
func (h *SupportAttachmentHandler) Policy(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, service.CurrentSupportAttachmentPolicy())
}

// NewSupportAttachmentHandler creates a new SupportAttachmentHandler.
func NewSupportAttachmentHandler(
	attachmentService *service.SupportAttachmentService,
	inboxService *service.SupportInboxService,
) *SupportAttachmentHandler {
	return &SupportAttachmentHandler{
		attachmentService: attachmentService,
		inboxService:      inboxService,
	}
}

// EmailDownload serves a signed link from a support reply without a login.
func (h *SupportAttachmentHandler) EmailDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	target, err := h.attachmentService.ResolveEmailDownload(r.Context(), r.URL.Query().Get("token"))
	switch {
	case errors.Is(err, service.ErrSupportEmailLinkExpired):
		http.Error(w, "This attachment link has expired. Reply to the email to request a new link.", http.StatusGone)
	case errors.Is(err, service.ErrSupportAttachmentNotFound):
		http.Error(w, "This attachment is unavailable. Reply to the email for help.", http.StatusNotFound)
	case err != nil:
		slog.ErrorContext(r.Context(), "resolve support email attachment", "error", err)
		http.Error(w, "This attachment is temporarily unavailable. Please try again later.", http.StatusServiceUnavailable)
	default:
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusFound)
	}
}

// Create initiates a teammate attachment for an existing conversation or a new draft.
func (h *SupportAttachmentHandler) Create(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())
	convID := chi.URLParam(r, "convId")

	var req model.CreateSupportAttachmentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.attachmentService.Create(r.Context(), req, workspaceID, convID, "user", &userID, nil)
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, err.Error(), service.SupportAttachmentRejectionCode(err))
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

// ConfirmUpload handles PATCH /support/inbox/attachments/{attachmentId}/confirm (authenticated).
func (h *SupportAttachmentHandler) ConfirmUpload(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "attachmentId")
	userID := middleware.GetUserID(r.Context())
	if err := h.attachmentService.ConfirmUpload(r.Context(), id, "user", &userID, nil); err != nil {
		writeErrorCode(w, http.StatusBadRequest, err.Error(), service.SupportAttachmentRejectionCode(err))
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "upload confirmed"})
}

// DiscardDraft removes a staged upload abandoned by its author.
func (h *SupportAttachmentHandler) DiscardDraft(w http.ResponseWriter, r *http.Request) {
	if err := h.attachmentService.DiscardDraft(r.Context(), getWorkspaceID(r), middleware.GetUserID(r.Context()), chi.URLParam(r, "attachmentId")); err != nil {
		writeError(w, http.StatusInternalServerError, "unable to discard draft attachment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Delete handles DELETE /support/inbox/attachments/{attachmentId} (authenticated).
func (h *SupportAttachmentHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "attachmentId")
	userID := middleware.GetUserID(r.Context())
	if err := h.attachmentService.Delete(r.Context(), id, "user", &userID, nil); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "attachment deleted"})
}

// WidgetCreate handles POST /widget/support/attachments (session token auth).
func (h *SupportAttachmentHandler) WidgetCreate(w http.ResponseWriter, r *http.Request) {
	sessionToken := r.Header.Get("X-Session-Token")
	if sessionToken == "" {
		writeError(w, http.StatusUnauthorized, "session token required")
		return
	}

	ctx := r.Context()
	if clientIP, ok := requestmeta.ExtractClientIP(r); ok {
		ctx = requestmeta.WithClientIP(ctx, clientIP)
	}

	session, err := h.inboxService.GetWidgetSession(ctx, sessionToken)
	if err != nil || session == nil {
		writeError(w, http.StatusUnauthorized, "invalid session")
		return
	}

	var req model.CreateSupportAttachmentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	conversationID := ""
	if session.ConversationID != nil {
		conversationID = *session.ConversationID
	}
	resp, err := h.attachmentService.Create(ctx, req, session.WorkspaceID, conversationID, "customer", nil, &session.ID)
	if err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

// WidgetConfirmUpload handles PATCH /widget/support/attachments/{attachmentId}/confirm (session token auth).
func (h *SupportAttachmentHandler) WidgetConfirmUpload(w http.ResponseWriter, r *http.Request) {
	sessionToken := r.Header.Get("X-Session-Token")
	if sessionToken == "" {
		writeError(w, http.StatusUnauthorized, "session token required")
		return
	}

	ctx := r.Context()
	if clientIP, ok := requestmeta.ExtractClientIP(r); ok {
		ctx = requestmeta.WithClientIP(ctx, clientIP)
	}

	session, err := h.inboxService.GetWidgetSession(ctx, sessionToken)
	if err != nil || session == nil {
		writeError(w, http.StatusUnauthorized, "invalid session")
		return
	}
	id := chi.URLParam(r, "attachmentId")
	if err := h.attachmentService.ConfirmUpload(ctx, id, "customer", nil, &session.ID); err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "upload confirmed"})
}

// WidgetDelete removes an unsent attachment owned by the authenticated widget session.
func (h *SupportAttachmentHandler) WidgetDelete(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Session-Token")
	if token == "" {
		writeError(w, http.StatusUnauthorized, "session token required")
		return
	}
	ctx := r.Context()
	if ip, ok := requestmeta.ExtractClientIP(r); ok {
		ctx = requestmeta.WithClientIP(ctx, ip)
	}
	session, err := h.inboxService.GetWidgetSession(ctx, token)
	if err != nil || session == nil {
		writeError(w, http.StatusUnauthorized, "invalid session")
		return
	}
	if err := h.attachmentService.DeleteUnsentWidget(ctx, chi.URLParam(r, "attachmentId"), session.ID); err != nil {
		writeError(w, http.StatusBadRequest, "unable to remove attachment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
