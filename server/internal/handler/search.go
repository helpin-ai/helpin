package handler

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

type workspaceSearcher interface {
	SearchWorkspaceForActor(ctx context.Context, meta model.InternalCommandContext, query string, entityTypes []string, limit, offset, perTypeLimit int) (*service.WorkspaceSearchResult, error)
}

type SearchHandler struct {
	searchService   *service.SearchService
	workspaceSearch workspaceSearcher
}

func NewSearchHandler(searchService *service.SearchService, workspaceSearch workspaceSearcher) *SearchHandler {
	return &SearchHandler{searchService: searchService, workspaceSearch: workspaceSearch}
}

func (h *SearchHandler) Search(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	query := r.URL.Query().Get("q")
	if query == "" {
		writeError(w, http.StatusBadRequest, "q parameter is required")
		return
	}

	results, err := h.searchService.Search(r.Context(), workspaceID, query)
	if err != nil {
		log.Printf("search error: %v", err)
		writeError(w, http.StatusInternalServerError, "search failed")
		return
	}

	writeJSON(w, http.StatusOK, results)
}

// SearchWorkspace searches every app the member can read (PM, docs, people,
// CRM, support) through the same ranked search agents use.
func (h *SearchHandler) SearchWorkspace(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	actor := authorization.GetActor(r.Context())
	if actor == nil || h.workspaceSearch == nil {
		writeError(w, http.StatusForbidden, "search is unavailable")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeError(w, http.StatusBadRequest, "q parameter is required")
		return
	}
	var types []string
	for _, value := range strings.Split(r.URL.Query().Get("types"), ",") {
		if value = strings.TrimSpace(value); value != "" {
			types = append(types, value)
		}
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	perType, _ := strconv.Atoi(r.URL.Query().Get("per_type"))
	teamIDs := make([]string, 0, len(actor.TeamMemberships))
	for _, membership := range actor.TeamMemberships {
		teamIDs = append(teamIDs, membership.TeamID)
	}
	meta := model.InternalCommandContext{WorkspaceID: workspaceID, ActorID: actor.UserID, ActorRole: actor.Role, ActorTeamIDs: teamIDs}
	result, err := h.workspaceSearch.SearchWorkspaceForActor(r.Context(), meta, query, types, limit, offset, perType)
	if err != nil {
		var commandErr *service.CommandError
		if (errors.As(err, &commandErr) && commandErr.Kind == service.CommandErrorInvalidInput) || strings.Contains(err.Error(), "unsupported type") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		slog.ErrorContext(r.Context(), "workspace search failed", "error", err, "workspace_id", workspaceID, "user_id", actor.UserID)
		writeError(w, http.StatusInternalServerError, "search failed")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
