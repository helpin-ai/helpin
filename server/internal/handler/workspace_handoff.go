package handler

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// ListDeactivatedMembers returns the workspace's historical display identities.
func (h *WorkspaceHandler) ListDeactivatedMembers(w http.ResponseWriter, r *http.Request) {
	members, err := h.workspaceService.ListDeactivatedMembers(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load deactivated members.")
		return
	}
	writeJSON(w, http.StatusOK, members)
}

// MemberTaskImpact previews how many open tasks a membership change affects.
func (h *WorkspaceHandler) MemberTaskImpact(w http.ResponseWriter, r *http.Request) {
	result, err := h.workspaceService.MemberTaskImpact(r.Context(), chi.URLParam(r, "id"), middleware.GetUserID(r.Context()), chi.URLParam(r, "memberId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Could not load open task counts.")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// OffboardMember handles an explicit request to change open task owners on removal.
func (h *WorkspaceHandler) OffboardMember(w http.ResponseWriter, r *http.Request) {
	var request model.MemberTaskHandoff
	if err := decodeJSON(r, &request); err != nil || (request.ReplacementMemberID != "" && uuid.Validate(request.ReplacementMemberID) != nil) {
		writeError(w, http.StatusBadRequest, "Invalid task handoff.")
		return
	}
	err := h.workspaceService.OffboardMember(r.Context(), chi.URLParam(r, "id"), middleware.GetUserID(r.Context()), chi.URLParam(r, "memberId"), request)
	if err != nil {
		var command *service.CommandError
		if errors.As(err, &command) {
			writeError(w, http.StatusBadRequest, command.Message)
			return
		}
		writeError(w, http.StatusBadRequest, "Could not remove the member and update open tasks.")
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "member removed"})
}
