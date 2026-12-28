package handler

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// MarkSessionSeen acknowledges the exact result shown to the authenticated viewer.
func (h *DockChatHandler) MarkSessionSeen(w http.ResponseWriter, r *http.Request) {
	kind, id := chi.URLParam(r, "kind"), chi.URLParam(r, "resourceID")
	var req struct {
		ResultID string `json:"result_id"`
	}
	if _, err := uuid.Parse(id); err != nil || (kind != "chat" && kind != "run") || decodeJSON(r, &req) != nil || req.ResultID == "" || len(req.ResultID) > 64 {
		writeError(w, http.StatusBadRequest, "Invalid session result")
		return
	}
	err := h.dockChatService.MarkSessionSeen(r.Context(), getWorkspaceID(r), middleware.GetUserID(r.Context()), kind, id, req.ResultID)
	switch {
	case errors.Is(err, service.ErrDockChatNotFound), errors.Is(err, service.ErrDockRunNotFound):
		writeError(w, http.StatusNotFound, "Item unavailable")
	case errors.Is(err, service.ErrDockResultChanged):
		writeError(w, http.StatusConflict, "This result has changed")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "Unable to mark the result as seen")
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"seen": true})
	}
}
