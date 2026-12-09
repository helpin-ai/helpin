package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Board grid columns.
const (
	BoardGridColumnsState     = "state"
	BoardGridColumnsStateType = "state_type"
)

// Board grid swimlane fields.
const (
	BoardGridGroupOwner    = "owner"
	BoardGridGroupTaskType = "task_type"
	BoardGridGroupPriority = "priority"
	BoardGridGroupSeverity = "severity"
	BoardGridGroupEpic     = "epic"
	BoardGridGroupSprint   = "sprint"
)

// SQL expressions per allowed value. Only these constants reach the query text.
var (
	_boardGridColumnExprs = map[string]string{
		BoardGridColumnsState:     "CAST(pm_tasks.workflow_state_id AS TEXT)",
		BoardGridColumnsStateType: "ws.state_type",
	}
	_boardGridGroupExprs = map[string]string{
		BoardGridGroupOwner:    "COALESCE(CAST(wm.id AS TEXT), '')",
		BoardGridGroupTaskType: "pm_tasks.task_type",
		BoardGridGroupPriority: "pm_tasks.priority",
		BoardGridGroupSeverity: "pm_tasks.severity",
		BoardGridGroupEpic:     "COALESCE(CAST(pm_tasks.epic_id AS TEXT), '')",
		BoardGridGroupSprint:   "COALESCE(CAST(pm_tasks.sprint_id AS TEXT), '')",
	}
)

// ValidBoardGridColumns reports whether columns is a supported board grid column mode.
func ValidBoardGridColumns(columns string) bool {
	_, ok := _boardGridColumnExprs[columns]
	return ok
}

// ValidBoardGridGroup reports whether groupBy is a supported board grid swimlane field.
func ValidBoardGridGroup(groupBy string) bool {
	_, ok := _boardGridGroupExprs[groupBy]
	return ok
}

// BoardGridQuery selects the tasks of one workflow laid out by columns and swimlanes.
type BoardGridQuery struct {
	WorkspaceID string
	WorkflowID  string
	Columns     string
	GroupBy     string
	Filters     model.PMTaskFilters
}

type boardGridRankRow struct {
	TaskID    string `gorm:"column:task_id"`
	LaneKey   string `gorm:"column:lane_key"`
	ColumnKey string `gorm:"column:column_key"`
}

type boardGridAggregateRow struct {
	LaneKey    string `gorm:"column:lane_key"`
	ColumnKey  string `gorm:"column:column_key"`
	TaskCount  int    `gorm:"column:task_count"`
	PointTotal int    `gorm:"column:point_total"`
}

// ListBoardGrid returns every non-empty (swimlane, column) cell with its totals and
// first perCell tasks. A multi-owner task appears in each owner's swimlane.
func (r *PMTaskRepository) ListBoardGrid(ctx context.Context, q BoardGridQuery, perCell int) ([]model.TaskBoardGridCell, error) {
	base, laneExpr, columnExpr, err := r.boardGridBase(ctx, q)
	if err != nil || base == nil {
		return []model.TaskBoardGridCell{}, err
	}

	var aggregates []boardGridAggregateRow
	if err := base.Session(&gorm.Session{}).
		Select(fmt.Sprintf("%s AS lane_key, %s AS column_key, COUNT(DISTINCT pm_tasks.id) AS task_count, COALESCE(SUM(pm_tasks.estimate), 0) AS point_total", laneExpr, columnExpr)).
		Group(laneExpr + ", " + columnExpr).
		Scan(&aggregates).Error; err != nil {
		return nil, fmt.Errorf("list board grid aggregates: %w", err)
	}
	if len(aggregates) == 0 {
		return []model.TaskBoardGridCell{}, nil
	}

	ranked, err := r.boardGridRankedTaskIDs(ctx, base, laneExpr, columnExpr, 0, perCell)
	if err != nil {
		return nil, err
	}
	tasksByID, err := r.boardGridTasks(ctx, ranked, q.Filters)
	if err != nil {
		return nil, err
	}

	cells := make([]model.TaskBoardGridCell, 0, len(aggregates))
	index := make(map[[2]string]int, len(aggregates))
	for _, agg := range aggregates {
		index[[2]string{agg.LaneKey, agg.ColumnKey}] = len(cells)
		cells = append(cells, model.TaskBoardGridCell{
			Group:      agg.LaneKey,
			Column:     agg.ColumnKey,
			Tasks:      []model.BoardTask{},
			TaskCount:  agg.TaskCount,
			PointTotal: agg.PointTotal,
		})
	}
	for _, row := range ranked {
		i, ok := index[[2]string{row.LaneKey, row.ColumnKey}]
		task, found := tasksByID[row.TaskID]
		if !ok || !found {
			continue
		}
		cells[i].Tasks = append(cells[i].Tasks, task)
	}
	for i := range cells {
		cells[i].HasMore = cells[i].TaskCount > len(cells[i].Tasks)
	}
	return cells, nil
}

// ListBoardGridCell returns one page of a single (swimlane, column) cell and the cell's total.
func (r *PMTaskRepository) ListBoardGridCell(ctx context.Context, q BoardGridQuery, group, column string, offset, limit int) ([]model.BoardTask, int, error) {
	base, laneExpr, columnExpr, err := r.boardGridBase(ctx, q)
	if err != nil || base == nil {
		return []model.BoardTask{}, 0, err
	}
	base = base.Where(laneExpr+" = ? AND "+columnExpr+" = ?", group, column)

	var total int64
	if err := base.Session(&gorm.Session{}).Distinct("pm_tasks.id").Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count board grid cell: %w", err)
	}
	ranked, err := r.boardGridRankedTaskIDs(ctx, base, laneExpr, columnExpr, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	tasksByID, err := r.boardGridTasks(ctx, ranked, q.Filters)
	if err != nil {
		return nil, 0, err
	}
	tasks := make([]model.BoardTask, 0, len(ranked))
	for _, row := range ranked {
		if task, ok := tasksByID[row.TaskID]; ok {
			tasks = append(tasks, task)
		}
	}
	return tasks, int(total), nil
}

// boardGridBase builds the filtered task query shared by the grid queries. It returns a nil
// query when the workflow has no states.
func (r *PMTaskRepository) boardGridBase(ctx context.Context, q BoardGridQuery) (*gorm.DB, string, string, error) {
	laneExpr, okLane := _boardGridGroupExprs[q.GroupBy]
	columnExpr, okColumn := _boardGridColumnExprs[q.Columns]
	if !okLane || !okColumn {
		return nil, "", "", fmt.Errorf("unsupported board grid layout %q by %q", q.Columns, q.GroupBy)
	}

	var stateIDs []string
	if err := r.db.WithContext(ctx).
		Model(&model.PMWorkflowState{}).
		Where("workflow_id = ?", q.WorkflowID).
		Pluck("id", &stateIDs).Error; err != nil {
		return nil, "", "", fmt.Errorf("list workflow states: %w", err)
	}
	if len(stateIDs) == 0 {
		return nil, laneExpr, columnExpr, nil
	}

	base := r.db.WithContext(ctx).
		Model(&model.PMTask{}).
		Joins("JOIN pm_workflow_states ws ON ws.id = pm_tasks.workflow_state_id").
		Where("pm_tasks.workspace_id = ? AND pm_tasks.workflow_state_id IN ?", q.WorkspaceID, stateIDs)
	if q.GroupBy == BoardGridGroupOwner {
		// One row per owning member, plus one row for tasks without owners. Owners who
		// left the workspace have no member row, so their tasks stay out of the grid,
		// as on the members board.
		base = base.
			Joins("LEFT JOIN pm_task_owners po ON po.task_id = pm_tasks.id").
			Joins("LEFT JOIN workspace_members wm ON wm.user_id = po.user_id AND wm.workspace_id = pm_tasks.workspace_id").
			Where("wm.id IS NOT NULL OR po.task_id IS NULL")
	}
	return r.applyBoardFilters(base, q.Filters), laneExpr, columnExpr, nil
}

// boardGridRankedTaskIDs returns task ids ranked within each cell by board order,
// keeping ranks offset+1 through offset+limit.
func (r *PMTaskRepository) boardGridRankedTaskIDs(ctx context.Context, base *gorm.DB, laneExpr, columnExpr string, offset, limit int) ([]boardGridRankRow, error) {
	ranking := base.Session(&gorm.Session{}).Select(fmt.Sprintf(
		"pm_tasks.id AS task_id, %s AS lane_key, %s AS column_key, ROW_NUMBER() OVER (PARTITION BY %s, %s ORDER BY %s) AS rank_in_cell",
		laneExpr, columnExpr, laneExpr, columnExpr, memberBoardTaskOrderClause(),
	))
	var rows []boardGridRankRow
	if err := r.db.WithContext(ctx).
		Table("(?) AS ranked", ranking).
		Select("task_id, lane_key, column_key").
		Where("rank_in_cell > ? AND rank_in_cell <= ?", offset, offset+limit).
		Order("lane_key, column_key, rank_in_cell").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("rank board grid tasks: %w", err)
	}
	return rows, nil
}

// boardGridTasks loads and enriches the ranked tasks once, even when a task sits in several cells.
func (r *PMTaskRepository) boardGridTasks(ctx context.Context, ranked []boardGridRankRow, filters model.PMTaskFilters) (map[string]model.BoardTask, error) {
	if len(ranked) == 0 {
		return map[string]model.BoardTask{}, nil
	}
	ids := make([]string, 0, len(ranked))
	seen := make(map[string]struct{}, len(ranked))
	for _, row := range ranked {
		if _, ok := seen[row.TaskID]; ok {
			continue
		}
		seen[row.TaskID] = struct{}{}
		ids = append(ids, row.TaskID)
	}
	var tasks []model.PMTask
	if err := taskSummaryQuery(r.db.WithContext(ctx).Model(&model.PMTask{})).
		Where("id IN ?", ids).
		Find(&tasks).Error; err != nil {
		return nil, fmt.Errorf("load board grid tasks: %w", err)
	}
	enriched := r.collectAndEnrich(ctx, tasks, taskEnrichOptions{
		includeContacts:  filters.IncludeContacts,
		includeCompanies: filters.IncludeCompanies,
		includeDeals:     filters.IncludeDeals,
		includeSupport:   filters.IncludeSupport,
	})
	byID := make(map[string]model.BoardTask, len(enriched))
	for _, task := range enriched {
		byID[task.ID] = task
	}
	return byID, nil
}
