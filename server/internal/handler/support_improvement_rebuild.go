package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// The router also requires the private preview, support.read and support.edit.
// Scoped agents can never initiate or inspect a workspace-wide rebuild.
func (h *SupportCoverageHandler) RebuildImprovements(w http.ResponseWriter, r *http.Request) {
	a := h.improvementActor(w, r)
	if a == nil {
		return
	}
	if h.coverageSvc == nil || (a.Role != model.RoleAdmin && a.Role != model.RoleOwner) || authorization.GetSupportAgentScope(r.Context()) != nil {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		page := 1
		if value := r.URL.Query().Get("page"); value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 1000000 {
				writeError(w, http.StatusBadRequest, "Invalid preview page")
				return
			}
			page = n
		}
		section := r.URL.Query().Get("section")
		switch section {
		case "sources":
			q := r.URL.Query()
			id, entry := q.Get("id"), q.Get("entry")
			generation, err := strconv.Atoi(q.Get("generation"))
			if err != nil || generation < 1 || uuid.Validate(id) != nil || uuid.Validate(entry) != nil {
				writeError(w, 400, "A reviewed preview and item are required")
				return
			}
			sources, err := h.coverageSvc.RebuildSources(r.Context(), *a, id, generation, entry, page)
			if errors.Is(err, repository.ErrRebuildChanged) || errors.Is(err, repository.ErrRebuildOutdated) {
				writeError(w, 409, "This preview has changed. Check the latest comparison.")
				return
			}
			if err != nil {
				writeError(w, 500, "Could not load source conversations")
				return
			}
			writeJSON(w, http.StatusOK, sources)
			return
		case "", "findings", "archive", "keep":
		default:
			writeError(w, 400, "Invalid preview section")
			return
		}
		preview, err := h.coverageSvc.RebuildPreview(r.Context(), a.WorkspaceID, page, section)
		if err != nil {
			writeError(w, 500, "Could not load the rebuild preview")
			return
		}
		writeJSON(w, http.StatusOK, preview)
		return
	}
	var req struct {
		Action     string `json:"action"`
		ID         string `json:"id"`
		Generation int    `json:"generation"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if r.Method != http.MethodPost || decoder.Decode(&req) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(w, 400, "Invalid rebuild request")
		return
	}
	switch req.Action {
	case "start":
		if req.ID != "" || req.Generation != 0 {
			writeError(w, 400, "Unexpected preview ID")
			return
		}
	case "resume", "refresh", "discard", "apply", "undo":
		if uuid.Validate(req.ID) != nil || req.Generation < 1 {
			writeError(w, 400, "A current preview is required")
			return
		}
	default:
		writeError(w, 400, "Unknown rebuild action")
		return
	}
	err := h.coverageSvc.ChangeImprovementRebuild(r.Context(), a.WorkspaceID, a.UserID, req.ID, req.Generation, req.Action)
	switch {
	case errors.Is(err, repository.ErrRebuildChanged):
		writeError(w, 409, "This preview has changed. Check the latest status.")
	case errors.Is(err, repository.ErrRebuildOutdated):
		if req.Action == "undo" {
			writeError(w, 409, "The queue has changed since the rebuild. Undo is no longer safe.")
			return
		}
		writeError(w, 409, "The queue has changed. Refresh the comparison before applying.")
	case err != nil:
		slog.ErrorContext(r.Context(), "support improvement rebuild failed", "workspace_id", a.WorkspaceID, "action", req.Action, "error", err)
		writeError(w, 500, "Could not update the rebuild. Check its status and try again.")
	default:
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}
