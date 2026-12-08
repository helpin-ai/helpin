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
	CountWorkspaceForActor(ctx context.Context, meta model.InternalCommandContext, query string, entityTypes []string) (*service.WorkspaceSearchCounts, error)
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
	meta, query, types, ok := h.workspaceSearchRequest(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	perType, _ := strconv.Atoi(r.URL.Query().Get("per_type"))
	result, err := h.workspaceSearch.SearchWorkspaceForActor(r.Context(), meta, query, types, limit, offset, perType)
	if err != nil {
		writeWorkspaceSearchError(w, r, meta, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// CountWorkspace handles GET /api/search/workspace/counts: how many results
// each type has for the query, with the same matching and access as search.
func (h *SearchHandler) CountWorkspace(w http.ResponseWriter, r *http.Request) {
	meta, query, types, ok := h.workspaceSearchRequest(w, r)
	if !ok {
		return
	}
	result, err := h.workspaceSearch.CountWorkspaceForActor(r.Context(), meta, query, types)
	if err != nil {
		writeWorkspaceSearchError(w, r, meta, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// workspaceSearchRequest reads the actor, query and types shared by the
// workspace search endpoints, writing the error response when they are invalid.
func (h *SearchHandler) workspaceSearchRequest(w http.ResponseWriter, r *http.Request) (model.InternalCommandContext, string, []string, bool) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return model.InternalCommandContext{}, "", nil, false
	}
	actor := authorization.GetActor(r.Context())
	if actor == nil || h.workspaceSearch == nil {
		writeError(w, http.StatusForbidden, "search is unavailable")
		return model.InternalCommandContext{}, "", nil, false
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeError(w, http.StatusBadRequest, "q parameter is required")
		return model.InternalCommandContext{}, "", nil, false
	}
	var types []string
	for _, value := range strings.Split(r.URL.Query().Get("types"), ",") {
		if value = strings.TrimSpace(value); value != "" {
			types = append(types, value)
		}
	}
	teamIDs := make([]string, 0, len(actor.TeamMemberships))
	for _, membership := range actor.TeamMemberships {
		teamIDs = append(teamIDs, membership.TeamID)
	}
	meta := model.InternalCommandContext{WorkspaceID: workspaceID, ActorID: actor.UserID, ActorRole: actor.Role, ActorTeamIDs: teamIDs}
	return meta, query, types, true
}

func writeWorkspaceSearchError(w http.ResponseWriter, r *http.Request, meta model.InternalCommandContext, err error) {
	var commandErr *service.CommandError
	if (errors.As(err, &commandErr) && commandErr.Kind == service.CommandErrorInvalidInput) || strings.Contains(err.Error(), "unsupported type") {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	slog.ErrorContext(r.Context(), "workspace search failed", "error", err, "workspace_id", meta.WorkspaceID, "user_id", meta.ActorID)
	writeError(w, http.StatusInternalServerError, "search failed")
}
