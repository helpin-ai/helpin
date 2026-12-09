package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// PMTaskHandler handles PM task HTTP endpoints.
type PMTaskHandler struct {
	taskService *service.PMTaskService
}

// NewPMTaskHandler creates a new PMTaskHandler.
func NewPMTaskHandler(taskService *service.PMTaskService) *PMTaskHandler {
	return &PMTaskHandler{taskService: taskService}
}

// List handles GET /api/pm/tasks.
func (h *PMTaskHandler) List(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	filters, err := taskListFilters(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pagination := queryPagination(r)

	tasks, total, err := h.taskService.ListSummary(r.Context(), workspaceID, filters, pagination)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tasks == nil {
		tasks = []model.BoardTask{}
	}

	totalPages := 0
	if pagination.PerPage > 0 {
		totalPages = int((total + int64(pagination.PerPage) - 1) / int64(pagination.PerPage))
	}
	writeJSON(w, http.StatusOK, model.PaginatedResponse{
		Data:       tasks,
		Total:      int(total),
		Page:       pagination.Page,
		PerPage:    pagination.PerPage,
		TotalPages: totalPages,
	})
}

func taskListFilters(r *http.Request) (model.PMTaskFilters, error) {
	archived, err := queryBoolPtr(r, "archived")
	if err != nil {
		return model.PMTaskFilters{}, err
	}
	stateType := queryStringPtr(r, "state_type")
	if stateType != nil {
		for _, value := range strings.Split(*stateType, ",") {
			switch strings.TrimSpace(value) {
			case model.PMStateTypeBacklog, model.PMStateTypeUnstarted, model.PMStateTypeStarted, model.PMStateTypeDone:
			default:
				return model.PMTaskFilters{}, errors.New("invalid state_type query param")
			}
		}
	}
	return model.PMTaskFilters{
		Search:                queryStringPtr(r, "search"),
		TeamID:                queryStringPtr(r, "team_id"),
		EpicID:                queryStringPtr(r, "epic_id"),
		SprintID:              queryStringPtr(r, "sprint_id"),
		ContactID:             queryStringPtr(r, "contact_id"),
		CompanyID:             queryStringPtr(r, "company_id"),
		CompanyRollupID:       queryStringPtr(r, "company_rollup_id"),
		DealID:                queryStringPtr(r, "deal_id"),
		SupportConversationID: queryStringPtr(r, "support_conversation_id"),
		IncludeContacts:       r.URL.Query().Get("include_contacts") == "true",
		IncludeCompanies:      r.URL.Query().Get("include_companies") == "true",
		IncludeDeals:          r.URL.Query().Get("include_deals") == "true",
		IncludeSupport:        r.URL.Query().Get("include_support") == "true",
		WorkflowID:            queryStringPtr(r, "workflow_id"),
		WorkflowStateID:       queryStringPtr(r, "state_id"),
		StateType:             stateType,
		TaskType:              queryStringPtr(r, "task_type"),
		OwnerMemberIDs:        queryStringValues(r, "owner_member_ids"),
		RequesterID:           queryStringPtr(r, "requester_id"),
		RequesterMemberID:     queryStringPtr(r, "requester_member_id"),
		LabelID:               queryStringPtr(r, "label_id"),
		Priority:              queryStringPtr(r, "priority"),
		Severity:              queryStringPtr(r, "severity"),
		Blocked:               queryStringPtr(r, "blocked"),
		Blocking:              queryStringPtr(r, "blocking"),
		Archived:              archived,
	}, nil
}

// ListBoard handles GET /api/pm/tasks/board?workflow_id=...&team_id=...&per_state_limit=...
func (h *PMTaskHandler) ListBoard(w http.ResponseWriter, r *http.Request) {
	workflowID := r.URL.Query().Get("workflow_id")
	if workflowID == "" {
		writeError(w, http.StatusBadRequest, "workflow_id is required")
		return
	}
	filters := boardFilters(r)
	perStateLimit := queryInt(r, "per_state_limit", 0)
	columns, err := h.taskService.ListByWorkflowState(r.Context(), workflowID, filters, perStateLimit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if columns == nil {
		columns = []model.TaskStateColumn{}
	}
	writeJSON(w, http.StatusOK, columns)
}

// ListBoardColumn handles GET /api/pm/tasks/board/column?state_id=...&offset=...&limit=...
func (h *PMTaskHandler) ListBoardColumn(w http.ResponseWriter, r *http.Request) {
	stateID := r.URL.Query().Get("state_id")
	if stateID == "" {
		writeError(w, http.StatusBadRequest, "state_id is required")
		return
	}
	filters := boardFilters(r)
	offset := queryInt(r, "offset", 0)
	limit := queryInt(r, "limit", 50)
	tasks, taskGroups, total, err := h.taskService.ListColumnTasks(r.Context(), stateID, filters, offset, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tasks == nil {
		tasks = []model.BoardTask{}
	}
	if taskGroups == nil {
		taskGroups = []model.TaskGroup{}
	}
	writeJSON(w, http.StatusOK, model.ColumnTasksResponse{
		Tasks:      tasks,
		TaskGroups: taskGroups,
		Total:      total,
	})
}

// ListBoardGrid handles GET /api/pm/tasks/board/grid?workflow_id=...&columns=state|state_type&group_by=...
func (h *PMTaskHandler) ListBoardGrid(w http.ResponseWriter, r *http.Request) {
	q, ok := boardGridQuery(w, r)
	if !ok {
		return
	}
	cells, err := h.taskService.ListBoardGrid(r.Context(), q, queryInt(r, "per_cell", 10))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cells == nil {
		cells = []model.TaskBoardGridCell{}
	}
	writeJSON(w, http.StatusOK, cells)
}

// ListBoardGridCell handles GET /api/pm/tasks/board/grid/cell?...&group=...&column=...&offset=...&limit=...
func (h *PMTaskHandler) ListBoardGridCell(w http.ResponseWriter, r *http.Request) {
	q, ok := boardGridQuery(w, r)
	if !ok {
		return
	}
	column := r.URL.Query().Get("column")
	if column == "" {
		writeError(w, http.StatusBadRequest, "column is required")
		return
	}
	tasks, total, err := h.taskService.ListBoardGridCell(r.Context(), q, r.URL.Query().Get("group"), column,
		queryInt(r, "offset", 0), queryInt(r, "limit", 50))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tasks == nil {
		tasks = []model.BoardTask{}
	}
	writeJSON(w, http.StatusOK, model.ColumnTasksResponse{Tasks: tasks, Total: total})
}

// boardGridQuery reads and validates the layout shared by the board grid endpoints.
func boardGridQuery(w http.ResponseWriter, r *http.Request) (repository.BoardGridQuery, bool) {
	q := repository.BoardGridQuery{
		WorkspaceID: getWorkspaceID(r),
		WorkflowID:  r.URL.Query().Get("workflow_id"),
		Columns:     r.URL.Query().Get("columns"),
		GroupBy:     r.URL.Query().Get("group_by"),
		Filters:     boardFilters(r),
	}
	switch {
	case q.WorkspaceID == "":
		writeError(w, http.StatusBadRequest, "workspace_id is required")
	case q.WorkflowID == "":
		writeError(w, http.StatusBadRequest, "workflow_id is required")
	case !repository.ValidBoardGridColumns(q.Columns):
		writeError(w, http.StatusBadRequest, "columns must be state or state_type")
	case !repository.ValidBoardGridGroup(q.GroupBy):
		writeError(w, http.StatusBadRequest, "group_by must be owner, task_type, priority, severity, epic or sprint")
	default:
		return q, true
	}
	return q, false
}

func boardFilters(r *http.Request) model.PMTaskFilters {
	archived, _ := queryBoolPtr(r, "archived")
	return model.PMTaskFilters{
		TeamID:                queryStringPtr(r, "team_id"),
		Priority:              queryStringPtr(r, "priority"),
		Severity:              queryStringPtr(r, "severity"),
		TaskType:              queryStringPtr(r, "task_type"),
		EpicID:                queryStringPtr(r, "epic_id"),
		SprintID:              queryStringPtr(r, "sprint_id"),
		ContactID:             queryStringPtr(r, "contact_id"),
		CompanyID:             queryStringPtr(r, "company_id"),
		CompanyRollupID:       queryStringPtr(r, "company_rollup_id"),
		DealID:                queryStringPtr(r, "deal_id"),
		SupportConversationID: queryStringPtr(r, "support_conversation_id"),
		StateType:             queryStringPtr(r, "state_type"),
		IncludeContacts:       r.URL.Query().Get("include_contacts") == "true",
		IncludeCompanies:      r.URL.Query().Get("include_companies") == "true",
		IncludeDeals:          r.URL.Query().Get("include_deals") == "true",
		IncludeSupport:        r.URL.Query().Get("include_support") == "true",
		LabelID:               queryStringPtr(r, "label_id"),
		OwnerMemberIDs:        queryStringValues(r, "owner_member_ids"),
		RequesterID:           queryStringPtr(r, "requester_id"),
		RequesterMemberID:     queryStringPtr(r, "requester_member_id"),
		Blocked:               queryStringPtr(r, "blocked"),
		Blocking:              queryStringPtr(r, "blocking"),
		UpdatedAfter:          queryStringPtr(r, "updated_after"),
		Archived:              archived,
	}
}

// CountByState handles GET /api/pm/tasks/counts?workflow_id=...
func (h *PMTaskHandler) CountByState(w http.ResponseWriter, r *http.Request) {
	workflowID := r.URL.Query().Get("workflow_id")
	if workflowID == "" {
		writeError(w, http.StatusBadRequest, "workflow_id is required")
		return
	}
	counts, err := h.taskService.CountByState(r.Context(), workflowID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if counts == nil {
		counts = []model.TaskStateCount{}
	}
	writeJSON(w, http.StatusOK, counts)
}

// Create handles POST /api/pm/tasks.
func (h *PMTaskHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req model.CreateTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = getWorkspaceID(r)
	}
	task, err := h.taskService.CreateWithAgentRun(r.Context(), req, userID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

// Seed handles POST /api/pm/tasks/seed.
func (h *PMTaskHandler) Seed(w http.ResponseWriter, r *http.Request) {
	var req model.SeedPMTasksRequest
	if err := decodeJSON(r, &req); err != nil && r.ContentLength > 0 {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = getWorkspaceID(r)
	}
	result, err := h.taskService.Seed(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

// Get handles GET /api/pm/tasks/{id}.
func (h *PMTaskHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	task, err := h.taskService.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// GetByDisplayID handles GET /api/pm/tasks/display/{displayID}.
func (h *PMTaskHandler) GetByDisplayID(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	rawDisplayID := chi.URLParam(r, "displayID")
	displayID, err := strconv.Atoi(rawDisplayID)
	if err != nil || displayID <= 0 {
		writeError(w, http.StatusBadRequest, "displayID must be a positive integer")
		return
	}
	task, err := h.taskService.GetByDisplayID(r.Context(), workspaceID, displayID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// Update handles PUT /api/pm/tasks/{id}.
func (h *PMTaskHandler) Update(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	var req model.UpdateTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	task, err := h.taskService.Update(r.Context(), id, req, userID)
	if err != nil {
		writeError(w, pmTaskUpdateErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// SaveAsTemplate handles POST /api/pm/tasks/{id}/save-as-template.
func (h *PMTaskHandler) SaveAsTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req model.SaveTaskAsTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	tmpl, err := h.taskService.SaveAsTemplate(r.Context(), id, req)
	if err != nil {
		writeError(w, pmTaskUpdateErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, tmpl)
}

// Duplicate handles POST /api/pm/tasks/{id}/duplicate.
func (h *PMTaskHandler) Duplicate(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	task, err := h.taskService.Duplicate(r.Context(), id, userID)
	if err != nil {
		writeError(w, pmTaskUpdateErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func pmTaskUpdateErrorStatus(err error) int {
	var forbidden *model.ErrForbidden
	if errors.As(err, &forbidden) {
		return http.StatusForbidden
	}
	return http.StatusBadRequest
}

// Delete handles DELETE /api/pm/tasks/{id}.
func (h *PMTaskHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.taskService.Delete(r.Context(), id, userID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "task archived"})
}

// Move handles PUT /api/pm/tasks/{id}/move.
func (h *PMTaskHandler) Move(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	var req model.MoveTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	slog.InfoContext(r.Context(), "[pm-dnd] handler move request",
		"trace_id", req.DebugTraceID,
		"task_id", id,
		"actor_id", userID,
		"state_id", req.StateID,
		"position", req.Position,
	)
	task, err := h.taskService.MoveToState(r.Context(), id, req, userID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// Reorder handles PUT /api/pm/tasks/{id}/reorder.
func (h *PMTaskHandler) Reorder(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	var req model.ReorderTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	slog.InfoContext(r.Context(), "[pm-dnd] handler reorder request",
		"trace_id", req.DebugTraceID,
		"task_id", id,
		"actor_id", userID,
		"position", req.Position,
	)
	if err := h.taskService.Reorder(r.Context(), id, req, userID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "task reordered"})
}

// AddOwner handles POST /api/pm/tasks/{id}/owners.
func (h *PMTaskHandler) AddOwner(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	var req model.TaskUserLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.taskService.AddOwner(r.Context(), id, req.UserID, userID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, model.MessageResponse{Message: "owner added"})
}

// RemoveOwner handles DELETE /api/pm/tasks/{id}/owners/{userId}.
func (h *PMTaskHandler) RemoveOwner(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	userID := chi.URLParam(r, "userId")
	if err := h.taskService.RemoveOwner(r.Context(), id, userID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "owner removed"})
}

// AddFollower handles POST /api/pm/tasks/{id}/followers.
func (h *PMTaskHandler) AddFollower(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	var req model.TaskUserLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.taskService.AddFollower(r.Context(), id, req.UserID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, model.MessageResponse{Message: "follower added"})
}

// RemoveFollower handles DELETE /api/pm/tasks/{id}/followers.
func (h *PMTaskHandler) RemoveFollower(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		userID = actorID
	}
	if err := h.taskService.RemoveFollower(r.Context(), id, userID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "follower removed"})
}

// AddLabel handles POST /api/pm/tasks/{id}/labels.
func (h *PMTaskHandler) AddLabel(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	var req model.TaskLabelLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.taskService.AddLabel(r.Context(), id, req.LabelID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, model.MessageResponse{Message: "label added"})
}

// RemoveLabel handles DELETE /api/pm/tasks/{id}/labels/{labelId}.
func (h *PMTaskHandler) RemoveLabel(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")
	labelID := chi.URLParam(r, "labelId")
	if err := h.taskService.RemoveLabel(r.Context(), id, labelID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "label removed"})
}

// ListActivity handles GET /api/pm/tasks/{id}/activity.
func (h *PMTaskHandler) ListActivity(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	pagination := queryPagination(r)
	entries, total, err := h.taskService.ListActivity(r.Context(), id, pagination)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if entries == nil {
		entries = []model.ActivityLogEntry{}
	}
	totalPages := 0
	if pagination.PerPage > 0 {
		totalPages = int((total + int64(pagination.PerPage) - 1) / int64(pagination.PerPage))
	}
	writeJSON(w, http.StatusOK, model.PaginatedResponse{
		Data:       entries,
		Total:      int(total),
		Page:       pagination.Page,
		PerPage:    pagination.PerPage,
		TotalPages: totalPages,
	})
}
