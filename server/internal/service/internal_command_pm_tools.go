package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

var pmDiscoveryTargets = []string{"workspace", "task", "epic", "sprint", "objective", "support_coverage_gap"}

type pmCommandPage struct {
	Page    int  `json:"page"`
	PerPage int  `json:"per_page"`
	Limit   int  `json:"limit"`
	Offset  *int `json:"offset"`
}

func normalizeCommandPagination(page, perPage, limit int, offset *int) (model.PMPagination, int, int, error) {
	canonical := limit != 0 || offset != nil
	legacy := page != 0 || perPage != 0
	if canonical && legacy {
		return model.PMPagination{}, 0, 0, fmt.Errorf("use limit/offset or page/per_page, not both")
	}
	if canonical {
		if limit == 0 {
			limit = 50
		}
		if limit < 1 || limit > 100 {
			return model.PMPagination{}, 0, 0, errCommandInput("limit must be between 1 and 100")
		}
		value := 0
		if offset != nil {
			value = *offset
		}
		if value < 0 {
			return model.PMPagination{}, 0, 0, errCommandInput("offset must be zero or greater")
		}
		return model.PMPagination{Page: 1, PerPage: limit, Offset: &value}, value, limit, nil
	}
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 50
	}
	if perPage > 100 {
		return model.PMPagination{}, 0, 0, errCommandInput("per_page must not exceed 100")
	}
	if page-1 > math.MaxInt/perPage {
		value := math.MaxInt
		return model.PMPagination{Page: page, PerPage: perPage, Offset: &value}, value, perPage, nil
	}
	value := (page - 1) * perPage
	return model.PMPagination{Page: page, PerPage: perPage, Offset: &value}, value, perPage, nil
}

func commandPaginationOutput(total int64, offset, limit, returned int) map[string]any {
	consumed := returned
	if consumed == 0 && int64(offset) < total {
		consumed = limit
	}
	hasMore := int64(offset+consumed) < total
	var nextOffset *int
	if hasMore {
		next := offset + consumed
		nextOffset = &next
	}
	return map[string]any{
		"total": total, "limit": limit, "offset": offset,
		"has_more": hasMore, "next_offset": nextOffset,
	}
}

// boundedPMCommandPage is retained for callers and tests that still exercise
// the legacy page/per_page compatibility path.
func boundedPMCommandPage[T any](values []T, page, perPage int) []T {
	if page <= 0 || perPage <= 0 || page-1 > len(values)/perPage {
		return []T{}
	}
	start := (page - 1) * perPage
	if start >= len(values) {
		return []T{}
	}
	end := start + perPage
	if end > len(values) {
		end = len(values)
	}
	return values[start:end]
}

func boundedCommandOffset[T any](values []T, offset, limit int) []T {
	if offset < 0 || limit <= 0 || offset >= len(values) {
		return []T{}
	}
	end := offset + limit
	if end > len(values) {
		end = len(values)
	}
	return values[offset:end]
}

func (s *InternalCommandService) registerPMOperationalCommands() {
	if s == nil {
		return
	}
	s.registerPMDiscoveryCommands()
	s.registerPMTaskCommands()
	s.registerPMEpicCommands()
	s.registerPMSprintCommands()
	s.registerPMObjectiveCommands()
	s.extendExistingPMTaskCommands()
}

func (s *InternalCommandService) registerPMDiscoveryCommands() {
	s.register(InternalCommandDefinition{
		Name:                   "workspace.list_members",
		Module:                 "workspace",
		Mutating:               false,
		SupportedTargetTypes:   pmDiscoveryTargets,
		RequiredPermissionsAll: []authorization.Permission{authorization.PermWorkspaceRead, authorization.PermPMRead},
		Tool:                   mustCommandToolMetadata("workspace.list_members"),
		Execute:                s.executeListWorkspaceMembers,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.list_labels",
		Module:               "pm",
		Mutating:             false,
		SupportedTargetTypes: pmDiscoveryTargets,
		Tool:                 mustCommandToolMetadata("pm.list_labels"),
		Execute:              s.executeListPMLabels,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.list_team_workflows_with_stages",
		Module:               "pm",
		Mutating:             false,
		SupportedTargetTypes: pmDiscoveryTargets,
		Tool:                 mustCommandToolMetadata("pm.list_team_workflows_with_stages"),
		Execute:              s.executeListPMTeamWorkflows,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.list_tasks",
		Module:               "pm",
		Mutating:             false,
		SupportedTargetTypes: pmDiscoveryTargets,
		Tool:                 mustCommandToolMetadata("pm.list_tasks"),
		Execute:              s.executeListPMTasks,
	})
}

func (s *InternalCommandService) executeListWorkspaceMembers(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.workspaceRepo == nil {
		return nil, fmt.Errorf("workspace repository is not configured")
	}
	var req struct {
		pmCommandPage
		Search string `json:"search"`
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("parse list workspace members input: %w", err)
		}
	}
	members, err := s.workspaceRepo.ListAssignableMembers(ctx, meta.WorkspaceID)
	if err != nil {
		return nil, err
	}
	teamsByUser, err := s.workspaceRepo.ListActiveTeamIDsByUser(ctx, meta.WorkspaceID)
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(members))
	name := strings.ToLower(strings.TrimSpace(req.Search))
	for _, member := range members {
		if name != "" && !strings.Contains(strings.ToLower(member.DisplayName), name) {
			continue
		}
		if member.Status != model.WorkspaceMemberStatusActive || member.UserID == nil || strings.TrimSpace(*member.UserID) == "" {
			continue
		}
		teamIDs := teamsByUser[strings.TrimSpace(*member.UserID)]
		sort.Strings(teamIDs)
		rows = append(rows, map[string]any{
			"member_id":    member.ID,
			"user_id":      strings.TrimSpace(*member.UserID),
			"display_name": member.DisplayName,
			"role":         member.Role,
			"team_ids":     teamIDs,
		})
	}
	pagination, offset, limit, err := normalizeCommandPagination(req.Page, req.PerPage, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	items := boundedCommandOffset(rows, offset, limit)
	response := commandPaginationOutput(int64(len(rows)), offset, limit, len(items))
	response["members"] = items
	if req.Page > 0 || req.PerPage > 0 {
		response["page"] = pagination.Page
		response["per_page"] = pagination.PerPage
	}
	return mustJSON(response), nil
}

func (s *InternalCommandService) executeListPMLabels(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.labelService == nil {
		return nil, fmt.Errorf("label service is not configured")
	}
	var req struct {
		pmCommandPage
		TeamID string `json:"team_id"`
		Name   string `json:"name"`
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("parse list labels input: %w", err)
		}
	}
	teamID := strings.TrimSpace(req.TeamID)
	agentTeams, err := commandAgentTeamFilter(meta)
	if err != nil {
		return nil, err
	}
	if teamID != "" && !canAccessTeam(ctx, &teamID) {
		return nil, errCommandNotFound("team")
	}
	labels, err := s.labelService.ListByWorkspace(ctx, meta.WorkspaceID, stringPtrOrNil(teamID), true)
	if err != nil {
		return nil, err
	}
	nameFilter := strings.ToLower(strings.TrimSpace(req.Name))
	rows := make([]map[string]any, 0, len(labels))
	for _, label := range labels {
		if label.Archived {
			continue
		}
		if label.TeamID != nil && !canAccessTeam(ctx, label.TeamID) {
			continue
		}
		if label.TeamID != nil && len(agentTeams) > 0 && !containsCommandTeam(agentTeams, label.TeamID) {
			continue
		}
		if nameFilter != "" && !strings.Contains(strings.ToLower(label.Name), nameFilter) {
			continue
		}
		rows = append(rows, map[string]any{
			"label_id": label.ID,
			"name":     label.Name,
			"team_id":  label.TeamID,
			"color":    label.Color,
		})
	}
	pagination, offset, limit, err := normalizeCommandPagination(req.Page, req.PerPage, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	items := boundedCommandOffset(rows, offset, limit)
	response := commandPaginationOutput(int64(len(rows)), offset, limit, len(items))
	response["labels"] = items
	if req.Page > 0 || req.PerPage > 0 {
		response["page"] = pagination.Page
		response["per_page"] = pagination.PerPage
	}
	return mustJSON(response), nil
}

func (s *InternalCommandService) executeListPMTeamWorkflows(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.workflowService == nil || s.workspaceRepo == nil {
		return nil, fmt.Errorf("workflow service is not configured")
	}
	var req struct {
		pmCommandPage
		TeamID string `json:"team_id"`
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("parse list team workflows input: %w", err)
		}
	}
	requestedTeamID := strings.TrimSpace(req.TeamID)
	agentTeams, err := commandAgentTeamFilter(meta)
	if err != nil {
		return nil, err
	}
	if requestedTeamID != "" && len(agentTeams) > 0 && !containsCommandTeam(agentTeams, &requestedTeamID) {
		return nil, errCommandNotFound("team")
	}
	teams, err := s.workspaceRepo.ListTeams(ctx, meta.WorkspaceID)
	if err != nil {
		return nil, err
	}
	workflows, err := s.workflowService.ListByWorkspace(ctx, meta.WorkspaceID)
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(teams))
	for _, team := range teams {
		if requestedTeamID != "" && team.ID != requestedTeamID {
			continue
		}
		if !canAccessTeam(ctx, &team.ID) {
			continue
		}
		if len(agentTeams) > 0 && !containsCommandTeam(agentTeams, &team.ID) {
			continue
		}
		workflow := resolvedCommandTeamWorkflow(workflows, team.ID)
		if workflow == nil || workflow.Workflow.WorkspaceID != meta.WorkspaceID {
			continue
		}
		states := make([]map[string]any, 0, len(workflow.States))
		for _, state := range workflow.States {
			states = append(states, map[string]any{
				"state_id": state.ID,
				"name":     state.Name,
				"type":     state.StateType,
				"position": state.Position,
				"default":  state.IsDefault,
			})
		}
		rows = append(rows, map[string]any{
			"team_id":          team.ID,
			"team_name":        team.Name,
			"workflow_id":      workflow.Workflow.ID,
			"workflow_name":    workflow.Workflow.Name,
			"default_state_id": workflow.Workflow.DefaultStateID,
			"states":           states,
		})
	}
	if requestedTeamID != "" && len(rows) == 0 {
		return nil, errCommandNotFound("team")
	}
	pagination, offset, limit, err := normalizeCommandPagination(req.Page, req.PerPage, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	items := boundedCommandOffset(rows, offset, limit)
	response := commandPaginationOutput(int64(len(rows)), offset, limit, len(items))
	response["workflows"] = items
	if req.Page > 0 || req.PerPage > 0 {
		response["page"] = pagination.Page
		response["per_page"] = pagination.PerPage
	}
	return mustJSON(response), nil
}

func resolvedCommandTeamWorkflow(workflows []model.WorkflowWithStates, teamID string) *model.WorkflowWithStates {
	var fallback *model.WorkflowWithStates
	for index := range workflows {
		workflow := &workflows[index]
		if workflow.Workflow.TeamID != nil && strings.TrimSpace(*workflow.Workflow.TeamID) == teamID {
			return workflow
		}
		if workflow.Workflow.TeamID == nil || strings.TrimSpace(*workflow.Workflow.TeamID) == "" {
			if fallback == nil {
				fallback = workflow
			}
		}
	}
	return fallback
}

func (s *InternalCommandService) executeListPMTasks(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.taskService == nil {
		return nil, fmt.Errorf("task service is not configured")
	}
	var req struct {
		pmCommandPage
		Query               string   `json:"query"`
		LabelID             string   `json:"label_id"`
		TeamID              string   `json:"team_id"`
		EpicID              string   `json:"epic_id"`
		SprintID            string   `json:"sprint_id"`
		WorkflowID          string   `json:"workflow_id"`
		StateID             string   `json:"state_id"`
		TaskType            string   `json:"task_type"`
		Priority            string   `json:"priority"`
		Severity            string   `json:"severity"`
		Completed           *bool    `json:"completed"`
		Archived            *bool    `json:"archived"`
		UpdatedAfter        string   `json:"updated_after"`
		TaskID              string   `json:"task_id"`
		OwnerMemberIDs      []string `json:"owner_member_ids"`
		OwnedByActor        bool     `json:"owned_by_actor"`
		OpenOnly            bool     `json:"open_only"`
		IncludeDescriptions bool     `json:"include_descriptions"`
		IncludeComments     bool     `json:"include_comments"`
		DetailLevel         string   `json:"detail_level"`
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("parse list tasks input: %w", err)
		}
	}
	req.TaskID = strings.TrimSpace(firstNonEmptyCommand(req.TaskID, commandTaskTargetID(meta)))
	if strings.TrimSpace(meta.TargetType) == "epic" && strings.TrimSpace(req.EpicID) == "" {
		req.EpicID = strings.TrimSpace(meta.TargetID)
	}
	if strings.TrimSpace(meta.TargetType) == "sprint" && strings.TrimSpace(req.SprintID) == "" {
		req.SprintID = strings.TrimSpace(meta.TargetID)
	}
	if req.TaskID != "" {
		return s.listSingleTaskCommand(ctx, meta, req.TaskID, req.OpenOnly, req.IncludeDescriptions)
	}
	req.OwnerMemberIDs = commandTrimStringSlice(req.OwnerMemberIDs)
	if req.OwnedByActor {
		workspaceRepo := s.workspaceRepo
		if workspaceRepo == nil && s.taskService != nil {
			workspaceRepo = s.taskService.workspaceRepo
		}
		if workspaceRepo == nil {
			return nil, fmt.Errorf("owned_by_actor requires workspace membership lookup")
		}
		member, err := workspaceRepo.GetMembership(ctx, meta.WorkspaceID, meta.ActorID)
		if err != nil {
			return nil, err
		}
		if member == nil {
			return nil, fmt.Errorf("owned_by_actor requires an active workspace member actor")
		}
		req.OwnerMemberIDs = commandTrimStringSlice(append(req.OwnerMemberIDs, member.ID))
	}
	if strings.TrimSpace(req.UpdatedAfter) != "" {
		if _, err := time.Parse("2006-01-02", strings.TrimSpace(req.UpdatedAfter)); err != nil {
			return nil, errCommandInput("updated_after must be YYYY-MM-DD")
		}
	}
	pagination, offset, limit, err := normalizeCommandPagination(req.Page, req.PerPage, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	archived := req.Archived
	completed := req.Completed
	if archived == nil {
		includeArchived := false
		archived = &includeArchived
	}
	if req.OpenOnly {
		open := false
		completed = &open
		archived = &open
	}
	filters := model.PMTaskFilters{
		Search:          stringPtrOrNil(req.Query),
		LabelID:         stringPtrOrNil(req.LabelID),
		TeamID:          stringPtrOrNil(req.TeamID),
		EpicID:          stringPtrOrNil(req.EpicID),
		SprintID:        stringPtrOrNil(req.SprintID),
		WorkflowID:      stringPtrOrNil(req.WorkflowID),
		WorkflowStateID: stringPtrOrNil(req.StateID),
		TaskType:        stringPtrOrNil(req.TaskType),
		OwnerMemberIDs:  req.OwnerMemberIDs,
		Priority:        stringPtrOrNil(req.Priority),
		Severity:        stringPtrOrNil(req.Severity),
		Completed:       completed,
		UpdatedAfter:    stringPtrOrNil(req.UpdatedAfter),
		Archived:        archived,
	}
	if agentTeams, err := commandAgentTeamFilter(meta); err != nil {
		return nil, err
	} else if len(agentTeams) > 0 {
		filters.AccessibleTeamIDs = agentTeams
	}
	tasks, total, err := s.taskService.List(ctx, meta.WorkspaceID, filters, pagination)
	if err != nil {
		return nil, err
	}
	commentsByTask := map[string][]model.CommentWithAuthor{}
	detailLevel := strings.ToLower(strings.TrimSpace(req.DetailLevel))
	if detailLevel != "" && detailLevel != "summary" && detailLevel != "compact" && detailLevel != "full" {
		return nil, errCommandInput("detail_level must be summary, compact, or full")
	}
	if detailLevel == "compact" || req.IncludeComments {
		if s.commentService == nil {
			return nil, fmt.Errorf("comment service is not configured")
		}
		taskIDs := make([]string, 0, len(tasks))
		for _, task := range tasks {
			taskIDs = append(taskIDs, task.ID)
		}
		commentsByTask, err = s.commentService.ListByEntityIDs(ctx, "task", taskIDs)
		if err != nil {
			return nil, err
		}
	}
	rows := make([]map[string]any, 0, len(tasks))
	for _, task := range tasks {
		if detailLevel == "compact" {
			rows = append(rows, buildCompactTaskItem(task, commentsByTask[task.ID]))
			continue
		}
		row := compactCommandBoardTask(task)
		if req.IncludeDescriptions {
			row["description"] = task.Description
		}
		if req.IncludeComments {
			row["comments"] = compactTaskComments(commentsByTask[task.ID], 10)
		}
		rows = append(rows, row)
	}
	if detailLevel == "compact" {
		return marshalCompactTaskResponse(rows, total, limit, offset)
	}
	response := commandPaginationOutput(total, offset, limit, len(rows))
	response["tasks"] = rows
	response["detail_level"] = detailLevel
	if req.Page > 0 || req.PerPage > 0 {
		response["page"] = pagination.Page
		response["per_page"] = pagination.PerPage
	}
	return mustJSON(response), nil
}

func compactCommandBoardTask(task model.BoardTask) map[string]any {
	return map[string]any{
		"task_id":          task.ID,
		"markdown_link":    helpinTaskMarkdownLink(task.TaskKey, task.Name, task.ID),
		"display_id":       task.DisplayID,
		"task_key":         task.TaskKey,
		"name":             task.Name,
		"task_type":        task.TaskType,
		"team_id":          task.TeamID,
		"workflow_id":      task.WorkflowID,
		"state_id":         task.WorkflowStateID,
		"state_name":       task.StateName,
		"epic_id":          task.EpicID,
		"sprint_id":        task.SprintID,
		"owner_member_ids": task.OwnerMemberIDs,
		"completed":        task.Completed,
		"archived":         task.Archived,
		"priority":         task.Priority,
		"severity":         task.Severity,
		"blocked":          task.Blocked,
		"blocker":          task.Blocker,
		"deadline":         task.Deadline,
		"labels":           task.Labels,
		"updated_at":       task.UpdatedAt,
	}
}

func (s *InternalCommandService) registerPMTaskCommands() {
	s.register(InternalCommandDefinition{
		Name:                 "pm.create_task",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "epic", "sprint"},
		Tool:                 mustCommandToolMetadata("pm.create_task"),
		Execute:              s.executeCreatePMTask,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.get_task",
		Module:               "pm",
		Mutating:             false,
		SupportedTargetTypes: pmDiscoveryTargets,
		Tool:                 mustCommandToolMetadata("pm.get_task"),
		Execute:              s.executeGetPMTask,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.list_task_attachments",
		Module:               "pm",
		SupportedTargetTypes: pmDiscoveryTargets,
		Tool:                 mustCommandToolMetadata("pm.list_task_attachments"),
		Execute:              s.executeListTaskAttachments,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.read_task_attachment",
		Module:               "pm",
		SupportedTargetTypes: pmDiscoveryTargets,
		Tool:                 mustCommandToolMetadata("pm.read_task_attachment"),
		Execute:              s.executeReadTaskAttachment,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.analyze_task_attachment",
		Module:               "pm",
		SupportedTargetTypes: pmDiscoveryTargets,
		Tool:                 mustCommandToolMetadata("pm.analyze_task_attachment"),
		Execute:              s.executeAnalyzeTaskAttachment,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.update_task",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "task", "epic", "sprint"},
		Tool:                 mustCommandToolMetadata("pm.update_task"),
		Execute:              s.executeUpdatePMTask,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.list_task_checklist",
		Module:               "pm",
		Mutating:             false,
		SupportedTargetTypes: []string{"workspace", "task", "epic", "sprint", "support_coverage_gap"},
		Tool:                 mustCommandToolMetadata("pm.list_task_checklist"),
		Execute:              s.executeListTaskChecklist,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.create_task_checklist_item",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "task", "epic", "sprint"},
		Tool:                 mustCommandToolMetadata("pm.create_task_checklist_item"),
		Execute:              s.executeCreateTaskChecklistItem,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.update_task_checklist_item",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "task", "epic", "sprint"},
		Tool:                 mustCommandToolMetadata("pm.update_task_checklist_item"),
		Execute:              s.executeUpdateTaskChecklistItem,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.add_comment",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "task", "epic", "sprint", "objective"},
		Tool:                 mustCommandToolMetadata("pm.add_comment"),
		Execute:              s.executeAddPMComment,
	})
}

func (s *InternalCommandService) extendExistingPMTaskCommands() {
	s.register(InternalCommandDefinition{
		Name:                 "pm.update_task_state",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "task", "epic", "sprint"},
		Tool:                 mustCommandToolMetadata("pm.update_task_state"),
		Execute:              s.executeUpdatePMTaskState,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.add_task_comment",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "task", "epic", "sprint", "support_coverage_gap"},
		Tool:                 mustCommandToolMetadata("pm.add_task_comment"),
		Execute:              s.executeAddTaskComment,
	})
	s.register(InternalCommandDefinition{
		Name:                 "pm.set_task_dependencies",
		Module:               "pm",
		Mutating:             true,
		SupportedTargetTypes: []string{"workspace", "epic", "sprint"},
		Tool:                 mustCommandToolMetadata("pm.set_task_dependencies"),
		Execute:              s.executeSetPMTaskDependencies,
	})

	if def, ok := s.definitions["release.get_task_context"]; ok {
		def.SupportedTargetTypes = pmDiscoveryTargets
		s.definitions[def.Name] = def
	}
	if def, ok := s.definitions["workspace.list_teams"]; ok {
		def.SupportedTargetTypes = pmDiscoveryTargets
		s.definitions[def.Name] = def
	}
}

func (s *InternalCommandService) executeCreatePMTask(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.taskService == nil {
		return nil, fmt.Errorf("task service is not configured")
	}
	var req struct {
		Name           string   `json:"name"`
		Description    *string  `json:"description"`
		TaskType       string   `json:"task_type"`
		Estimate       *int     `json:"estimate"`
		Priority       *string  `json:"priority"`
		Severity       *string  `json:"severity"`
		EpicID         *string  `json:"epic_id"`
		SprintID       *string  `json:"sprint_id"`
		TeamID         string   `json:"team_id"`
		WorkflowID     *string  `json:"workflow_id"`
		StateID        *string  `json:"state_id"`
		OwnerMemberIDs []string `json:"owner_member_ids"`
		LabelIDs       []string `json:"label_ids"`
		Deadline       *string  `json:"deadline"`
		Blocked        *bool    `json:"blocked"`
		Blocker        *string  `json:"blocker"`
		ChecklistItems []struct {
			Text       string  `json:"text"`
			Position   *int    `json:"position"`
			AssigneeID *string `json:"assignee_id"`
			DueDate    *string `json:"due_date"`
		} `json:"checklist_items"`
		SupportConversationID string `json:"support_conversation_id"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse create task input: %w", err)
	}
	req.Name = strings.TrimSpace(req.Name)
	req.TeamID = strings.TrimSpace(req.TeamID)
	if req.Name == "" || req.TeamID == "" {
		return nil, errCommandInput("name and team_id are required")
	}
	conversationID := strings.TrimSpace(req.SupportConversationID)
	if conversationID != "" {
		if err := s.checkSupportTaskLink(ctx, meta, conversationID); err != nil {
			return nil, err
		}
	}
	if err := requireCommandAgentTeam(meta, &req.TeamID); err != nil {
		return nil, err
	}
	epicID, err := resolveCommandParentAssociation(meta, commandDerefString(req.EpicID), "epic")
	if err != nil {
		return nil, err
	}
	sprintID, err := resolveCommandParentAssociation(meta, commandDerefString(req.SprintID), "sprint")
	if err != nil {
		return nil, err
	}
	if err := s.validateCommandAgentParentScope(ctx, meta, epicID, sprintID); err != nil {
		return nil, err
	}
	var deadline *time.Time
	if req.Deadline != nil {
		deadline, err = parseStrictPMCommandDate(*req.Deadline, "deadline", true)
		if err != nil {
			return nil, err
		}
	}
	checklistItems := make([]model.CreateChecklistItemRequest, 0, len(req.ChecklistItems))
	for index, item := range req.ChecklistItems {
		var dueDate *time.Time
		if item.DueDate != nil {
			dueDate, err = parseStrictPMCommandDate(*item.DueDate, fmt.Sprintf("checklist_items[%d].due_date", index), false)
			if err != nil {
				return nil, err
			}
		}
		if err := s.validateChecklistAssignee(ctx, meta.WorkspaceID, item.AssigneeID, false); err != nil {
			return nil, fmt.Errorf("checklist_items[%d]: %w", index, err)
		}
		checklistItems = append(checklistItems, model.CreateChecklistItemRequest{Text: item.Text, Position: item.Position, AssigneeID: normalizeOptionalCommandString(item.AssigneeID), DueDate: dueDate})
	}
	createReq := model.CreateTaskRequest{
		WorkspaceID:     meta.WorkspaceID,
		Name:            req.Name,
		Description:     normalizeTaskDescriptionRichText(req.Description),
		TaskType:        strings.TrimSpace(req.TaskType),
		WorkflowID:      commandDerefString(req.WorkflowID),
		WorkflowStateID: commandDerefString(req.StateID),
		EpicID:          stringPtrOrNil(epicID),
		SprintID:        stringPtrOrNil(sprintID),
		TeamID:          stringPtrOrNil(req.TeamID),
		OwnerMemberIDs:  commandTrimStringSlice(req.OwnerMemberIDs),
		Estimate:        req.Estimate,
		Priority:        normalizeOptionalCommandString(req.Priority),
		Severity:        normalizeOptionalCommandString(req.Severity),
		Deadline:        deadline,
		Blocked:         req.Blocked,
		Blocker:         normalizeOptionalCommandString(req.Blocker),
		LabelIDs:        commandTrimStringSlice(req.LabelIDs),
		ChecklistItems:  checklistItems,
	}
	detail, err := s.taskService.Create(ctx, createReq, fallbackActor(meta))
	if err != nil {
		return nil, err
	}
	if conversationID != "" {
		supportCtx := s.supportOperationalContext(ctx, meta)
		if err := s.supportInboxService.linkCreatedConversationTask(supportCtx, meta.WorkspaceID, conversationID, detail.Task.ID, fallbackActor(meta), meta.PreserveConversationTask); err != nil {
			return nil, &taskCreatedLinkError{taskKey: detail.Task.TaskKey, cause: err}
		}
	}
	return mustJSON(compactCommandTask(detail)), nil
}

// taskCreatedLinkError preserves the created task's identity for callers recovering the link.
type taskCreatedLinkError struct {
	taskKey string
	cause   error
}

func (e *taskCreatedLinkError) Error() string {
	return fmt.Sprintf("task %s was created but not linked to the conversation: %v", e.taskKey, e.cause)
}

func (e *taskCreatedLinkError) Unwrap() error { return e.cause }

// checkSupportTaskLink requires the same access as linking a task to the
// conversation, before a task is created for it.
func (s *InternalCommandService) checkSupportTaskLink(ctx context.Context, meta model.InternalCommandContext, conversationID string) error {
	if err := s.requireSupportOperationalServices(false); err != nil {
		return err
	}
	linkDef, ok := s.Definition("support.link_conversation_task")
	if !ok {
		return fmt.Errorf("support task linking is not configured")
	}
	if err := s.authorizeCommandActor(meta, linkDef); err != nil {
		return err
	}
	conversation, err := s.supportInboxService.loadConversationAccessible(s.supportOperationalContext(ctx, meta), meta.WorkspaceID, conversationID)
	if err != nil {
		return err
	}
	if conversation == nil {
		return errCommandNotFound("support conversation")
	}
	if meta.PreserveConversationTask {
		if conversation.LinkedTaskID != nil {
			return errConversationAlreadyLinked
		}
		// Existence guards the mutation. The MCP boundary separately checks which references the caller may see.
		linked, err := s.supportInboxService.conversationRepo.ListLinkedTasks(ctx, meta.WorkspaceID, conversation.ID, nil, "", 1, 0)
		if err != nil {
			return err
		}
		if len(linked) > 0 {
			return errConversationAlreadyLinked
		}
	}
	return nil
}

// requireTaskReadAccess applies the PM module and read permission to a human caller.
// The task service additionally checks team visibility when loading the task.
func (s *InternalCommandService) requireTaskReadAccess(ctx context.Context) error {
	actor := authorization.GetActor(ctx)
	if actor == nil || s.authz == nil {
		return nil
	}
	if !s.authz.Can(actor, authorization.PermPMRead) {
		return errCommandNotFound("task")
	}
	allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
	if err != nil {
		return err
	}
	if !allowed {
		return errCommandNotFound("task")
	}
	return nil
}

// agentTaskDetail preserves the public get_task response and adds its file metadata.
type agentTaskDetail struct {
	*model.TaskDetail
	Attachments []model.TaskAttachment `json:"attachments"`
}

func (s *InternalCommandService) executeGetPMTask(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	detail, err := s.getAgentTaskDetail(ctx, meta, input)
	if err != nil {
		return nil, err
	}
	result := compactCommandTask(detail.TaskDetail)
	result["attachments"] = detail.Attachments
	return mustJSON(result), nil
}

func (s *InternalCommandService) getAgentTaskDetail(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (*agentTaskDetail, error) {
	var req struct {
		TaskID  string `json:"task_id"`
		TaskKey string `json:"task_key"`
	}
	if len(input) > 0 {
		if err := decodeStrictInternalCommandInput(input, &req); err != nil {
			return nil, errCommandArguments(`pass a task UUID or key, for example {"task_id":"USE-488"}`)
		}
	}
	// task_key is accepted for callers using the previous two-field contract.
	taskID := strings.TrimSpace(req.TaskID)
	key := strings.ToUpper(strings.TrimSpace(req.TaskKey))
	if key != "" && taskID != "" {
		if !strings.EqualFold(key, taskID) {
			return nil, errCommandArguments(`conflicting task references. Pass one task_id, for example {"task_id":"USE-488"}`)
		}
		key = ""
	}
	if key == "" && searchTaskKeyPattern.MatchString(strings.ToUpper(taskID)) {
		key = taskID
	}
	var detail *model.TaskDetail
	var err error
	switch {
	case key != "":
		if err := s.requireTaskReadAccess(ctx); err != nil {
			return nil, err
		}
		detail, err = s.readCommandTaskByKey(ctx, meta, key)
	case taskID != "":
		id, parseErr := uuid.Parse(taskID)
		if parseErr != nil {
			return nil, errCommandArguments(`task_id must be a UUID or a task key, for example {"task_id":"USE-488"}`)
		}
		detail, err = s.readCommandTask(ctx, meta, id.String())
	case normalizeCommandBarTargetType(meta.TargetType) == "task" && strings.TrimSpace(meta.TargetID) != "":
		detail, err = s.readCommandTask(ctx, meta, "")
	default:
		return nil, errCommandArguments(`pass a task UUID or key, for example {"task_id":"USE-488"}`)
	}
	if err != nil {
		return nil, err
	}
	files, err := s.taskRepo.TaskAttachments(ctx, meta.WorkspaceID, []model.PMTask{detail.Task}, "", 0, -1)
	if err != nil {
		return nil, err
	}
	return &agentTaskDetail{TaskDetail: detail, Attachments: files}, nil
}

func (s *InternalCommandService) resolveCommandTaskKey(ctx context.Context, meta model.InternalCommandContext, taskKey string) (string, error) {
	detail, err := s.readCommandTaskByKey(ctx, meta, taskKey)
	if err != nil {
		return "", err
	}
	return detail.Task.ID, nil
}

func (s *InternalCommandService) readCommandTaskByKey(ctx context.Context, meta model.InternalCommandContext, taskKey string) (*model.TaskDetail, error) {
	taskKey = strings.ToUpper(strings.TrimSpace(taskKey))
	match := searchTaskKeyPattern.FindStringSubmatch(taskKey)
	if match == nil {
		return nil, errCommandArguments("use a task key such as USE-488")
	}
	displayID, err := strconv.Atoi(match[2])
	if err != nil || displayID <= 0 {
		return nil, errCommandArguments("use a task key such as USE-488")
	}
	if s.taskService == nil {
		return nil, fmt.Errorf("task service is not configured")
	}
	workspaceKey := strings.TrimSpace(s.taskService.GetWorkspaceKey(ctx, meta.WorkspaceID))
	if !strings.EqualFold(match[1], workspaceKey) {
		validAlias := false
		if s.workspaceRepo != nil {
			workspace, lookupErr := s.workspaceRepo.FindWorkspaceByKeyOrAlias(ctx, match[1])
			validAlias = lookupErr == nil && workspace != nil && workspace.ID == meta.WorkspaceID
		}
		if !validAlias {
			return nil, errCommandNotFound("task")
		}
	}
	detail, err := s.taskService.GetByDisplayID(ctx, meta.WorkspaceID, displayID)
	if err != nil || detail == nil || detail.Task.WorkspaceID != meta.WorkspaceID {
		return nil, errCommandNotFound("task")
	}
	if err := s.validateTaskWithinTarget(ctx, meta, &detail.Task); err != nil {
		return nil, err
	}
	return detail, nil
}

func (s *InternalCommandService) executeUpdatePMTask(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.taskService == nil {
		return nil, fmt.Errorf("task service is not configured")
	}
	var req struct {
		TaskID         string   `json:"task_id"`
		Name           *string  `json:"name"`
		Description    *string  `json:"description"`
		TaskType       *string  `json:"task_type"`
		EpicID         *string  `json:"epic_id"`
		SprintID       *string  `json:"sprint_id"`
		OwnerMemberIDs []string `json:"owner_member_ids"`
		Estimate       *int     `json:"estimate"`
		Priority       *string  `json:"priority"`
		Severity       *string  `json:"severity"`
		Deadline       *string  `json:"deadline"`
		Blocked        *bool    `json:"blocked"`
		Blocker        *string  `json:"blocker"`
		LabelIDs       []string `json:"label_ids"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse update task input: %w", err)
	}
	if req.Name == nil && req.Description == nil && req.TaskType == nil && req.EpicID == nil && req.SprintID == nil && req.OwnerMemberIDs == nil && req.Estimate == nil && req.Priority == nil && req.Severity == nil && req.Deadline == nil && req.Blocked == nil && req.Blocker == nil && req.LabelIDs == nil {
		return nil, errCommandInput("at least one editable field is required")
	}
	taskID, err := resolveCommandEntityID(meta, req.TaskID, "task")
	if err != nil {
		return nil, err
	}
	current, err := s.taskService.GetByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if current.Task.WorkspaceID != meta.WorkspaceID {
		return nil, errCommandNotFound("task")
	}
	if err := requireCommandAgentTeam(meta, current.Task.TeamID); err != nil {
		return nil, err
	}
	if err := s.validateTaskWithinTarget(ctx, meta, &current.Task); err != nil {
		return nil, err
	}
	if err := validateCommandParentUpdate(meta, "epic", req.EpicID); err != nil {
		return nil, err
	}
	if err := validateCommandParentUpdate(meta, "sprint", req.SprintID); err != nil {
		return nil, err
	}
	if req.EpicID != nil || req.SprintID != nil {
		if err := s.validateCommandAgentParentScope(ctx, meta, commandDerefString(req.EpicID), commandDerefString(req.SprintID)); err != nil {
			return nil, err
		}
	}
	updateReq := model.UpdateTaskRequest{
		Name:           normalizeOptionalCommandString(req.Name),
		Description:    normalizeTaskDescriptionRichText(req.Description),
		TaskType:       normalizeOptionalCommandString(req.TaskType),
		EpicID:         normalizeClearableCommandString(req.EpicID),
		SprintID:       normalizeClearableCommandString(req.SprintID),
		OwnerMemberIDs: trimOptionalCommandSlice(req.OwnerMemberIDs),
		Estimate:       req.Estimate,
		Priority:       normalizeOptionalCommandString(req.Priority),
		Severity:       normalizeOptionalCommandString(req.Severity),
		Blocked:        req.Blocked,
		Blocker:        normalizeClearableCommandString(req.Blocker),
		BlockerSet:     req.Blocker != nil,
		LabelIDs:       trimOptionalCommandSlice(req.LabelIDs),
	}
	if req.Deadline != nil {
		updateReq.Deadline, err = parseStrictPMCommandDate(*req.Deadline, "deadline", true)
		if err != nil {
			return nil, err
		}
		updateReq.DeadlineSet = true
	}
	updated, err := s.taskService.Update(ctx, taskID, updateReq, fallbackActor(meta))
	if err != nil {
		return nil, err
	}
	return mustJSON(compactCommandTask(updated)), nil
}

func (s *InternalCommandService) executeListTaskChecklist(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.checklistService == nil || s.taskService == nil {
		return nil, fmt.Errorf("checklist service is not configured")
	}
	var req struct {
		TaskID string `json:"task_id"`
		Limit  int    `json:"limit"`
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("parse list checklist input: %w", err)
		}
	}
	task, err := s.resolveWritableCommandTask(ctx, meta, req.TaskID)
	if err != nil {
		return nil, err
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		return nil, errCommandInput("limit must be between 1 and 100")
	}
	items, total, hasMore, err := s.checklistService.ListBounded(ctx, task.ID, meta.WorkspaceID, limit)
	if err != nil {
		return nil, err
	}
	return mustJSON(map[string]any{"task_id": task.ID, "markdown_link": helpinTaskMarkdownLink(task.TaskKey, task.Name, task.ID), "items": items, "total": total, "has_more": hasMore}), nil
}

func (s *InternalCommandService) executeCreateTaskChecklistItem(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.checklistService == nil || s.taskService == nil {
		return nil, fmt.Errorf("checklist service is not configured")
	}
	var req struct {
		TaskID     string  `json:"task_id"`
		Text       string  `json:"text"`
		Position   *int    `json:"position"`
		AssigneeID *string `json:"assignee_id"`
		DueDate    *string `json:"due_date"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse create checklist item input: %w", err)
	}
	task, err := s.resolveWritableCommandTask(ctx, meta, req.TaskID)
	if err != nil {
		return nil, err
	}
	if err := s.validateChecklistAssignee(ctx, meta.WorkspaceID, req.AssigneeID, false); err != nil {
		return nil, err
	}
	var dueDate *time.Time
	if req.DueDate != nil {
		dueDate, err = parseStrictPMCommandDate(*req.DueDate, "due_date", false)
		if err != nil {
			return nil, err
		}
	}
	item, err := s.checklistService.Create(ctx, task.ID, model.CreateChecklistItemRequest{Text: req.Text, Position: req.Position, AssigneeID: normalizeOptionalCommandString(req.AssigneeID), DueDate: dueDate}, meta.WorkspaceID, fallbackActor(meta))
	if err != nil {
		return nil, err
	}
	return mustJSON(compactCommandChecklistItem(item)), nil
}

func (s *InternalCommandService) executeUpdateTaskChecklistItem(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.checklistService == nil || s.taskService == nil {
		return nil, fmt.Errorf("checklist service is not configured")
	}
	var req struct {
		ChecklistItemID string  `json:"checklist_item_id"`
		TaskID          string  `json:"task_id"`
		Text            *string `json:"text"`
		Completed       *bool   `json:"completed"`
		Position        *int    `json:"position"`
		AssigneeID      *string `json:"assignee_id"`
		DueDate         *string `json:"due_date"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse update checklist item input: %w", err)
	}
	req.ChecklistItemID = strings.TrimSpace(req.ChecklistItemID)
	if req.ChecklistItemID == "" {
		return nil, errCommandInput("checklist_item_id is required")
	}
	if req.Text == nil && req.Completed == nil && req.Position == nil && req.AssigneeID == nil && req.DueDate == nil {
		return nil, errCommandInput("at least one editable field is required")
	}
	item, err := s.checklistService.repo.GetByID(ctx, req.ChecklistItemID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, errCommandNotFound("checklist item")
	}
	explicitTaskID := strings.TrimSpace(req.TaskID)
	if explicitTaskID != "" && explicitTaskID != item.TaskID {
		return nil, fmt.Errorf("checklist item does not belong to task_id")
	}
	task, err := s.resolveWritableCommandTask(ctx, meta, item.TaskID)
	if err != nil {
		return nil, err
	}
	if err := s.validateChecklistAssignee(ctx, meta.WorkspaceID, req.AssigneeID, true); err != nil {
		return nil, err
	}
	var dueDate *time.Time
	if req.DueDate != nil {
		dueDate, err = parseStrictPMCommandDate(*req.DueDate, "due_date", true)
		if err != nil {
			return nil, err
		}
	}
	updated, err := s.checklistService.Update(ctx, item.ID, model.UpdateChecklistItemRequest{Text: req.Text, Completed: req.Completed, Position: req.Position, AssigneeID: normalizeClearableCommandString(req.AssigneeID), DueDate: dueDate, DueDateSet: req.DueDate != nil}, meta.WorkspaceID, fallbackActor(meta))
	if err != nil {
		return nil, err
	}
	result := compactCommandChecklistItem(updated)
	result["task_id"] = task.ID
	return mustJSON(result), nil
}

func (s *InternalCommandService) executeAddPMComment(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.commentService == nil {
		return nil, fmt.Errorf("comment service is not configured")
	}
	var req struct {
		EntityType string `json:"entity_type"`
		EntityID   string `json:"entity_id"`
		Content    string `json:"content"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse add PM comment input: %w", err)
	}
	entityType := strings.ToLower(strings.TrimSpace(req.EntityType))
	targetType := normalizeCommandBarTargetType(meta.TargetType)
	if entityType == "" && !isWorkspaceCommandTarget(targetType) {
		entityType = targetType
	}
	if entityType != "task" && entityType != "epic" && entityType != "sprint" && entityType != "objective" {
		return nil, errCommandInput("entity_type must be task, epic, sprint, or objective")
	}
	if err := validatePMCommentTarget(meta, entityType); err != nil {
		return nil, err
	}
	entityID, err := resolveCommandEntityID(meta, req.EntityID, entityType)
	if err != nil {
		return nil, err
	}
	if err := s.validatePMCommentEntity(ctx, meta, entityType, entityID); err != nil {
		return nil, err
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return nil, errCommandInput("content is required")
	}
	if normalized := normalizeTaskDescriptionRichText(&content); normalized != nil {
		content = *normalized
	}
	comment, err := s.commentService.Create(ctx, s.withAgentCommentAttribution(ctx, meta, model.CreateCommentRequest{EntityType: entityType, EntityID: entityID, Body: content}), fallbackActor(meta), meta.WorkspaceID)
	if err != nil {
		return nil, err
	}
	return mustJSON(map[string]any{"entity_type": entityType, "entity_id": entityID, "comment_id": comment.Comment.ID}), nil
}

func (s *InternalCommandService) executeAddTaskComment(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	var req struct {
		TaskID  string `json:"task_id"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse add task comment input: %w", err)
	}
	return s.executeAddPMComment(ctx, meta, mustJSON(map[string]any{"entity_type": "task", "entity_id": req.TaskID, "content": req.Content}))
}

func (s *InternalCommandService) executeUpdatePMTaskState(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.taskService == nil {
		return nil, fmt.Errorf("task service is not configured")
	}
	var req struct {
		TaskID   string `json:"task_id"`
		StateID  string `json:"state_id"`
		Position *int   `json:"position"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse update task state input: %w", err)
	}
	taskID, err := resolveCommandEntityID(meta, req.TaskID, "task")
	if err != nil {
		return nil, err
	}
	detail, err := s.taskService.GetByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if detail.Task.WorkspaceID != meta.WorkspaceID {
		return nil, errCommandNotFound("task")
	}
	if err := s.validateTaskWithinTarget(ctx, meta, &detail.Task); err != nil {
		return nil, err
	}
	stateID := strings.TrimSpace(req.StateID)
	if stateID == "" {
		return nil, errCommandInput("state_id is required")
	}
	updated, err := s.taskService.MoveToState(ctx, taskID, model.MoveTaskRequest{StateID: stateID, Position: req.Position}, fallbackActor(meta))
	if err != nil {
		return nil, err
	}
	return mustJSON(map[string]any{"task_id": updated.Task.ID, "state_id": updated.Task.WorkflowStateID}), nil
}

func (s *InternalCommandService) executeSetPMTaskDependencies(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.taskRepo == nil || s.taskLinkRepo == nil {
		return nil, fmt.Errorf("task dependency repositories are not configured")
	}
	var req struct {
		Dependencies []struct {
			SourceTaskID string `json:"source_task_id"`
			TargetTaskID string `json:"target_task_id"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse dependency input: %w", err)
	}
	if len(req.Dependencies) == 0 || len(req.Dependencies) > 100 {
		return nil, errCommandInput("dependencies must contain between 1 and 100 items")
	}
	type pair struct{ sourceID, targetID string }
	pending := make([]pair, 0, len(req.Dependencies))
	for _, dependency := range req.Dependencies {
		sourceID := strings.TrimSpace(dependency.SourceTaskID)
		targetID := strings.TrimSpace(dependency.TargetTaskID)
		if sourceID == "" || targetID == "" || sourceID == targetID {
			return nil, errCommandInput("source_task_id and target_task_id must be distinct task IDs")
		}
		for _, taskID := range []string{sourceID, targetID} {
			task, err := s.taskRepo.GetRawByID(ctx, taskID)
			if err != nil {
				return nil, err
			}
			if task == nil || task.WorkspaceID != meta.WorkspaceID || requireTeamAccess(ctx, task.TeamID) != nil {
				return nil, &CommandError{Kind: CommandErrorNotFound, Message: "tasks must belong to the current workspace and be accessible"}
			}
			if err := s.validateTaskWithinTarget(ctx, meta, task); err != nil {
				return nil, err
			}
		}
		pending = append(pending, pair{sourceID: sourceID, targetID: targetID})
	}
	existing, err := s.taskLinkRepo.ListByWorkspaceAndType(ctx, meta.WorkspaceID, model.PMTaskLinkTypeBlocks)
	if err != nil {
		return nil, err
	}
	graph := make(map[string][]string, len(existing)+len(pending))
	for _, link := range existing {
		graph[link.SourceTaskID] = append(graph[link.SourceTaskID], link.TargetTaskID)
	}
	for _, dependency := range pending {
		graph[dependency.sourceID] = append(graph[dependency.sourceID], dependency.targetID)
	}
	if taskDependencyGraphHasCycle(graph) {
		return nil, errCommandInput("task dependencies contain a cycle")
	}
	if err := s.taskLinkRepo.WithTransaction(ctx, func(links *repository.PMTaskLinkRepository) error {
		for _, dependency := range pending {
			if err := links.Create(ctx, &model.PMTaskLink{WorkspaceID: meta.WorkspaceID, SourceTaskID: dependency.sourceID, TargetTaskID: dependency.targetID, LinkType: model.PMTaskLinkTypeBlocks, CreatedBy: fallbackActor(meta)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return mustJSON(map[string]any{"dependency_count": len(pending)}), nil
}

func resolveCommandParentAssociation(meta model.InternalCommandContext, explicit, entityType string) (string, error) {
	explicit = strings.TrimSpace(explicit)
	targetType := normalizeCommandBarTargetType(meta.TargetType)
	if targetType != entityType {
		return explicit, nil
	}
	targetID := strings.TrimSpace(meta.TargetID)
	if explicit != "" && explicit != targetID {
		return "", errCommandInput("%s_id conflicts with the current %s target", entityType, entityType)
	}
	return targetID, nil
}

func validateCommandParentUpdate(meta model.InternalCommandContext, entityType string, explicit *string) error {
	if explicit == nil || normalizeCommandBarTargetType(meta.TargetType) != entityType {
		return nil
	}
	if strings.TrimSpace(*explicit) != strings.TrimSpace(meta.TargetID) {
		return errCommandInput("%s_id conflicts with the current %s target", entityType, entityType)
	}
	return nil
}

func validatePMCommentTarget(meta model.InternalCommandContext, entityType string) error {
	targetType := normalizeCommandBarTargetType(meta.TargetType)
	if isWorkspaceCommandTarget(targetType) || entityType == targetType {
		return nil
	}
	if entityType == "task" && (targetType == "epic" || targetType == "sprint") {
		return nil
	}
	return errCommandInput("entity_type conflicts with the current %s target", targetType)
}

// isWorkspaceCommandTarget reports whether a normalized command target is
// workspace-wide. Public MCP and API calls carry no run target at all, which
// is equivalent to a workspace target: nothing narrows the entity choice.
func isWorkspaceCommandTarget(targetType string) bool {
	return targetType == "" || targetType == "workspace"
}

// resolveCommandEntityID defaults an entity ID from a matching run target and
// rejects a conflicting explicit ID for mutating target-aware operations.
func resolveCommandEntityID(meta model.InternalCommandContext, explicit, entityType string) (string, error) {
	explicit = strings.TrimSpace(explicit)
	targetType := normalizeCommandBarTargetType(meta.TargetType)
	if targetType == entityType {
		targetID := strings.TrimSpace(meta.TargetID)
		if explicit != "" && explicit != targetID {
			return "", errCommandInput("%s_id conflicts with the current %s target", entityType, entityType)
		}
		if explicit == "" {
			explicit = targetID
		}
	}
	if explicit == "" {
		return "", errCommandInput("%s_id is required", entityType)
	}
	return explicit, nil
}

func (s *InternalCommandService) resolveWritableCommandTask(ctx context.Context, meta model.InternalCommandContext, explicitTaskID string) (*model.PMTask, error) {
	detail, err := s.readCommandTask(ctx, meta, explicitTaskID)
	if err != nil {
		return nil, err
	}
	return &detail.Task, nil
}

func (s *InternalCommandService) readCommandTask(ctx context.Context, meta model.InternalCommandContext, explicitTaskID string) (*model.TaskDetail, error) {
	if err := s.requireTaskReadAccess(ctx); err != nil {
		return nil, err
	}
	if s.taskService == nil {
		return nil, fmt.Errorf("task service is not configured")
	}
	taskID, err := resolveCommandEntityID(meta, explicitTaskID, "task")
	if err != nil {
		return nil, err
	}
	detail, err := s.taskService.GetByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if detail.Task.WorkspaceID != meta.WorkspaceID {
		return nil, errCommandNotFound("task")
	}
	if err := s.validateTaskWithinTarget(ctx, meta, &detail.Task); err != nil {
		return nil, err
	}
	return detail, nil
}

func (s *InternalCommandService) validateTaskWithinTarget(_ context.Context, meta model.InternalCommandContext, task *model.PMTask) error {
	if task == nil {
		return errCommandNotFound("task")
	}
	if err := requireCommandAgentTeam(meta, task.TeamID); err != nil {
		return err
	}
	switch normalizeCommandBarTargetType(meta.TargetType) {
	case "task":
		if task.ID != strings.TrimSpace(meta.TargetID) {
			return errCommandInput("task does not belong to the current task target")
		}
	case "epic":
		if task.EpicID == nil || strings.TrimSpace(*task.EpicID) != strings.TrimSpace(meta.TargetID) {
			return errCommandInput("task does not belong to the current epic target")
		}
	case "sprint":
		if task.SprintID == nil || strings.TrimSpace(*task.SprintID) != strings.TrimSpace(meta.TargetID) {
			return errCommandInput("task does not belong to the current sprint target")
		}
	}
	return nil
}

func (s *InternalCommandService) validateCommandAgentParentScope(ctx context.Context, meta model.InternalCommandContext, epicID, sprintID string) error {
	if epicID != "" && s.epicService != nil {
		e, err := s.epicService.GetByID(ctx, epicID)
		if err != nil || e == nil || e.Epic.WorkspaceID != meta.WorkspaceID {
			return errCommandNotFound("epic")
		}
		if err := requireCommandAgentTeam(meta, e.Epic.TeamID); err != nil {
			return err
		}
	}
	if sprintID != "" && s.sprintService != nil {
		s, err := s.sprintService.GetByID(ctx, sprintID)
		if err != nil || s == nil || s.Sprint.WorkspaceID != meta.WorkspaceID {
			return errCommandNotFound("sprint")
		}
		if err := requireCommandAgentTeam(meta, s.Sprint.TeamID); err != nil {
			return err
		}
	}
	return nil
}

func compactCommandTask(detail *model.TaskDetail) map[string]any {
	if detail == nil {
		return map[string]any{}
	}
	task := detail.Task
	stateName := ""
	stateType := ""
	if detail.State != nil {
		stateName = detail.State.Name
		stateType = detail.State.StateType
	}
	owners := make([]map[string]any, 0, len(detail.Owners))
	for _, owner := range detail.Owners {
		owners = append(owners, map[string]any{
			"user_id": owner.ID,
			"name":    owner.FullName,
		})
	}
	labels := make([]map[string]any, 0, len(detail.Labels))
	for _, label := range detail.Labels {
		labels = append(labels, map[string]any{
			"label_id": label.ID,
			"name":     label.Name,
			"color":    label.Color,
			"team_id":  label.TeamID,
		})
	}
	return map[string]any{
		"task_id":          task.ID,
		"markdown_link":    helpinTaskMarkdownLink(task.TaskKey, task.Name, task.ID),
		"display_id":       task.DisplayID,
		"task_key":         task.TaskKey,
		"workspace_id":     task.WorkspaceID,
		"name":             task.Name,
		"description":      task.Description,
		"task_type":        task.TaskType,
		"team_id":          task.TeamID,
		"workflow_id":      task.WorkflowID,
		"state_id":         task.WorkflowStateID,
		"state_name":       stateName,
		"state_type":       stateType,
		"epic_id":          task.EpicID,
		"epic_name":        detail.EpicName,
		"sprint_id":        task.SprintID,
		"sprint_name":      detail.SprintName,
		"owner_member_ids": task.OwnerMemberIDs,
		"owners":           owners,
		"labels":           labels,
		"estimate":         task.Estimate,
		"priority":         task.Priority,
		"severity":         task.Severity,
		"deadline":         task.Deadline,
		"blocked":          task.Blocked,
		"blocker":          task.Blocker,
		"completed":        task.Completed,
		"blocked_by_count": task.BlockedByCount,
		"blocking_count":   task.BlockingCount,
		"blocked_by_tasks": task.BlockedByTasks,
		"blocking_tasks":   task.BlockingTasks,
		"updated_at":       task.UpdatedAt,
	}
}

func compactCommandChecklistItem(item *model.PMChecklistItem) map[string]any {
	if item == nil {
		return map[string]any{}
	}
	return map[string]any{
		"checklist_item_id": item.ID,
		"task_id":           item.TaskID,
		"text":              item.Text,
		"completed":         item.Completed,
		"position":          item.Position,
		"assignee_id":       item.AssigneeID,
		"due_date":          item.DueDate,
		"created_at":        item.CreatedAt,
		"updated_at":        item.UpdatedAt,
	}
}

func parseStrictPMCommandDate(value, field string, allowEmpty bool) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" && allowEmpty {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return nil, errCommandInput("%s must be YYYY-MM-DD", field)
	}
	return &parsed, nil
}

func normalizeOptionalCommandString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func normalizeClearableCommandString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

func trimOptionalCommandSlice(values []string) []string {
	if values == nil {
		return nil
	}
	trimmed := commandTrimStringSlice(values)
	if trimmed == nil {
		return []string{}
	}
	return trimmed
}

func (s *InternalCommandService) validateChecklistAssignee(ctx context.Context, workspaceID string, assigneeID *string, allowEmpty bool) error {
	if assigneeID == nil {
		return nil
	}
	assignee := strings.TrimSpace(*assigneeID)
	if assignee == "" && allowEmpty {
		return nil
	}
	if assignee == "" {
		return errCommandInput("assignee_id must not be empty")
	}
	if s.workspaceRepo == nil {
		return fmt.Errorf("workspace repository is not configured")
	}
	membership, err := s.workspaceRepo.GetMembership(ctx, workspaceID, assignee)
	if err != nil {
		return err
	}
	if membership == nil {
		return errCommandInput("assignee_id does not belong to the current workspace")
	}
	return nil
}

func (s *InternalCommandService) validatePMCommentEntity(ctx context.Context, meta model.InternalCommandContext, entityType, entityID string) error {
	switch entityType {
	case "task":
		if s.taskService == nil {
			return fmt.Errorf("task service is not configured")
		}
		detail, err := s.taskService.GetByID(ctx, entityID)
		if err != nil || detail.Task.WorkspaceID != meta.WorkspaceID {
			return errCommandNotFound("task")
		}
		return s.validateTaskWithinTarget(ctx, meta, &detail.Task)
	case "epic":
		if s.epicService == nil {
			return fmt.Errorf("epic service is not configured")
		}
		epic, err := s.epicService.GetByID(ctx, entityID)
		if err != nil || epic.Epic.WorkspaceID != meta.WorkspaceID {
			return errCommandNotFound("epic")
		}
		if err := requireCommandAgentTeam(meta, epic.Epic.TeamID); err != nil {
			return err
		}
	case "sprint":
		if s.sprintService == nil {
			return fmt.Errorf("sprint service is not configured")
		}
		sprint, err := s.sprintService.GetByID(ctx, entityID)
		if err != nil || sprint.Sprint.WorkspaceID != meta.WorkspaceID {
			return errCommandNotFound("sprint")
		}
		if err := requireCommandAgentTeam(meta, sprint.Sprint.TeamID); err != nil {
			return err
		}
	case "objective":
		if s.objectiveService == nil {
			return fmt.Errorf("objective service is not configured")
		}
		objective, err := s.objectiveService.GetByID(ctx, entityID, meta.WorkspaceID)
		if err != nil {
			return errCommandNotFound("objective")
		}
		if err := requireCommandAgentTeams(meta, objective.Teams); err != nil {
			return err
		}
	}
	return nil
}
