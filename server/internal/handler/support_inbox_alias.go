package handler

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
	"gorm.io/gorm"
)

// ListInboxAliases reads all configured inbox aliases.
func (h *SupportInboxHandler) ListInboxAliases(w http.ResponseWriter, r *http.Request) {
	aliases, err := h.supportService.ListInboxAliases(r.Context(), getWorkspaceID(r))
	if err != nil {
		writeError(w, 500, "Could not load inbox aliases")
		return
	}
	writeJSON(w, 200, aliases)
}

// SaveInboxAlias registers or edits an alias under a workspace inbox.
func (h *SupportInboxHandler) SaveInboxAlias(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "aliasId")
	if id != "" {
		if _, err := uuid.Parse(id); err != nil {
			writeError(w, 400, "Invalid alias")
			return
		}
	}
	var req model.InboxAliasRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, "Invalid inbox alias")
		return
	}
	if req.MailboxID != nil {
		if _, err := uuid.Parse(*req.MailboxID); err != nil {
			writeError(w, 400, "Invalid inbox")
			return
		}
	}
	alias, err := h.supportService.SaveInboxAlias(r.Context(), getWorkspaceID(r), id, req)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, 404, "Inbox alias not found")
		return
	}
	if errors.Is(err, service.ErrInboxAliasExists) {
		writeError(w, 409, err.Error())
		return
	}
	if errors.Is(err, service.ErrInboxAliasInvalid) || errors.Is(err, service.ErrInboxAliasMailbox) {
		writeError(w, 400, err.Error())
		return
	}
	if err != nil {
		writeError(w, 500, "Could not save this inbox alias")
		return
	}
	status := http.StatusCreated
	if id != "" {
		status = http.StatusOK
	}
	writeJSON(w, status, alias)
}

// DeleteInboxAlias removes a single address from the workspace alias list.
func (h *SupportInboxHandler) DeleteInboxAlias(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "aliasId")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, 400, "Invalid alias")
		return
	}
	if err := h.supportService.DeleteInboxAlias(r.Context(), getWorkspaceID(r), id); err != nil {
		writeError(w, 500, "Could not remove inbox alias")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
