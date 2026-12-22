import { create } from 'zustand';
import { shallow } from 'zustand/shallow';
import type {
  ColumnTasksResponse,
  CreateTaskRequest,
  PMView,
  Task,
  TaskGroup,
  TaskBoardGridCell,
  TaskStateColumn,
  StateType,
  WorkflowWithStates,
  Priority,
  Severity,
  TaskType,
  UpdateTaskRequest,
} from '@/lib/pmTypes';
import { pmWorkflowService } from '@/lib/services/pmWorkflowService';
import { pmTaskService } from '@/lib/services/pmTaskService';
import { pmViewService } from '@/lib/services/pmViewService';
import { getDefaultViews, isDefaultView } from '@/lib/pmDefaultViews';
import { createDebouncedBoardFetchScheduler } from './pmBoardFetchScheduler';
import { createPMDnDTraceID } from '@/lib/pmDnDDebug';

export type BoardFilters = Record<string, string | undefined>;

/** Default number of tasks loaded per column on initial board fetch. */
const PER_STATE_LIMIT = 25;

/** Debounce window for board filter fetches. */
const FILTER_FETCH_DEBOUNCE_MS = 250;

/** Number of additional tasks fetched when a column nears the bottom. */
const COLUMN_PAGE_SIZE = 50;

interface MovePayload {
  workspaceId: string;
  taskId: string;
  fromStateId: string;
  toStateId: string;
  toIndex: number;
  debugTraceID?: string;
}

/** Tasks shown per swimlane cell before "Show more". */
const GRID_PER_CELL = 10;

/** Board swimlane layout: columns by state or state category, rows by one task field. */
export interface BoardGridLayout {
  columns: 'state' | 'state_type';
  groupBy: 'owner' | 'task_type' | 'priority' | 'severity' | 'epic' | 'sprint';
}

interface GridMovePayload {
  workspaceId: string;
  taskId: string;
  fromGroup: string;
  toGroup: string;
  toStateId: string;
}

export const gridCellKey = (group: string, column: string) => `${group}|${column}`;

export function findGridTask(cells: TaskBoardGridCell[], group: string, taskId: string) {
  for (const cell of cells) {
    if (cell.group !== group) continue;
    const task = cell.tasks.find((candidate) => candidate.id === taskId);
    if (task) return task;
  }
}

/** The task update for dropping a card in another swimlane. Member lanes swap only that member. */
export function gridLaneUpdate(task: Task, groupBy: BoardGridLayout['groupBy'], fromGroup: string, toGroup: string): UpdateTaskRequest {
  if (fromGroup === toGroup) return {};
  switch (groupBy) {
    case 'owner': {
      const owners = (task.owner_member_ids ?? []).filter((id) => id !== fromGroup);
      return { owner_member_ids: toGroup && !owners.includes(toGroup) ? [...owners, toGroup] : owners };
    }
    case 'priority':
      return { priority: toGroup as Priority };
    case 'severity':
      return { severity: toGroup as Severity };
    case 'task_type':
      return { task_type: toGroup as TaskType };
    case 'epic':
      return { epic_id: toGroup };
    case 'sprint':
      return { sprint_id: toGroup };
  }
}

interface PMBoardState {
  workspaceId: string | null;
  workflows: WorkflowWithStates[];
  workflow: WorkflowWithStates | null;
  columns: TaskStateColumn[];
  loading: boolean;
  error: string | null;
  teamId: string | null;
  filters: BoardFilters;

  /** Map of state IDs currently loading more tasks. */
  columnLoading: Record<string, boolean>;

  // Swimlane board state
  gridLayout: BoardGridLayout | null;
  gridCells: TaskBoardGridCell[];
  gridLoading: boolean;
  gridCellLoading: Record<string, boolean>;

  // View state
  views: PMView[];
  activeViewId: string | null;
  savedViewFilters: BoardFilters;

  loadBoard: (workspaceId: string, teamId: string, workflows: WorkflowWithStates[], initialFilters?: BoardFilters) => Promise<void>;
  setFilters: (filters: BoardFilters) => Promise<void>;
  refreshBoard: () => Promise<void>;
  createTask: (payload: CreateTaskRequest) => Promise<Task | null>;
  moveTask: (payload: MovePayload) => Promise<boolean>;
  loadMoreColumn: (stateId: string) => Promise<void>;

  /** Incremental patch: add, update, remove, or move a single task in the board state. Returns true when reconciled locally. */
  patchTask: (action: 'created' | 'updated' | 'deleted' | 'moved', taskId: string, task?: Task) => boolean;

  // Swimlane board actions
  /** Loads the swimlane cells for a layout; null leaves swimlane mode. */
  loadGrid: (layout: BoardGridLayout | null) => Promise<void>;
  loadMoreGridCell: (group: string, column: string) => Promise<void>;
  /** Moves a card to another swimlane and/or state. Returns false when nothing changed or the update failed. */
  moveGridTask: (payload: GridMovePayload) => Promise<boolean>;


  // View actions
  loadViews: (workspaceId: string, currentMemberId: string) => Promise<void>;
  applyView: (view: PMView, overrides?: BoardFilters) => void;
  saveCurrentAsView: (workspaceId: string, name: string, isShared: boolean) => Promise<PMView | null>;
  saveChangesToView: (workspaceId: string) => Promise<void>;
  discardChanges: () => void;
  deleteView: (workspaceId: string, id: string) => Promise<void>;
  updateView: (workspaceId: string, id: string, payload: Parameters<typeof pmViewService.update>[2]) => Promise<PMView | null>;
}

const cloneColumns = (columns: TaskStateColumn[]) =>
  columns.map((column) => ({
    ...column,
    tasks: column.tasks.map((task) => ({ ...task })),
    task_groups: column.task_groups?.map((group: TaskGroup) => ({
      ...group,
      tasks: group.tasks.map((task) => ({ ...task })),
    })) ?? [],
  }));

const groupedStateType: StateType = 'done';

const compareTasks = (a: Task, b: Task, stateType?: StateType) => {
  if (stateType === groupedStateType) {
    const aSortKey = a.completed_at ?? a.moved_at ?? a.updated_at;
    const bSortKey = b.completed_at ?? b.moved_at ?? b.updated_at;
    if (aSortKey !== bSortKey) return bSortKey.localeCompare(aSortKey);
    const updatedCmp = b.updated_at.localeCompare(a.updated_at);
    if (updatedCmp !== 0) return updatedCmp;
  }
  if (a.position !== b.position) return a.position - b.position;
  return b.updated_at.localeCompare(a.updated_at);
};

const sortTasks = (tasks: Task[], stateType?: StateType) => [...tasks].sort((a, b) => compareTasks(a, b, stateType));

const isGroupedColumn = (column: Pick<TaskStateColumn, 'state'>) => column.state.state_type === groupedStateType;

const reindexTasksByCurrentOrder = (tasks: Task[]) => tasks.map((task, index) => ({
  ...task,
  position: index,
}));

const reindexLoadedTasks = (column: TaskStateColumn) => {
  if (isGroupedColumn(column)) return;
  column.tasks = reindexTasksByCurrentOrder(column.tasks);
};

const taskMatchesFilters = (task: Task, teamId: string | null, filters: BoardFilters) => {
  const matchesCsv = (actual: string | undefined, value: string | undefined) => {
    if (!value) return true;
    return value.split(',').includes(actual ?? '');
  };
  const overlapsCsv = (actual: string[] | undefined, value: string | undefined) => {
    if (!value) return true;
    const selected = new Set(value.split(',').filter(Boolean));
    if (selected.size === 0) return true;
    return (actual ?? []).some((id) => selected.has(id));
  };

  if (teamId && task.team_id !== teamId) return false;
  if (!matchesCsv(task.priority, filters.priority)) return false;
  if (!matchesCsv(task.severity, filters.severity)) return false;
  if (!matchesCsv(task.task_type, filters.task_type)) return false;
  if (!matchesCsv(task.epic_id, filters.epic_id)) return false;
  if (!matchesCsv(task.sprint_id, filters.sprint_id)) return false;
  if (!overlapsCsv(task.owner_member_ids, filters.owner_member_ids)) return false;
  if (!matchesCsv(task.requester_member_id, filters.requester_member_id)) return false;
  if (filters.blocked && String(task.blocked) !== filters.blocked) return false;
  if (filters.blocking && String(task.is_blocking_other_task ?? false) !== filters.blocking) return false;
  if (filters.archived && String(task.archived ?? false) !== filters.archived) return false;
  if (filters.updated_after && task.updated_at < filters.updated_after) return false;
  return true;
};

const hasAmbiguousPatchFilters = (filters: BoardFilters) => Boolean(
  filters.owner_member_ids?.split(',').some(id => ['no_active_owner', 'has_deactivated_owner', 'unassigned'].includes(id)) ||
	filters.label_id ||
	filters.contact_id ||
	filters.company_id ||
	filters.deal_id ||
	filters.support_conversation_id,
);

const updateColumnTotals = (column: TaskStateColumn, countDelta: number, pointDelta: number) => {
  column.task_count = Math.max(0, column.task_count + countDelta);
  column.point_total = Math.max(0, column.point_total + pointDelta);
  column.has_more = column.tasks.length < column.task_count;
};

const removeLoadedTask = (column: TaskStateColumn, taskId: string) => {
  const index = column.tasks.findIndex((candidate) => candidate.id === taskId);
  if (index === -1) return null;
  const [removed] = column.tasks.splice(index, 1);
  return removed ?? null;
};

const replaceGroupedTask = (column: TaskStateColumn, task: Task) => {
  if (!column.task_groups?.length) return false;
  let replaced = false;
  column.task_groups = column.task_groups.map((group) => {
    const taskIndex = group.tasks.findIndex((candidate) => candidate.id === task.id);
    if (taskIndex === -1) return group;
    const tasks = [...group.tasks];
    tasks[taskIndex] = task;
    replaced = true;
    return { ...group, tasks };
  });
  return replaced;
};

const mergeTaskGroups = (existing: TaskGroup[] | undefined, incoming: TaskGroup[] | undefined) => {
  if (!incoming?.length) return existing ?? [];
  if (!existing?.length) {
    return incoming.map((group) => ({ ...group, tasks: [...group.tasks] }));
  }

  const merged = existing.map((group) => ({
    ...group,
    tasks: [...group.tasks],
  }));
  const groupIndexByKey = new Map(merged.map((group, index) => [group.key, index]));

  for (const nextGroup of incoming) {
    const existingIndex = groupIndexByKey.get(nextGroup.key);
    if (existingIndex === undefined) {
      groupIndexByKey.set(nextGroup.key, merged.length);
      merged.push({ ...nextGroup, tasks: [...nextGroup.tasks] });
      continue;
    }

    const existingGroup = merged[existingIndex];
    const existingIds = new Set(existingGroup.tasks.map((task) => task.id));
    existingGroup.tasks = [
      ...existingGroup.tasks,
      ...nextGroup.tasks.filter((task) => !existingIds.has(task.id)),
    ];
  }

  return merged;
};

const keepWhenMissing = <T,>(incoming: T | undefined, existing: T | undefined) => (
  incoming === undefined ? existing : incoming
);

/** Preserve board-enriched display fields when a mutation response only returns the base task. */
const mergeEnrichedFields = (incoming: Task, existing: Task): Task => {
  const epicId = keepWhenMissing(incoming.epic_id, existing.epic_id);
  const sprintId = keepWhenMissing(incoming.sprint_id, existing.sprint_id);
  const teamId = keepWhenMissing(incoming.team_id, existing.team_id);

  return {
    ...incoming,
    epic_id: epicId,
    sprint_id: sprintId,
    team_id: teamId,
    epic_name: incoming.epic_name ?? (epicId === existing.epic_id ? existing.epic_name : undefined),
    sprint_name: incoming.sprint_name ?? (sprintId === existing.sprint_id ? existing.sprint_name : undefined),
    team_name: incoming.team_name ?? (teamId === existing.team_id ? existing.team_name : undefined),
    state_name: incoming.state_name ?? (incoming.workflow_state_id === existing.workflow_state_id ? existing.state_name : undefined),
    state_type: incoming.state_type ?? (incoming.workflow_state_id === existing.workflow_state_id ? existing.state_type : undefined),
    state_color: incoming.state_color ?? (incoming.workflow_state_id === existing.workflow_state_id ? existing.state_color : undefined),
    labels: keepWhenMissing(incoming.labels, existing.labels),
    contacts: keepWhenMissing(incoming.contacts, existing.contacts),
    companies: keepWhenMissing(incoming.companies, existing.companies),
    deals: keepWhenMissing(incoming.deals, existing.deals),
    support_conversations: keepWhenMissing(incoming.support_conversations, existing.support_conversations),
    is_blocked_by_task: keepWhenMissing(incoming.is_blocked_by_task, existing.is_blocked_by_task),
    blocked_by_count: keepWhenMissing(incoming.blocked_by_count, existing.blocked_by_count),
    blocked_by_tasks: keepWhenMissing(incoming.blocked_by_tasks, existing.blocked_by_tasks),
    is_blocking_other_task: keepWhenMissing(incoming.is_blocking_other_task, existing.is_blocking_other_task),
    blocking_count: keepWhenMissing(incoming.blocking_count, existing.blocking_count),
    blocking_tasks: keepWhenMissing(incoming.blocking_tasks, existing.blocking_tasks),
    latest_run_id: keepWhenMissing(incoming.latest_run_id, existing.latest_run_id),
    latest_run_agent_id: keepWhenMissing(incoming.latest_run_agent_id, existing.latest_run_agent_id),
    latest_run_status: keepWhenMissing(incoming.latest_run_status, existing.latest_run_status),
    latest_run_pause_reason: keepWhenMissing(incoming.latest_run_pause_reason, existing.latest_run_pause_reason),
    latest_run_at: keepWhenMissing(incoming.latest_run_at, existing.latest_run_at),
  };
};

const upsertLoadedTask = (column: TaskStateColumn, task: Task) => {
  const nextTasks = sortTasks([
    ...column.tasks.filter((candidate) => candidate.id !== task.id),
    task,
  ], column.state.state_type);
  column.tasks = nextTasks;
};

const buildApiFilters = (teamId: string | null, filters: BoardFilters): Record<string, string | undefined> => {
  const result: Record<string, string | undefined> = { ...filters };
  if (teamId) result.team_id = teamId;
  return result;
};

const sortColumns = (data: TaskStateColumn[]) =>
  [...data].sort((a, b) => a.state.position - b.state.position);

/** Trace IDs of drags made in this tab. Their websocket echoes need no board refresh: moveTask already reconciled them. */
const localMoveTraceIDs = new Set<string>();
const LOCAL_MOVE_TRACE_TTL_MS = 60_000;

export function isLocalBoardMove(traceID: unknown) {
  return typeof traceID === 'string' && localMoveTraceIDs.has(traceID);
}

function rememberLocalBoardMove(traceID: string) {
  localMoveTraceIDs.add(traceID);
  setTimeout(() => localMoveTraceIDs.delete(traceID), LOCAL_MOVE_TRACE_TTL_MS);
}

function forgetLocalBoardMove(traceID: string) {
  localMoveTraceIDs.delete(traceID);
}

/** Upper bound for the cards a refresh keeps per column; deeper columns reload from one page again. */
const MAX_REFRESH_COLUMN_DEPTH = 250;

/** Loaded card count per column, so a refresh does not drop cards the user scrolled to. */
const getLoadedColumnDepths = (columns: TaskStateColumn[]) =>
  new Map(columns.map((column) => [column.state.id, column.tasks.length]));

/** Cards a refresh must fetch beyond the first page so a column keeps its loaded depth. */
export const getRefreshTopUp = (column: Pick<TaskStateColumn, 'tasks' | 'has_more'>, depth = 0) =>
  column.has_more ? Math.max(0, Math.min(depth, MAX_REFRESH_COLUMN_DEPTH) - column.tasks.length) : 0;

const appendColumnPage = (column: TaskStateColumn, page: ColumnTasksResponse): TaskStateColumn => {
  const existingIds = new Set(column.tasks.map((task) => task.id));
  const tasks = sortTasks([...column.tasks, ...page.tasks.filter((task) => !existingIds.has(task.id))], column.state.state_type);
  return {
    ...column,
    tasks,
    task_groups: isGroupedColumn(column) ? mergeTaskGroups(column.task_groups, page.task_groups) : column.task_groups,
    has_more: tasks.length < page.total,
  };
};

/** A drag reconciled locally needs no websocket refresh unless filters make the saved order differ from the view. */
const boardFiltersActive = (filters: BoardFilters) => Object.values(filters).some(Boolean);

export function resolveBoardTeamId(
  accessibleIds: string[],
  workflows: WorkflowWithStates[],
  requestedId?: string,
  savedWorkflowId?: string | null,
) {
  if (requestedId && accessibleIds.includes(requestedId)) return requestedId;
  const savedTeamId = workflows.find(({ workflow }) => workflow.id === savedWorkflowId)?.workflow.team_id;
  return savedTeamId && accessibleIds.includes(savedTeamId) ? savedTeamId : accessibleIds[0];
}

type BoardFetchArgs = {
  workspaceId: string;
  workflowId: string;
  teamId: string | null;
  filters: BoardFilters;
};

// ── localStorage helpers for user preferences ─────────────────────────
const WORKFLOW_KEY = (wsId: string) => `pm_workflow_${wsId}`;
const VIEW_KEY = (wsId: string) => `pm_active_view_${wsId}`;

export function getSavedWorkflowId(workspaceId: string): string | null {
  try { return localStorage.getItem(WORKFLOW_KEY(workspaceId)); } catch { return null; }
}
function saveWorkflowId(workspaceId: string, id: string) {
  try { localStorage.setItem(WORKFLOW_KEY(workspaceId), id); } catch {}
}
function getSavedViewId(workspaceId: string): string | null {
  try { return localStorage.getItem(VIEW_KEY(workspaceId)); } catch { return null; }
}
function saveActiveViewId(workspaceId: string, id: string) {
  try { localStorage.setItem(VIEW_KEY(workspaceId), id); } catch {}
}

export const usePMBoardStore = create<PMBoardState>((set, get) => {
  let latestBoardFetchRequest = 0;
  let latestGridRequest = 0;
  let gridScope = '';
  const currentGridScope = () => {
    const { workspaceId, workflow, teamId, filters, gridLayout } = get();
    return JSON.stringify([workspaceId, workflow?.workflow.id, teamId, filters, gridLayout]);
  };

  const runBoardFetch = async (
    args: BoardFetchArgs,
    options: {
      errorMessage: string;
      initial?: boolean;
      /** Loaded card count per column to keep; filter changes and first loads start from one page. */
      keepDepths?: Map<string, number>;
    },
  ) => {
    const requestId = ++latestBoardFetchRequest;
    set({ error: null, columnLoading: {} });

    const apiFilters = buildApiFilters(args.teamId, args.filters);
    const boardRes = await pmTaskService.listBoard(args.workspaceId, args.workflowId, apiFilters, PER_STATE_LIMIT);

    if (requestId != latestBoardFetchRequest) {
      return null;
    }

    if (boardRes.error || !boardRes.data) {
      set({
        loading: false,
        error: boardRes.error ?? options.errorMessage,
      });
      return null;
    }

    let columns = sortColumns(boardRes.data);
    if (options.keepDepths) {
      // Fetch the extra pages only for columns the user scrolled deeper than the first page.
      // Columns that grew from a load-more finishing during this refresh keep that depth too.
      const loadedNow = getLoadedColumnDepths(get().columns);
      const depths = options.keepDepths;
      columns = await Promise.all(columns.map(async (column) => {
        const depth = Math.max(depths.get(column.state.id) ?? 0, loadedNow.get(column.state.id) ?? 0);
        const topUp = getRefreshTopUp(column, depth);
        if (!topUp) return column;
        const page = await pmTaskService.listBoardColumn(args.workspaceId, column.state.id, column.tasks.length, topUp, apiFilters);
        return page.data ? appendColumnPage(column, page.data) : column;
      }));
      if (requestId != latestBoardFetchRequest) {
        return null;
      }
    }
    set({
      columns,
      loading: false,
      error: null,
    });
    // On first mount the board may already have requested these swimlanes.
    const gridLayout = get().gridLayout;
    if (gridLayout && (!options.initial || gridScope !== currentGridScope())) void get().loadGrid(gridLayout);
    return columns;
  };

  const filterFetchScheduler = createDebouncedBoardFetchScheduler<BoardFetchArgs>(
    FILTER_FETCH_DEBOUNCE_MS,
    (args) => {
      void runBoardFetch(args, { errorMessage: 'Failed to filter board' });
    },
  );

  const cancelPendingFilterFetch = () => {
    filterFetchScheduler.cancel();
  };

  return {
  workspaceId: null,
  workflows: [],
  workflow: null,
  columns: [],
  loading: false,
  error: null,
  teamId: null,
  filters: {},
  columnLoading: {},

  // Swimlane board state
  gridLayout: null,
  gridCells: [],
  gridLoading: false,
  gridCellLoading: {},

  // View state
  views: [],
  activeViewId: null,
  savedViewFilters: {},

  loadBoard: async (workspaceId, teamId, workflows, initialFilters) => {
    cancelPendingFilterFetch();
    // Invalidate every in-flight request before waiting for a missing workflow.
    const request = ++latestBoardFetchRequest;
    ++latestGridRequest;
    gridScope = '';
    const changedWorkspace = workspaceId !== get().workspaceId;
    set({
      workspaceId,
      teamId,
      workflows,
      workflow: null,
      columns: [],
      columnLoading: {},
      gridCells: [],
      gridCellLoading: {},
      gridLoading: false,
      loading: true,
      error: null,
      filters: initialFilters ?? (changedWorkspace ? {} : get().filters),
      ...(changedWorkspace && { views: [], activeViewId: null, savedViewFilters: {} }),
    });
    if (!teamId) {
      set({ loading: false, error: 'Select a team to view tasks.' });
      return;
    }

    let selected = workflows.find(({ workflow }) => workflow.team_id === teamId);
    if (!selected) {
      // The resolver seeds a workflow only when this team does not have one yet.
      const resolved = await pmWorkflowService.resolveTeamWorkflow(workspaceId, teamId);
      if (request !== latestBoardFetchRequest) return;
      if (resolved.error || resolved.data?.workflow.team_id !== teamId) {
        set({ loading: false, error: resolved.error ?? 'Failed to resolve team workflow' });
        return;
      }
      selected = resolved.data;
    }

    saveWorkflowId(workspaceId, selected.workflow.id);
    set({ workflow: selected, workflows: workflows.includes(selected) ? workflows : [...workflows, selected] });
    await runBoardFetch(
      { workspaceId, workflowId: selected.workflow.id, teamId, filters: get().filters },
      { errorMessage: 'Failed to load board', initial: true },
    );
  },

  setFilters: async (filters) => {
    set({ filters });
    const { workspaceId, workflow, teamId } = get();
    const workflowId = workflow?.workflow.id;
    if (!workspaceId || !workflowId) return;
    filterFetchScheduler.schedule({
      workspaceId,
      workflowId,
      teamId,
      filters,
    });
  },

  refreshBoard: async () => {
    cancelPendingFilterFetch();
    const { workspaceId, workflow, teamId, filters, columns } = get();
    const workflowId = workflow?.workflow.id;
    if (!workspaceId || !workflowId) return;
    await runBoardFetch(
      {
        workspaceId,
        workflowId,
        teamId,
        filters,
      },
      { errorMessage: 'Failed to refresh board', keepDepths: getLoadedColumnDepths(columns) },
    );
  },

  loadMoreColumn: async (stateId: string) => {
    const { workspaceId, teamId, filters, columns, columnLoading } = get();
    if (!workspaceId || columnLoading[stateId]) return;

    const column = columns.find((c) => c.state.id === stateId);
    if (!column || !column.has_more) return;

    set({ columnLoading: { ...columnLoading, [stateId]: true } });

    const offset = column.tasks.length;
    const request = latestBoardFetchRequest;
    const res = await pmTaskService.listBoardColumn(
      workspaceId,
      stateId,
      offset,
      COLUMN_PAGE_SIZE,
      buildApiFilters(teamId, filters),
    );

    if (request !== latestBoardFetchRequest) return;
    const doneLoading = { ...get().columnLoading };
    delete doneLoading[stateId];

    if (res.error || !res.data) {
      set({ columnLoading: doneLoading, error: res.error ?? 'Failed to load more tasks' });
      return;
    }

    set((state) => {
      const cols = cloneColumns(state.columns);
      const target = cols.find((c) => c.state.id === stateId);
      if (!target) return { columnLoading: doneLoading };

      // Deduplicate: only add tasks not already loaded
      const existingIds = new Set(target.tasks.map((s) => s.id));
      const newTasks = res.data!.tasks.filter((s) => !existingIds.has(s.id));
      target.tasks = sortTasks([...target.tasks, ...newTasks], target.state.state_type);
      if (isGroupedColumn(target)) {
        target.task_groups = mergeTaskGroups(target.task_groups, res.data!.task_groups);
      }
      target.has_more = target.tasks.length < res.data!.total;

      return { columns: cols, columnLoading: doneLoading };
    });
  },

  patchTask: (action, taskId, task) => {
    const { teamId, filters } = get();
    if (hasAmbiguousPatchFilters(filters)) {
      return false;
    }

    let patched = false;

    set((state) => {
      const columns = cloneColumns(state.columns);

      if (action === 'deleted') {
        for (const col of columns) {
          if (isGroupedColumn(col)) {
            if (col.tasks.some((candidate) => candidate.id === taskId)) {
              patched = false;
              return state;
            }
            continue;
          }
          const removed = removeLoadedTask(col, taskId);
          if (removed) {
            updateColumnTotals(col, -1, -(removed.estimate ?? 0));
            patched = true;
            return { columns };
          }
        }
        return state;
      }

      if (!task) return state;

      const matchesFilters = taskMatchesFilters(task, teamId, filters);

      if (action === 'created') {
        const target = columns.find((c) => c.state.id === task.workflow_state_id);
        if (!target) return state;
        if (isGroupedColumn(target)) {
          patched = false;
          return state;
        }
        if (!matchesFilters) {
          patched = true;
          return state;
        }
        updateColumnTotals(target, 1, task.estimate ?? 0);
        if (!target.has_more || target.tasks.length < PER_STATE_LIMIT) {
          upsertLoadedTask(target, task);
        }
        patched = !target.has_more;
        return { columns };
      }

      // updated / moved — find the task in columns, update in-place or move between columns
      let fromCol: TaskStateColumn | undefined;
      let fromIdx = -1;
      for (const col of columns) {
        const idx = col.tasks.findIndex((s) => s.id === taskId);
        if (idx >= 0) {
          fromCol = col;
          fromIdx = idx;
          break;
        }
      }

      if (!fromCol || fromIdx < 0) {
        if (!matchesFilters) {
          patched = true;
          return state;
        }
        return state;
      }

      const existing = fromCol.tasks[fromIdx];
      const existingEstimate = existing?.estimate ?? 0;

      if (!matchesFilters) {
        if (isGroupedColumn(fromCol)) {
          patched = false;
          return state;
        }
        const removed = removeLoadedTask(fromCol, taskId);
        if (!removed) return state;
        updateColumnTotals(fromCol, -1, -(removed.estimate ?? 0));
        patched = true;
        return { columns };
      }

      if (fromCol.state.id === task.workflow_state_id) {
        if (isGroupedColumn(fromCol)) {
          fromCol.tasks[fromIdx] = mergeEnrichedFields(task, existing);
          replaceGroupedTask(fromCol, fromCol.tasks[fromIdx]);
          updateColumnTotals(fromCol, 0, (task.estimate ?? 0) - existingEstimate);
          patched = true;
          return { columns };
        }
        fromCol.tasks[fromIdx] = mergeEnrichedFields(task, existing);
        fromCol.tasks = sortTasks(fromCol.tasks, fromCol.state.state_type);
        updateColumnTotals(fromCol, 0, (task.estimate ?? 0) - existingEstimate);
        patched = true;
        return { columns };
      }

      if (isGroupedColumn(fromCol)) {
        patched = false;
        return state;
      }

      const removed = removeLoadedTask(fromCol, taskId);
      if (!removed) return state;
      updateColumnTotals(fromCol, -1, -(removed.estimate ?? 0));

      const toCol = columns.find((c) => c.state.id === task.workflow_state_id);
      if (!toCol) return { columns };
      if (isGroupedColumn(toCol)) {
        patched = false;
        return state;
      }

      const merged = mergeEnrichedFields(task, removed);
      updateColumnTotals(toCol, 1, task.estimate ?? 0);
      if (!toCol.has_more || toCol.tasks.length < PER_STATE_LIMIT) {
        upsertLoadedTask(toCol, merged);
        patched = !toCol.has_more;
      } else {
        patched = false;
      }

      return { columns };
    });
    return patched;
  },

  createTask: async (payload) => {
    const { data, error } = await pmTaskService.create(payload);
    if (error || !data) {
      set({ error: error ?? 'Failed to create task' });
      return null;
    }

    const task = data.task.task;
    if (get().teamId && task.team_id !== get().teamId) return task;
    set((state) => {
      const columns = cloneColumns(state.columns);
      const targetIndex = columns.findIndex((column) => column.state.id === task.workflow_state_id);
      if (targetIndex === -1) return state;
      if (isGroupedColumn(columns[targetIndex])) return state;
      updateColumnTotals(columns[targetIndex], 1, task.estimate ?? 0);
      if (!columns[targetIndex].has_more || columns[targetIndex].tasks.length < PER_STATE_LIMIT) {
        upsertLoadedTask(columns[targetIndex], task);
      }
      return { columns };
    });
    const targetColumn = get().columns.find((column) => column.state.id === task.workflow_state_id);
    if (targetColumn && isGroupedColumn(targetColumn)) {
      await get().refreshBoard();
    }
    return task;
  },

  moveTask: async ({ workspaceId, taskId, fromStateId, toStateId, toIndex, debugTraceID }) => {
    const snapshot = cloneColumns(get().columns);
    const moveCtx = { workflowId: get().workflow?.workflow.id, teamId: get().teamId };
    const targetStateType = snapshot.find((column) => column.state.id === toStateId)?.state.state_type;
    const traceID = debugTraceID ?? createPMDnDTraceID();
    // Filtered views send filtered indexes, so the server can save another order; keep the echo refresh there.
    if (!boardFiltersActive(get().filters)) rememberLocalBoardMove(traceID);
    const rollBack = (error: string) => {
      // The server may still have applied the move, and its echo may already have been skipped.
      forgetLocalBoardMove(traceID);
      set({ columns: snapshot, error });
      // refreshBoard clears the error when it starts, so show it again once the reload finishes,
      // unless the user moved to another board meanwhile.
      void get().refreshBoard().then(() => {
        if (!contextChanged()) set({ error });
      });
    };
    const contextChanged = () => {
      const s = get();
      return s.workflow?.workflow.id !== moveCtx.workflowId || s.teamId !== moveCtx.teamId;
    };

    // Always optimistically move the card immediately
    set((state) => {
      const columns = cloneColumns(state.columns);
      const fromCol = columns.find((column) => column.state.id === fromStateId);
      const toCol = columns.find((column) => column.state.id === toStateId);
      if (!fromCol || !toCol) return state;

      const sourceIndex = fromCol.tasks.findIndex((candidate) => candidate.id === taskId);
      if (sourceIndex === -1) return state;
      if (fromStateId === toStateId && fromCol.state.state_type === 'done') {
        return state;
      }

      const [moving] = fromCol.tasks.splice(sourceIndex, 1);
      if (!moving) return state;

      moving.workflow_state_id = toStateId;
      moving.state_name = toCol.state.name;
      moving.state_type = toCol.state.state_type;
      moving.state_color = toCol.state.color;
      if (fromStateId === toStateId) {
        fromCol.tasks.splice(toIndex, 0, moving);
        reindexLoadedTasks(fromCol);
        return { columns };
      }

      updateColumnTotals(fromCol, -1, -(moving.estimate ?? 0));
      updateColumnTotals(toCol, 1, moving.estimate ?? 0);
      reindexLoadedTasks(fromCol);
      // For done columns, set completed_at so optimistic sort matches server behavior
      if (toCol.state.state_type === 'done') {
        moving.completed_at = new Date().toISOString();
        moving.moved_at = moving.completed_at;
        moving.completed = true;
        const insertIndex = Math.max(0, Math.min(toIndex, toCol.tasks.length));
        moving.position = insertIndex;
        toCol.tasks.splice(insertIndex, 0, moving);
        toCol.tasks = reindexTasksByCurrentOrder(sortTasks(toCol.tasks, toCol.state.state_type));
        toCol.task_groups = [];
        toCol.has_more = toCol.tasks.length < toCol.task_count;
      } else {
        // Clear done metadata when moving out of done
        if (moving.completed_at) {
          moving.completed_at = undefined as unknown as string;
          moving.completed = false;
        }
        toCol.tasks.splice(toIndex, 0, moving);
        reindexLoadedTasks(toCol);
      }
      return { columns };
    });

    if (fromStateId === toStateId) {
      if (targetStateType === 'done') {
        return true;
      }
      const reorderPayload = { position: toIndex, debug_trace_id: traceID };
      const reorderRes = await pmTaskService.reorder(workspaceId, taskId, reorderPayload);
      if (reorderRes.error && !contextChanged()) {
        rollBack(reorderRes.error ?? 'Failed to reorder task');
        return false;
      }
      return true;
    }

    const movePayload = { state_id: toStateId, position: toIndex, debug_trace_id: traceID };
    const moveRes = await pmTaskService.move(
      workspaceId,
      taskId,
      movePayload,
    );
    if (moveRes.error) {
      if (!contextChanged()) rollBack(moveRes.error ?? 'Failed to move task');
      return false;
    }

    // Skip patching if user switched board context mid-flight
    if (contextChanged()) return false;

    const updatedTask = moveRes.data?.task;
    if (updatedTask) {
      set((state) => {
        const columns = cloneColumns(state.columns);
        const target = columns.find((column) => column.state.id === toStateId);
        if (!target) return state;
        const idx = target.tasks.findIndex((candidate) => candidate.id === taskId);
        if (idx >= 0) {
          target.tasks[idx] = mergeEnrichedFields(updatedTask, target.tasks[idx]);
          target.tasks = target.state.state_type === 'done'
            ? reindexTasksByCurrentOrder(sortTasks(target.tasks, target.state.state_type))
            : sortTasks(target.tasks, target.state.state_type);
          if (target.state.state_type === 'done') {
            target.task_groups = [];
            target.has_more = target.tasks.length < target.task_count;
          }
        }
        return { columns };
      });
    }

    // If source or target columns were truncated, refresh them to resync positions
    const fromTruncated = snapshot.find((c) => c.state.id === fromStateId)?.has_more;
    const toTruncated = snapshot.find((c) => c.state.id === toStateId)?.has_more;
    if (fromTruncated || toTruncated || targetStateType === 'done') {
      get().refreshBoard();
    }
    return true;
  },

  // ── Swimlane board actions ───────────────────────────────────────

  loadGrid: async (layout) => {
    if (!layout) {
      ++latestGridRequest;
      gridScope = '';
      set({ gridLayout: null, gridCells: [], gridLoading: false, gridCellLoading: {} });
      return;
    }
    const { workspaceId, workflow, teamId, filters } = get();
    const workflowId = workflow?.workflow.id;
    if (!workspaceId || !workflowId) return;
    const request = ++latestGridRequest;
    set({ gridLayout: layout, gridCellLoading: {} });
    const scope = currentGridScope();
    if (gridScope !== scope) set({ gridCells: [], gridLoading: true });
    gridScope = scope;

    const res = await pmTaskService.listBoardGrid(workspaceId, workflowId, layout, buildApiFilters(teamId, filters), GRID_PER_CELL);
    if (latestGridRequest !== request || currentGridScope() !== scope) return;
    if (res.error || !res.data) {
      set({ gridLoading: false, error: res.error ?? 'Failed to load board' });
      return;
    }
    set({ gridCells: res.data, gridLoading: false, gridCellLoading: {} });
  },

  loadMoreGridCell: async (group, column) => {
    const { workspaceId, workflow, teamId, filters, gridLayout, gridCells, gridCellLoading } = get();
    const key = gridCellKey(group, column);
    const cell = gridCells.find((c) => c.group === group && c.column === column);
    if (!workspaceId || !workflow || !gridLayout || !cell?.has_more || gridCellLoading[key]) return;

    set({ gridCellLoading: { ...gridCellLoading, [key]: true } });
    const request = latestGridRequest;
    const scope = currentGridScope();
    const res = await pmTaskService.listBoardGridCell(workspaceId, workflow.workflow.id, gridLayout, group, column, cell.tasks.length, COLUMN_PAGE_SIZE, buildApiFilters(teamId, filters));
    if (request !== latestGridRequest || currentGridScope() !== scope) return;
    const doneLoading = { ...get().gridCellLoading };
    delete doneLoading[key];
    if (res.error || !res.data) {
      set({ gridCellLoading: doneLoading, error: res.error ?? 'Failed to load more tasks' });
      return;
    }
    const page = res.data;
    set((state) => ({
      gridCellLoading: doneLoading,
      gridCells: state.gridCells.map((c) => {
        if (c.group !== group || c.column !== column) return c;
        const known = new Set(c.tasks.map((task) => task.id));
        const tasks = [...c.tasks, ...page.tasks.filter((task) => !known.has(task.id))];
        return { ...c, tasks, task_count: page.total, has_more: tasks.length < page.total };
      }),
    }));
  },

  moveGridTask: async ({ workspaceId, taskId, fromGroup, toGroup, toStateId }) => {
    const { gridLayout, gridCells, workflow } = get();
    const task = findGridTask(gridCells, fromGroup, taskId);
    const toState = workflow?.states.find((state) => state.id === toStateId);
    if (!gridLayout || !task || !toState) return false;

    const payload: UpdateTaskRequest = { ...gridLaneUpdate(task, gridLayout.groupBy, fromGroup, toGroup) };
    if (toStateId !== task.workflow_state_id) payload.workflow_state_id = toStateId;
    if (Object.keys(payload).length === 0) return false;

    const columnOf = (stateId: string, stateType?: string) => (gridLayout.columns === 'state' ? stateId : stateType ?? '');
    const fromColumn = columnOf(task.workflow_state_id, task.state_type);
    const toColumn = columnOf(toStateId, toState.state_type);
    const moved: Task = { ...task, ...payload, state_name: toState.name, state_type: toState.state_type, state_color: toState.color } as Task;
    const points = task.estimate ?? 0;
    const snapshot = gridCells;
    const scope = currentGridScope();

    // Optimistic: take the card out of its cell and put it on top of the target cell.
    const next = gridCells.map((c) =>
      c.group === fromGroup && c.column === fromColumn
        ? { ...c, tasks: c.tasks.filter((t) => t.id !== taskId), task_count: Math.max(0, c.task_count - 1), point_total: Math.max(0, c.point_total - points) }
        : c,
    );
    const target = next.findIndex((c) => c.group === toGroup && c.column === toColumn);
    if (target >= 0) {
      const cell = next[target]!;
      next[target] = { ...cell, tasks: [moved, ...cell.tasks.filter((t) => t.id !== taskId)], task_count: cell.task_count + 1, point_total: cell.point_total + points };
    } else {
      next.push({ group: toGroup, column: toColumn, tasks: [moved], task_count: 1, point_total: points, has_more: false });
    }
    set({ gridCells: next });

    const res = await pmTaskService.update(workspaceId, taskId, payload);
    if (currentGridScope() !== scope) return false;
    if (res.error) {
      if (get().gridCells === next) set({ gridCells: snapshot, error: res.error });
      else {
        void get().refreshBoard();
        set({ error: res.error });
      }
      return false;
    }
    // Reconcile counts, order and the state board with the server.
    void get().refreshBoard();
    return true;
  },

  // ── View actions ──────────────────────────────────────────────────

  loadViews: async (workspaceId, currentMemberId) => {
    const defaults = getDefaultViews(currentMemberId);
    const res = await pmViewService.list(workspaceId);
    if (workspaceId !== get().workspaceId) return;
    const custom = res.data ?? [];
    const allViews = [...defaults, ...custom];
    set({ views: allViews });

    // Restore saved view, or fall back to Everything
    if (!get().activeViewId) {
      const savedId = getSavedViewId(workspaceId);
      const savedView = savedId ? allViews.find((v) => v.id === savedId) : null;
      // Keep filters from the incoming link when saved views arrive later.
      get().applyView(savedView ?? defaults[0], get().filters);
    }
  },

  applyView: (view, overrides) => {
    const cleanFilters: Record<string, string> = {};
    for (const [k, v] of Object.entries(view.filters)) {
      // Older views may carry a team or workflow. The route owns both.
      if (k === 'workspace_id' || k === 'team_id' || k === 'workflow_id') continue;
      if (v) cleanFilters[k] = v;
    }
    const wsId = get().workspaceId;
    if (wsId) saveActiveViewId(wsId, view.id);
    const previous = get().filters;
    const filters = { ...cleanFilters, ...overrides };
    set({
      activeViewId: view.id,
      filters,
      savedViewFilters: cleanFilters,
    });
    // Restoring the default view during startup should not repeat the board request.
    if (shallow(previous, filters)) return;
    cancelPendingFilterFetch();
    const { workspaceId, workflow, teamId } = get();
    const workflowId = workflow?.workflow.id;
    if (!workspaceId || !workflowId) return;
    void runBoardFetch(
      {
        workspaceId,
        workflowId,
        teamId,
        filters,
      },
      { errorMessage: 'Failed to apply view' },
    );
  },

  saveCurrentAsView: async (workspaceId, name, isShared) => {
    const { filters } = get();
    const cleanFilters: Record<string, string> = {};
    for (const [k, v] of Object.entries(filters)) {
      if (v) cleanFilters[k] = v;
    }
    const res = await pmViewService.create(workspaceId, {
      name,
      filters: cleanFilters,
      is_shared: isShared,
      is_pinned: false,
    });
    if (res.error || !res.data) return null;
    const newView = res.data;
    set((state) => ({ views: [...state.views, newView] }));
    get().applyView(newView);
    return newView;
  },

  saveChangesToView: async (workspaceId) => {
    const { activeViewId, filters, views } = get();
    if (!activeViewId || isDefaultView(activeViewId)) return;
    const cleanFilters: Record<string, string> = {};
    for (const [k, v] of Object.entries(filters)) {
      if (v) cleanFilters[k] = v;
    }
    const res = await pmViewService.update(workspaceId, activeViewId, { filters: cleanFilters });
    if (res.error || !res.data) return;
    const updated = res.data;
    set({
      views: views.map((v) => (v.id === updated.id ? updated : v)),
      savedViewFilters: { ...cleanFilters },
    });
  },

  discardChanges: () => {
    cancelPendingFilterFetch();
    const { savedViewFilters } = get();
    set({ filters: { ...savedViewFilters } });
    const { workspaceId, workflow, teamId } = get();
    const workflowId = workflow?.workflow.id;
    if (!workspaceId || !workflowId) return;
    void runBoardFetch(
      {
        workspaceId,
        workflowId,
        teamId,
        filters: savedViewFilters,
      },
      { errorMessage: 'Failed to discard changes' },
    );
  },

  deleteView: async (workspaceId, id) => {
    if (isDefaultView(id)) return;
    const res = await pmViewService.remove(workspaceId, id);
    if (res.error) return;
    const { activeViewId, views } = get();
    const nextViews = views.filter((v) => v.id !== id);
    set({ views: nextViews });
    if (activeViewId === id) {
      const everything = nextViews.find((v) => v.id === '__default_everything__');
      if (everything) get().applyView(everything);
    }
  },

  updateView: async (workspaceId, id, payload) => {
    if (isDefaultView(id)) return null;
    const res = await pmViewService.update(workspaceId, id, payload);
    if (res.error || !res.data) return null;
    const updated = res.data;
    set((state) => ({
      views: state.views.map((v) => (v.id === updated.id ? updated : v)),
    }));
    return updated;
  },

  };
});
