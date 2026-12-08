package service

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

var searchTaskKeyPattern = regexp.MustCompile(`^([A-Z]{2,5})-(\d+)$`)

const searchDefaultLimit = 20

type SearchService struct {
	searchRepo    *repository.SearchRepository
	workspaceRepo *repository.WorkspaceRepository
}

func NewSearchService(searchRepo *repository.SearchRepository, workspaceRepo *repository.WorkspaceRepository) *SearchService {
	return &SearchService{searchRepo: searchRepo, workspaceRepo: workspaceRepo}
}

func (s *SearchService) Search(ctx context.Context, workspaceID, query string) (*model.SearchResponse, error) {
	return s.SearchLimit(ctx, workspaceID, query, searchDefaultLimit)
}

// SearchLimit returns a bounded per-entity candidate set for callers that
// paginate or rank a merged workspace result list.
func (s *SearchService) SearchLimit(ctx context.Context, workspaceID, query string, limit int) (*model.SearchResponse, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}

	resolvedDisplayID := s.taskKeyDisplayID(ctx, workspaceID, query)

	resp, err := s.searchRepo.SearchLimit(ctx, workspaceID, query, resolvedDisplayID, limit)
	if err != nil {
		return nil, err
	}
	s.populateTaskKeys(ctx, workspaceID, resp)
	return resp, nil
}

// CountMatches counts every record of the requested core types that the
// query matches. taskTeamIDs limits team tasks to those teams; nil means all.
func (s *SearchService) CountMatches(ctx context.Context, workspaceID, query string, types []string, taskTeamIDs []string) (map[string]int, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	return s.searchRepo.CountMatches(ctx, workspaceID, query, s.taskKeyDisplayID(ctx, workspaceID, query), types, taskTeamIDs)
}

// taskKeyDisplayID returns the task number when the query is a task key of
// this workspace, current or retired (HLP-42), and 0 otherwise.
func (s *SearchService) taskKeyDisplayID(ctx context.Context, workspaceID, query string) int {
	m := searchTaskKeyPattern.FindStringSubmatch(strings.ToUpper(query))
	if m == nil {
		return 0
	}
	keyPrefix := m[1]
	displayID, _ := strconv.Atoi(m[2])
	ws, err := s.workspaceRepo.GetByID(ctx, workspaceID)
	if err != nil || ws == nil {
		return 0
	}
	if strings.EqualFold(keyPrefix, ws.WorkspaceKey) {
		return displayID
	}
	resolved, err := s.workspaceRepo.FindWorkspaceByKeyOrAlias(ctx, keyPrefix)
	if err == nil && resolved != nil && resolved.ID == workspaceID {
		return displayID
	}
	return 0
}

// populateTaskKeys sets TaskKey on task search results.
func (s *SearchService) populateTaskKeys(ctx context.Context, workspaceID string, resp *model.SearchResponse) {
	if resp == nil || len(resp.Tasks) == 0 {
		return
	}
	ws, err := s.workspaceRepo.GetByID(ctx, workspaceID)
	if err != nil || ws == nil {
		return
	}
	for i := range resp.Tasks {
		if resp.Tasks[i].DisplayID > 0 {
			resp.Tasks[i].TaskKey = model.FormatTaskKey(ws.WorkspaceKey, resp.Tasks[i].DisplayID)
		}
	}
}
