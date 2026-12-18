package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// The reviewer gate and workspace permissions are applied by the router.
// Check the resolved actor as well, including on partial refreshes.
func (h *SupportCoverageHandler) RequireImprovementSource(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := h.improvementActor(w, r)
		if a == nil {
			return
		}
		id, suggestion := chi.URLParam(r, "gapId"), chi.URLParam(r, "suggestionId")
		if h.coverageSvc == nil || (id != "" && uuid.Validate(id) != nil) || (suggestion != "" && uuid.Validate(suggestion) != nil) {
			http.NotFound(w, r)
			return
		}
		ok, err := h.coverageSvc.CanReadImprovement(r.Context(), *a, id, suggestion)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not verify access to this item")
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *SupportCoverageHandler) improvementActor(w http.ResponseWriter, r *http.Request) *authorization.Actor {
	w.Header().Set("Cache-Control", "private, no-store")
	a := authorization.GetActor(r.Context())
	if a == nil || a.WorkspaceID == "" || a.WorkspaceMemberID == "" || a.Role == "" ||
		a.WorkspaceID != middleware.GetWorkspaceID(r.Context()) || a.UserID != middleware.GetUserID(r.Context()) || a.UserID == "" {
		http.NotFound(w, r)
		return nil
	}
	return a
}

func (h *SupportCoverageHandler) PreviewImprovements(w http.ResponseWriter, r *http.Request) {
	if h.ImprovementReplay == nil {
		http.NotFound(w, r)
		return
	}
	a := h.improvementActor(w, r)
	if a == nil {
		return
	}
	report, err := h.ImprovementReplay.Preview(r.Context(), *a)
	if err != nil {
		slog.ErrorContext(r.Context(), "support improvement snapshot unavailable", "workspace_id", a.WorkspaceID, "error", err)
		writeError(w, 500, "Could not read the improvement snapshot")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *SupportCoverageHandler) CheckImprovement(w http.ResponseWriter, r *http.Request) {
	if h.ImprovementReplay == nil {
		http.NotFound(w, r)
		return
	}
	a := h.improvementActor(w, r)
	if a == nil {
		return
	}
	var request service.ImprovementCheck
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&request); err != nil || dec.Decode(new(any)) != io.EOF || uuid.Validate(request.Query.ID) != nil || (request.Query.Origin != "" && uuid.Validate(request.Query.Origin) != nil) {
		writeError(w, 400, "Invalid improvement check")
		return
	}
	for _, c := range request.Query.Candidates {
		if uuid.Validate(c.ID) != nil || (c.Origin != "" && uuid.Validate(c.Origin) != nil) {
			writeError(w, 400, "Invalid comparison")
			return
		}
	}
	result, err := h.ImprovementReplay.Check(r.Context(), *a, request)
	switch {
	case errors.Is(err, service.ErrImprovementChanged):
		writeError(w, 409, "Evidence changed. Refresh the snapshot.")
	case errors.Is(err, service.ErrImprovementBusy):
		writeError(w, 409, "This comparison is already running")
	case errors.Is(err, service.ErrImprovementInvalid):
		writeError(w, 400, "Invalid improvement check")
	case err != nil:
		slog.ErrorContext(r.Context(), "support improvement comparison unavailable", "workspace_id", a.WorkspaceID, "error", err)
		writeError(w, 500, "Could not run the improvement check")
	default:
		writeJSON(w, http.StatusOK, result)
	}
}
