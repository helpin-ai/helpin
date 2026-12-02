package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// PMAttachmentHandler handles PM attachment HTTP endpoints.
type PMAttachmentHandler struct {
	attachmentService *service.PMAttachmentService
	spaces            *service.DocsSpaceService
	authz             *authorization.AuthzService
}

// NewPMAttachmentHandler creates a new PMAttachmentHandler.
func NewPMAttachmentHandler(attachmentService *service.PMAttachmentService, spaces *service.DocsSpaceService, authz *authorization.AuthzService) *PMAttachmentHandler {
	return &PMAttachmentHandler{attachmentService: attachmentService, spaces: spaces, authz: authz}
}

// Create handles POST /api/pm/attachments — initiates an upload and returns a presigned URL.
func (h *PMAttachmentHandler) Create(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())

	var req model.CreateAttachmentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.attachmentService.Create(r.Context(), req, workspaceID, userID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

// ConfirmUpload handles PATCH /api/pm/attachments/{id}/confirm.
func (h *PMAttachmentHandler) ConfirmUpload(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	a, err := h.attachmentService.Get(r.Context(), id)
	if err != nil || a == nil || a.WorkspaceID != getWorkspaceID(r) || a.UploadedByID != middleware.GetUserID(r.Context()) {
		http.NotFound(w, r)
		return
	}
	if err := h.attachmentService.ConfirmUpload(r.Context(), id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "upload confirmed"})
}

// List handles GET /api/pm/attachments?entity_type=...&entity_id=...
func (h *PMAttachmentHandler) List(w http.ResponseWriter, r *http.Request) {
	entityType := r.URL.Query().Get("entity_type")
	entityID := r.URL.Query().Get("entity_id")
	if entityType == "" || entityID == "" {
		writeError(w, http.StatusBadRequest, "entity_type and entity_id are required")
		return
	}

	workspaceID := middleware.GetWorkspaceID(r.Context())
	if !h.canReadParent(w, r, entityType, entityID) {
		return
	}
	attachments, err := h.attachmentService.List(r.Context(), workspaceID, entityType, entityID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if attachments == nil {
		attachments = []model.AttachmentResponse{}
	}
	writeJSON(w, http.StatusOK, attachments)
}

type contentAttachmentKey struct{}

// ContentWorkspace keeps existing embedded URLs working with session cookies. The
// resolved workspace still goes through membership, MFA and active-workspace checks.
func (h *PMAttachmentHandler) ContentWorkspace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attachment, err := h.attachmentService.UploadedAttachment(r.Context(), chi.URLParam(r, "id"))
		selected := getWorkspaceID(r)
		if err != nil || attachment == nil || (selected != "" && selected != attachment.WorkspaceID) {
			http.NotFound(w, r)
			return
		}
		ctx := middleware.WithWorkspaceID(r.Context(), attachment.WorkspaceID)
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, contentAttachmentKey{}, attachment)))
	})
}

func (h *PMAttachmentHandler) canReadParent(w http.ResponseWriter, r *http.Request, kind, id string) bool {
	ctx := r.Context()
	actor := authorization.GetActor(ctx)
	perm, ok, err := h.attachmentService.ReadableParent(ctx, kind, id, h.spaces)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check attachment access")
		return false
	}
	if !ok || actor == nil || !h.authz.Can(actor, perm) {
		http.NotFound(w, r)
		return false
	}
	return true
}

// Content redirects to a fresh attachment download URL.
func (h *PMAttachmentHandler) Content(w http.ResponseWriter, r *http.Request) {
	attachment, _ := r.Context().Value(contentAttachmentKey{}).(*model.PMAttachment)
	if attachment == nil {
		http.NotFound(w, r)
		return
	}
	if !h.canReadParent(w, r, attachment.EntityType, attachment.EntityID) {
		return
	}
	if attachment.EntityType == "editor_upload" && attachment.EntityID == attachment.WorkspaceID && attachment.UploadedByID != middleware.GetUserID(r.Context()) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	// ?proxy=1 streams the bytes through the API. Canvas consumers (image annotation) need a
	// CORS-clean response, and the default redirect hands CORS control to the object store.
	if r.URL.Query().Get("proxy") == "1" {
		data, contentType, err := h.attachmentService.ContentBytes(r.Context(), attachment)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(data); err != nil {
			slog.ErrorContext(r.Context(), "write attachment content", "error", err, "attachment_id", attachment.ID)
		}
		return
	}

	downloadURL, err := h.attachmentService.ContentURL(r.Context(), attachment)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	http.Redirect(w, r, downloadURL, http.StatusFound)
}

// Delete handles DELETE /api/pm/attachments/{id}.
func (h *PMAttachmentHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	userID := middleware.GetUserID(r.Context())
	pendingOnly := r.URL.Query().Get("pending_only") == "true"

	a, err := h.attachmentService.Get(r.Context(), id)
	if err != nil || a == nil || a.WorkspaceID != getWorkspaceID(r) {
		http.NotFound(w, r)
		return
	}
	if a.UploadedByID != userID {
		if a.EntityType != "editor_upload" || a.EntityID == a.WorkspaceID {
			http.NotFound(w, r)
			return
		}
		if !h.canReadParent(w, r, a.EntityType, a.EntityID) {
			return
		}
	}
	if err := h.attachmentService.Delete(r.Context(), id, userID, pendingOnly); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "attachment deleted"})
}
