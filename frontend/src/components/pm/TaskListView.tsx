import { TeamLabel } from '@/components/workspace/TeamLabel';
import { TaskListGroupingDropdown } from './TaskListGroupingDropdown';
import { useQuietDropdownFocusReturn } from '@/components/design-system/use-quiet-dropdown-focus-return';
import { PMFilterPill, PMFilterTrigger } from './PMFilterControls';
import { useTableSurface } from '@/hooks/useTableSurface';
import { memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { InlineEpicCell } from './InlineEpicCell';
import {
  useReactTable,
  getCoreRowModel,
  getGroupedRowModel,
  getExpandedRowModel,
  getSortedRowModel,
  flexRender,
  createColumnHelper,
  type GroupingState,
  type ExpandedState,
  type Row,
  type SortingState,
  type ColumnSizingState,
  type RowSelectionState,
} from '@tanstack/react-table';
import { useVirtualizer } from '@tanstack/react-virtual';
import { useQueryClient } from '@tanstack/react-query';
import {
  AlertCircleIcon,
  Calendar03Icon,
  Cancel01Icon,
  ChartIncreaseIcon,
  CheckListIcon,
  Clock01Icon,
  Copy01Icon,
  DashboardSpeed01Icon,
  HashtagIcon,
  Layers01Icon,
  Loading01Icon,
  MoreHorizontalIcon,
  SignalFull01Icon,
  Tag01Icon,
  Target01Icon,
  UserGroupIcon,
  UserIcon,
  WorkflowSquare01Icon,
} from '@/lib/icons';
import { AgentAvatar, resolveAgentPersonaKey } from '@/components/agents/AgentAvatar';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { PMDropdownContent } from './PMDropdownContent';
import { QuietDropdownRoot, QuietDropdownTrigger, QuietDropdownOptions, QuietDropdownEmpty, QuietDropdownGroup, QuietDropdownItem } from "@/components/design-system/quiet-dropdown";
import { Calendar } from '@/components/ui/calendar';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { QuietSearchInput } from '@/components/design-system/quiet';
import { format, parseISO } from 'date-fns';
import { pmTaskService } from '@/lib/services/pmTaskService';
import { pmLabelService } from '@/lib/services/pmLabelService';
import { cn } from '@/lib/utils';
import {
  PRIORITY_CONFIG,
  PriorityIcon as TaskListPriorityIcon,
  SEVERITY_CONFIG,
  SeverityIcon as TaskListSeverityIcon,
  SprintIcon as TaskListRecurringIcon,
  StateTypeIcon as TaskListStateTypeIcon,
  TASK_TYPE_CONFIG,
  TaskTypeIcon as TaskListTaskTypeIcon,
} from '@/lib/pmConstants';
import {
  ArchiveIcon as TaskListArchiveIcon,
  Calendar03Icon as TaskListCalendarIcon,
  ChartColumnIcon as TaskListChartIcon,
  CheckmarkCircle02Icon as TaskListDoneCircleIcon,
  ChevronDownIcon as TaskListChevronDownIcon,
  ChevronRightIcon as TaskListChevronRightIcon,
  Link01Icon as TaskListLinkIcon,
  LinkSquare01Icon as TaskListOpenTaskIcon,
  StickyNote01Icon as TaskListNoteIcon,
  UserAdd01Icon as TaskListUserAddIcon,
} from '@/lib/pmIcons';
import type {
  Agent,
  AssociationObjectSummary,
  Label,
  Priority,
  Severity,
  StateType,
  Task,
  WorkflowWithStates,
  EpicWithStats,
  SprintWithStats,
} from '@/lib/pmTypes';
import type { AssignableMember, TeamEstimateSettings, WorkspaceTeam } from '@/lib/types';
import { EstimatePicker } from '@/components/pm/EstimatePicker';
import { LabelPicker } from '@/components/pm/LabelPicker';
import { TaskBulkActionsBar } from '@/components/pm/TaskBulkActionsBar';
import { StickyPinnedGroupOverlay } from '@/components/pm/StickyPinnedGroupOverlay';
import { ConfirmDialog } from '@/components/pm/ConfirmDialog';
import { showTaskDuplicatedToast } from '@/components/pm/TaskDuplicatedToast';
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard';
import { buildTaskCopyUrl } from '@/lib/pmTaskLinks';
import { useAgents, useAutomationRulesByWorkflow, useTeamEstimateSettings, useTeamFieldVisibilityForTeam } from '@/hooks/queries';
import { useBoardDisplayStore, type DisplayPropertyKey } from '@/stores/boardDisplayStore';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { ListDisplayMenu } from '@/components/pm/ListDisplayMenu';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { MultiMemberPickerPopover } from '@/components/pm/MemberPickerPopover';
import { OwnerAvatarStack } from '@/components/pm/OwnerAvatarStack';
import {
  TABLE_CONTAINER,
  TABLE_SURFACE,
  TABLE_HEADER,
  TABLE_GROUP_HEADER_REPEAT,
  TABLE_HEADER_CELL,
  TABLE_HEADER_CELL_SELECT,
  TABLE_HEADER_CELL_SORTABLE,
  TABLE_ROW,
  TABLE_CELL,
  TABLE_CELL_SELECT,
  TABLE_NAME_TEXT,
  TABLE_GROUP_ROW,
  TABLE_PINNED_LEFT,
  TABLE_PINNED_LEFT_NAME,
  TABLE_PINNED_RIGHT,
  TABLE_PINNED_HEADER_LEFT,
  TABLE_PINNED_HEADER_LEFT_NAME,
  TABLE_CHECKBOX_HOVER,
  TABLE_ROW_ACTION_HOVER,
  HEADER_HEIGHT,
  ROW_HEIGHT,
  GROUP_ROW_HEIGHT,
  CHECKBOX_COL_SIZE,
  computeAutoFitColumnWidth,
  dynamicCellStyle,
  pinnedStyle,
  resolveColumnRuntimeSize,
  virtualRowStyle,
  TABLE_HEADER_CELL_ACTIONS,
  TABLE_GROUP_ROW_INNER,
  ACTIONS_COL_SIZE,
  getGroupSelectionState as resolveGroupSelectionState,
  toggleGroupSelection as computeGroupSelectionToggle,
} from '@/lib/tableStyles';
import {
  TableCellCopyAction,
  TableColumnHeader,
  TableSummaryFooter,
  type TableSummaryColumnSpec,
} from '@/components/ui/data-table-primitives';
import type { BoardFilters } from '@/stores/pmBoardStore';
import { buildAssignableMemberNameMap, isDeactivatedMember } from '@/lib/assignableMembers';
import { taskMemberFilterOptions, taskOwnerFilterOptions } from './task-detail/taskFilterMembers';
import { getTaskListPinnedOffsets, type TaskListPinnedOffsets } from '@/components/pm/task-detail/taskListPinnedOffsets';
import {
  getVisibleTaskListGroupOptions,
  type TaskListGroupByOption,
} from '@/components/pm/task-detail/taskListGrouping';
import { getVisibleSprintsForTaskScope } from '@/components/pm/task-detail/taskPlanningScope';
import { ACTIVE_RUN_STATUSES } from '@/components/pm/agentRunConstants';
import { toast } from 'sonner';
import { queryKeys } from '@/lib/queryKeys';
import {
  getAgentAutoRunStateChangeMessage,
  getAgentAutoRunStateChangeToastId,
  shouldNotifyAgentAutoRunStateChange,
} from '@/components/pm/agentAutoRunNotification';

const ALL_PRIORITIES: Priority[] = ['urgent', 'high', 'medium', 'low', 'none'];
const ALL_SEVERITIES: Severity[] = ['critical', 'major', 'minor', 'none'];
const LIST_AGENT_OCTAGON_POINTS = '30,2 70,2 98,30 98,70 70,98 30,98 2,70 2,30';

function TaskListLatestRunAgentBadge({
  agent,
  latestRunStatus,
}: {
  agent: Agent | null;
  latestRunStatus?: string | null;
}) {
  const isWorking = !!latestRunStatus && ACTIVE_RUN_STATUSES.has(latestRunStatus);
  const isGenericAgent = resolveAgentPersonaKey({ agent }) === 'generic';
  const statusDotClassName = latestRunStatus === 'completed'
    ? 'bg-emerald-500 dark:bg-emerald-400'
    : latestRunStatus === 'failed'
      ? 'bg-red-500 dark:bg-red-400'
      : null;

  return (
    <span className="relative block h-5 w-5 shrink-0">
      {isWorking ? (
        <>
          <svg
            viewBox="0 0 100 100"
            aria-hidden="true"
            className="absolute inset-0 h-full w-full overflow-visible motion-safe:animate-spin motion-safe:[animation-duration:2.4s]"
          >
            <polygon
              points={LIST_AGENT_OCTAGON_POINTS}
              fill="none"
              className="stroke-foreground/80"
              strokeWidth={4}
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </svg>
          <span
            className="absolute inset-[2px] overflow-hidden bg-background/95"
            style={{ clipPath: 'polygon(31% 4%, 69% 4%, 96% 31%, 96% 69%, 69% 96%, 31% 96%, 4% 69%, 4% 31%)' }}
          >
            <AgentAvatar
              agent={agent}
              className="h-full w-full rounded-none border-0 bg-transparent shadow-none"
              genericBare={isGenericAgent}
            />
          </span>
        </>
      ) : (
        <AgentAvatar
          agent={agent}
          className="h-5 w-5 rounded-none border-0 bg-transparent shadow-none"
          genericBare={isGenericAgent}
        />
      )}
      {statusDotClassName ? (
        <span
          aria-hidden="true"
          className={cn(
            'absolute bottom-0 right-0 h-2 w-2 rounded-full ring-1 ring-background',
            statusDotClassName,
          )}
        />
      ) : null}
    </span>
  );
}

const GROUP_HEADER_REPEAT_HEIGHT = HEADER_HEIGHT;

const TASK_COLUMN_ICONS: Record<string, ReactNode> = {
  displayId: <HashtagIcon />,
  name: <CheckListIcon />,
  stateName: <WorkflowSquare01Icon />,
  typeName: <Layers01Icon />,
  priority: <SignalFull01Icon />,
  priorityIcon: <SignalFull01Icon />,
  severity: <AlertCircleIcon />,
  severityIcon: <AlertCircleIcon />,
  ownerName: <UserIcon />,
  teamName: <UserGroupIcon />,
  epicName: <Target01Icon />,
  sprintName: <DashboardSpeed01Icon />,
  estimate: <ChartIncreaseIcon />,
  deadline: <Calendar03Icon />,
  labels: <Tag01Icon />,
  updatedAt: <Clock01Icon />,
};

interface TaskListViewProps {
  workspaceId: string;
  workflow: WorkflowWithStates;
  workflows?: WorkflowWithStates[];
  teams: WorkspaceTeam[];
  assignableMembers?: AssignableMember[];
  epics: EpicWithStats[];
  sprints: SprintWithStats[];
  filters?: BoardFilters;
  teamId?: string | null;
  /** When the list is scoped to a single epic, hide the redundant Epic column. */
  epicId?: string | null;
  /** When the list is scoped to a single sprint, hide the redundant Sprint column. */
  sprintId?: string | null;
  /** When provided, use these tasks instead of fetching internally. */
  externalTasks?: Task[];
  /** Disable the global create event when an external scoped query owns membership. */
  listenForCreatedTasks?: boolean;
  /** Let an embedded list shrink to its rows while retaining a bounded scroll area. */
  fitContent?: boolean;
  /** Keeps an external owner of task state in sync with inline table edits. */
  onExternalTasksChange?: (updater: TaskListTasksUpdater) => void;
  onInlineUpdateSavingChange?: (saving: boolean) => void;
  onInlineUpdateError?: (error: string | null) => void;
  onOpenTask: (task: Task) => void;
  groupBy?: TaskListGroupByOption;
  onGroupByChange?: (groupBy: TaskListGroupByOption) => void;
  showToolbar?: boolean;
  showLocalTaskControls?: boolean;
  toolbarActions?: React.ReactNode;
  footer?: React.ReactNode;
  onBulkOperationComplete?: () => void | Promise<void>;
  /** When provided, the bulk-edit trigger button portals into this element instead of rendering in the toolbar. */
  bulkTriggerContainer?: HTMLElement | null;
}

// Column accessor ID used for each group-by option
const GROUP_COLUMN_MAP: Record<TaskListGroupByOption, string | null> = {
  none: null,
  workflow_state: 'stateName',
  task_type: 'typeName',
  priority: 'priorityName',
  severity: 'severityName',
  epic: 'epicName',
  sprint: 'sprintName',
  owner: 'ownerName',
};

const HIDDEN_GROUP_COLUMNS = ['typeName', 'priorityName', 'severityName'];
const LIST_PAGE_SIZE = 50;
const GROUP_LOAD_SENTINEL_HEIGHT = 28;
const GROUPED_OVERSCAN = 4;
const FLAT_OVERSCAN = 6;
export const TASK_LIST_FILTER_ALL = '__all__';
export const TASK_LIST_FILTER_UNASSIGNED = '__unassigned__';

export type TaskListTasksUpdater = Task[] | ((tasks: Task[]) => Task[]);

export type LocalTaskFilterKey =
  | 'owner'
  | 'requester'
  | 'state'
  | 'task_type'
  | 'priority'
  | 'severity'
  | 'label'
  | 'sprint'
  | 'blocked'
  | 'blocking';

export type LocalTaskFilterValues = Record<LocalTaskFilterKey, string>;

interface LocalTaskFilterOption {
  deactivated?: boolean;
  value: string;
  label: string;
}

interface LocalTaskFilterDefinition {
  missingLabel?: string;
  key: LocalTaskFilterKey;
  label: string;
  options: LocalTaskFilterOption[];
  searchableValues?: boolean;
}

export function applyTaskListInlinePatch(tasks: Task[], taskId: string, patch: Partial<Task>): Task[] {
  return tasks.map((task) => (task.id === taskId ? { ...task, ...patch } : task));
}

export function mergeTaskListInlineUpdate(tasks: Task[], updatedTask: Task): Task[] {
  return tasks.map((task) => (task.id === updatedTask.id ? { ...task, ...updatedTask } : task));
}

export function filterTaskListLocalTasks(
  tasks: Task[],
  {
    filters,
    query,
    ownerNameMap,
    members = [],
    sprintNameMap,
    stateNameMap,
  }: {
    filters: LocalTaskFilterValues;
    query: string;
    members?: AssignableMember[];
    ownerNameMap: Map<string, string>;
    sprintNameMap: Map<string, string>;
    stateNameMap: Map<string, string>;
  },
): Task[] {
  const normalizedQuery = query.trim().toLowerCase();
  const former = new Set(members.filter(isDeactivatedMember).map(member => member.id));
  const matchesOwner = (owners: string[]) => {
    switch (filters.owner) {
      case TASK_LIST_FILTER_ALL: return true;
      case TASK_LIST_FILTER_UNASSIGNED: return owners.length === 0;
      case 'no_active_owner': return owners.every(id => former.has(id));
      case 'has_deactivated_owner': return owners.some(id => former.has(id));
      default: return owners.includes(filters.owner);
    }
  };
  return tasks.filter((task) => {
    if (!matchesOwner(task.owner_member_ids ?? [])) return false;
    if (filters.requester !== TASK_LIST_FILTER_ALL && task.requester_member_id !== filters.requester) return false;
    if (filters.state !== TASK_LIST_FILTER_ALL && task.workflow_state_id !== filters.state) return false;
    if (filters.task_type !== TASK_LIST_FILTER_ALL && task.task_type !== filters.task_type) return false;
    if (filters.priority !== TASK_LIST_FILTER_ALL && task.priority !== filters.priority) return false;
    if (filters.severity !== TASK_LIST_FILTER_ALL && task.severity !== filters.severity) return false;
    if (filters.label !== TASK_LIST_FILTER_ALL && !(task.labels ?? []).some((label) => label.id === filters.label)) return false;
    if (filters.sprint !== TASK_LIST_FILTER_ALL && task.sprint_id !== filters.sprint) return false;
    if (filters.blocked !== TASK_LIST_FILTER_ALL && String(task.blocked || task.is_blocked_by_task) !== filters.blocked) return false;
    if (filters.blocking !== TASK_LIST_FILTER_ALL && String(task.is_blocking_other_task) !== filters.blocking) return false;

    if (!normalizedQuery) return true;

    const ownerNames = (task.owner_member_ids ?? []).map((id) => ownerNameMap.get(id) ?? '');
    const labels = task.labels?.map((label) => label.name) ?? [];
    const searchableText = [
      task.display_id,
      task.task_key,
      task.name,
      TASK_TYPE_CONFIG[task.task_type]?.label,
      stateNameMap.get(task.workflow_state_id),
      task.sprint_id ? sprintNameMap.get(task.sprint_id) : '',
      ...ownerNames,
      ...labels,
    ].filter(Boolean).join(' ').toLowerCase();

    return searchableText.includes(normalizedQuery);
  });
}

function selectedLocalFilterCount(values: LocalTaskFilterValues) {
  return Object.values(values).filter((value) => value !== TASK_LIST_FILTER_ALL).length;
}

function LocalTaskFilterControls({
  definitions,
  values,
  onChange,
  onClear,
}: {
  definitions: LocalTaskFilterDefinition[];
  values: LocalTaskFilterValues;
  onChange: (key: LocalTaskFilterKey, value: string) => void;
  onClear: () => void;
}) {
  const activeKeys = new Set(definitions.filter(definition => values[definition.key] !== TASK_LIST_FILTER_ALL).map(definition => definition.key));
  const sharedValues = Object.fromEntries(definitions.map(definition => [definition.key, activeKeys.has(definition.key) ? [values[definition.key]] : []]));
  return <div className="contents">
    <PMFilterTrigger definitions={definitions.map(definition => ({ ...definition, singleSelect: true }))}
      values={sharedValues} visibleKeys={activeKeys} activeCount={activeKeys.size}
      onAdd={() => {}} onToggle={onChange} />
    {activeKeys.size > 0 && <div className="flex basis-full flex-wrap items-center gap-1.5 pt-0.5">
      {definitions.filter(definition => activeKeys.has(definition.key)).map(definition => (
        <PMFilterPill key={definition.key} definition={definition} selected={[values[definition.key]]}
          onToggle={value => onChange(definition.key, value)} onRemove={() => onChange(definition.key, TASK_LIST_FILTER_ALL)} />
      ))}
      <Button variant="ghost" size="sm" className="h-7 px-2 text-ui text-muted-foreground" onClick={onClear}>Clear all</Button>
    </div>}
  </div>;
}

const columnHelper = createColumnHelper<Task>();

function getSelectableTaskRows(rows: Row<Task>[]): Row<Task>[] {
  const selectable: Row<Task>[] = [];
  for (const row of rows) {
    if (row.getIsGrouped()) {
      if (row.getIsExpanded()) {
        selectable.push(...getSelectableTaskRows(row.subRows as Row<Task>[]));
      }
    } else {
      selectable.push(row);
    }
  }
  return selectable;
}

export function TaskListView({
  workspaceId,
  workflow,
  workflows,
  teams,
  assignableMembers = [],
  epics,
  sprints,
  filters,
  teamId,
  epicId,
  sprintId,
  externalTasks,
  listenForCreatedTasks = true,
  fitContent = false,
  onExternalTasksChange,
  onInlineUpdateSavingChange,
  onInlineUpdateError,
  onOpenTask,
  groupBy: controlledGroupBy,
  onGroupByChange,
  showToolbar = true,
  showLocalTaskControls = false,
  toolbarActions,
  footer,
  onBulkOperationComplete,
  bulkTriggerContainer,
}: TaskListViewProps) {
  const queryClient = useQueryClient();
  const workspaceSlug = useWorkspaceStore((state) => state.currentWorkspace?.slug ?? null);
  const currentWorkspaceId = useWorkspaceStore((state) => state.currentWorkspace?.id ?? '');
  const fieldVis = useTeamFieldVisibilityForTeam(workspaceId, teamId);
  const { data: automationRules } = useAutomationRulesByWorkflow(workspaceId, workflow.workflow.id);
  const automatedStateIds = useMemo(() => {
    const ids = new Set<string>();
    if (!automationRules) return ids;
    for (const rule of automationRules) {
      if (
        rule.enabled &&
        rule.trigger_type === 'task.state_entered' &&
        rule.action_type === 'start_agent_run'
      ) {
        const stateId = rule.trigger_config?.state_id;
        if (stateId) ids.add(stateId);
      }
    }
    return ids;
  }, [automationRules]);
  const teamEstimateSettings = useTeamEstimateSettings(currentWorkspaceId);
  const displayInit = useBoardDisplayStore((s) => s.init);
  const displayProps = useBoardDisplayStore((s) => s.properties);
  const includeAssociationData = useMemo(
    () => ({
      include_contacts: !!displayProps.contacts,
      include_companies: !!displayProps.companies,
      include_deals: !!displayProps.deals,
      include_support: !!displayProps.support,
    }),
    [displayProps.companies, displayProps.contacts, displayProps.deals, displayProps.support],
  );

  useEffect(() => { displayInit(workspaceId); }, [workspaceId, displayInit]);

  const isExternal = externalTasks !== undefined;
  const [tasks, setTasks] = useState<Task[]>(externalTasks ?? []);
  const [loading, setLoading] = useState(!isExternal);
  const [loadingMore, setLoadingMore] = useState(false);
  const [hasMore, setHasMore] = useState(false);
  const [currentPage, setCurrentPage] = useState(1);
  const [uncontrolledGroupBy, setUncontrolledGroupBy] = useState<TaskListGroupByOption>('workflow_state');
  const groupBy = controlledGroupBy ?? uncontrolledGroupBy;
  const setGroupBy = onGroupByChange ?? setUncontrolledGroupBy;
  const [expanded, setExpanded] = useState<ExpandedState>(true);
  const parentRef = useRef<HTMLDivElement>(null);
  const tableSurfaceRef = useTableSurface(parentRef);
  const headerRef = useRef<HTMLDivElement>(null);
  const [sorting, setSorting] = useState<SortingState>([]);
  const [columnSizing, setColumnSizing] = useState<ColumnSizingState>({});
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({});
  const columnSizingVersion = useMemo(() => JSON.stringify(columnSizing), [columnSizing]);
  const [allLabels, setAllLabels] = useState<Label[]>([]);
  const [taskSearchQuery, setTaskSearchQuery] = useState('');
  const [ownerFilter, setOwnerFilter] = useState(TASK_LIST_FILTER_ALL);
  const [requesterFilter, setRequesterFilter] = useState(TASK_LIST_FILTER_ALL);
  const [stateFilter, setStateFilter] = useState(TASK_LIST_FILTER_ALL);
  const [typeFilter, setTypeFilter] = useState(TASK_LIST_FILTER_ALL);
  const [priorityFilter, setPriorityFilter] = useState(TASK_LIST_FILTER_ALL);
  const [severityFilter, setSeverityFilter] = useState(TASK_LIST_FILTER_ALL);
  const [labelFilter, setLabelFilter] = useState(TASK_LIST_FILTER_ALL);
  const [sprintFilter, setSprintFilter] = useState(TASK_LIST_FILTER_ALL);
  const [blockedFilter, setBlockedFilter] = useState(TASK_LIST_FILTER_ALL);
  const [blockingFilter, setBlockingFilter] = useState(TASK_LIST_FILTER_ALL);
  const { data: agents = [] } = useAgents(workspaceId);
  const pendingInlineUpdatesRef = useRef(0);

  // Per-group pagination state (for workflow_state grouping)
  const [groupHasMore, setGroupHasMore] = useState<Map<string, { hasMore: boolean; total: number; loaded: number }>>(new Map());
  const [groupLoadingId, setGroupLoadingId] = useState<string | null>(null);
  const groupLoadingRef = useRef(false);
  const isPerGroupMode = groupBy === 'workflow_state' && !isExternal;
  const onOpenTaskRef = useRef(onOpenTask);
  const lastClickedTaskIdRef = useRef<string | null>(null);
  const checkboxShiftKeyRef = useRef(false);

  useEffect(() => {
    onOpenTaskRef.current = onOpenTask;
  }, [onOpenTask]);

  const handleOpenTask = useCallback((task: Task) => {
    onOpenTaskRef.current(task);
  }, []);

  useEffect(() => {
    pmLabelService.list(workspaceId).then((r) => { if (r.data) setAllLabels(r.data); });
  }, [workspaceId]);

  useEffect(() => {
    if (!listenForCreatedTasks) return;
    const handleTaskCreated = (event: Event) => {
      const created = (event as CustomEvent<{ task?: Task }>).detail?.task;
      if (!created) return;
      if (created.workspace_id !== workspaceId) return;
      if (created.workflow_id !== workflow.workflow.id) return;
      if (teamId && created.team_id !== teamId) return;
      setTasks((current) => (
        current.some((candidate) => candidate.id === created.id)
          ? current
          : [created, ...current]
      ));
    };
    window.addEventListener('task-created', handleTaskCreated);
    return () => window.removeEventListener('task-created', handleTaskCreated);
  }, [listenForCreatedTasks, workspaceId, workflow.workflow.id, teamId]);

  // Build lookup maps
  const availableWorkflows = useMemo(
    () => (workflows && workflows.length > 0 ? workflows : [workflow]),
    [workflow, workflows],
  );
  const statesByWorkflowId = useMemo(() => {
    const map = new Map<string, WorkflowWithStates['states']>();
    for (const wf of availableWorkflows) {
      map.set(wf.workflow.id, wf.states);
    }
    return map;
  }, [availableWorkflows]);
  const stateMap = useMemo(() => {
    const stateNameCounts = new Map<string, number>();
    for (const wf of availableWorkflows) {
      for (const s of wf.states) {
        stateNameCounts.set(s.name, (stateNameCounts.get(s.name) ?? 0) + 1);
      }
    }

    const map = new Map<string, { name: string; stateType: string; groupLabel: string; position: number }>();
    for (const wf of availableWorkflows) {
      for (const s of wf.states) {
        const duplicateName = (stateNameCounts.get(s.name) ?? 0) > 1;
        map.set(s.id, {
          name: s.name,
          stateType: s.state_type,
          groupLabel: duplicateName ? `${s.name} · ${wf.workflow.name}` : s.name,
          position: s.position,
        });
      }
    }
    return map;
  }, [availableWorkflows]);

  const assignableMemberMap = useMemo(
    () => buildAssignableMemberNameMap(assignableMembers),
    [assignableMembers],
  );
  const ownerNameMap = assignableMemberMap;
  const agentById = useMemo(
    () => new Map(agents.map((agent) => [agent.id, agent])),
    [agents],
  );

  const teamMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const t of teams) {
      map.set(t.id, t.name);
    }
    return map;
  }, [teams]);

  const epicMap = useMemo(() => {
    const map = new Map<string, EpicWithStats['epic']>();
    for (const e of epics) {
      map.set(e.epic.id, e.epic);
    }
    return map;
  }, [epics]);

  const sprintMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const i of sprints) {
      map.set(i.sprint.id, i.sprint.name);
    }
    return map;
  }, [sprints]);

  const estimateSettingsByTeamId = useMemo(() => {
    const map = new Map<string, TeamEstimateSettings>();
    for (const settings of teamEstimateSettings) {
      map.set(settings.team_id, settings);
    }
    return map;
  }, [teamEstimateSettings]);

  const taskListStateOptions = useMemo(() => {
    return workflow.states
      .map((state) => ({
        id: state.id,
        name: state.name,
        position: state.position,
      }))
      .sort((a, b) => a.position - b.position || a.name.localeCompare(b.name));
  }, [workflow.states]);

  const taskListTypeOptions = useMemo(() => {
    return (['feature', 'bug', 'chore'] as const)
      .map((type) => ({ value: type, label: TASK_TYPE_CONFIG[type].label }));
  }, []);

  const taskListPriorityOptions = useMemo(() => {
    return ALL_PRIORITIES
      .map((priority) => ({ value: priority, label: PRIORITY_CONFIG[priority].label }));
  }, []);

  const taskListSeverityOptions = useMemo(() => {
    return ALL_SEVERITIES
      .map((severity) => ({ value: severity, label: SEVERITY_CONFIG[severity].label }));
  }, []);

  const taskListLabelOptions = useMemo(() => {
    return allLabels
      .map((label) => ({ value: label.id, label: label.name }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [allLabels]);

  const taskListSprintOptions = useMemo(() => {
    return getVisibleSprintsForTaskScope(sprints, { listTeamId: teamId })
      .map((item) => ({ id: item.sprint.id, name: item.sprint.name }))
      .sort((a, b) => a.name.localeCompare(b.name));
  }, [sprints, teamId]);

  const localTaskFilterDefinitions = useMemo<LocalTaskFilterDefinition[]>(() => {
    return [
      {
        key: 'owner',
        label: 'Owner',
        options: taskOwnerFilterOptions(assignableMembers, TASK_LIST_FILTER_UNASSIGNED),
        missingLabel: 'Unknown owner',
        searchableValues: true,
      },
      {
        key: 'requester',
        label: 'Requester',
        options: taskMemberFilterOptions(assignableMembers),
        missingLabel: 'Unknown requester',
        searchableValues: true,
      },
      {
        key: 'state',
        label: 'State',
        options: taskListStateOptions.map((state) => ({ value: state.id, label: state.name })),
        searchableValues: true,
      },
      {
        key: 'task_type',
        label: 'Type',
        options: taskListTypeOptions,
      },
      {
        key: 'priority',
        label: 'Priority',
        options: taskListPriorityOptions,
      },
      {
        key: 'severity',
        label: 'Severity',
        options: taskListSeverityOptions,
      },
      {
        key: 'label',
        label: 'Label',
        options: taskListLabelOptions,
        searchableValues: true,
      },
      {
        key: 'sprint',
        label: 'Sprint',
        options: taskListSprintOptions.map((sprint) => ({ value: sprint.id, label: sprint.name })),
        searchableValues: true,
      },
      {
        key: 'blocked',
        label: 'Blocked',
        options: [
          { value: 'true', label: 'Blocked' },
          { value: 'false', label: 'Not blocked' },
        ],
      },
      {
        key: 'blocking',
        label: 'Blocking',
        options: [
          { value: 'true', label: 'Blocking others' },
          { value: 'false', label: 'Not blocking others' },
        ],
      },
    ];
  }, [
    taskListLabelOptions,
    assignableMembers,
    taskListPriorityOptions,
    taskListSeverityOptions,
    taskListSprintOptions,
    taskListStateOptions,
    taskListTypeOptions,
  ]);

  const localTaskFilterValues = useMemo<LocalTaskFilterValues>(
    () => ({
      owner: ownerFilter,
      requester: requesterFilter,
      state: stateFilter,
      task_type: typeFilter,
      priority: priorityFilter,
      severity: severityFilter,
      label: labelFilter,
      sprint: sprintFilter,
      blocked: blockedFilter,
      blocking: blockingFilter,
    }),
    [blockedFilter, blockingFilter, labelFilter, ownerFilter, priorityFilter, requesterFilter, severityFilter, sprintFilter, stateFilter, typeFilter],
  );

  const handleLocalTaskFilterChange = useCallback((key: LocalTaskFilterKey, value: string) => {
    if (key === 'owner') setOwnerFilter(value);
    if (key === 'requester') setRequesterFilter(value);
    if (key === 'state') setStateFilter(value);
    if (key === 'task_type') setTypeFilter(value);
    if (key === 'priority') setPriorityFilter(value);
    if (key === 'severity') setSeverityFilter(value);
    if (key === 'label') setLabelFilter(value);
    if (key === 'sprint') setSprintFilter(value);
    if (key === 'blocked') setBlockedFilter(value);
    if (key === 'blocking') setBlockingFilter(value);
  }, []);

  useEffect(() => {
    if (!fieldVis.task_type && typeFilter !== TASK_LIST_FILTER_ALL) setTypeFilter(TASK_LIST_FILTER_ALL);
    if (!fieldVis.priority && priorityFilter !== TASK_LIST_FILTER_ALL) setPriorityFilter(TASK_LIST_FILTER_ALL);
    if (!fieldVis.severity && severityFilter !== TASK_LIST_FILTER_ALL) setSeverityFilter(TASK_LIST_FILTER_ALL);
    if (!fieldVis.labels && labelFilter !== TASK_LIST_FILTER_ALL) setLabelFilter(TASK_LIST_FILTER_ALL);
    if ((!fieldVis.sprint || sprintId) && sprintFilter !== TASK_LIST_FILTER_ALL) setSprintFilter(TASK_LIST_FILTER_ALL);
  }, [fieldVis.labels, fieldVis.priority, fieldVis.severity, fieldVis.sprint, fieldVis.task_type, labelFilter, priorityFilter, severityFilter, sprintFilter, sprintId, typeFilter]);

  const hasLocalTaskFilters =
    taskSearchQuery.trim() !== '' ||
    selectedLocalFilterCount(localTaskFilterValues) > 0;

  const stateNameMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const [id, state] of stateMap.entries()) {
      map.set(id, state.groupLabel || state.name);
    }
    return map;
  }, [stateMap]);

  const filteredTasks = useMemo(() => {
    if (!showLocalTaskControls || !hasLocalTaskFilters) return tasks;
    return filterTaskListLocalTasks(tasks, {
      filters: localTaskFilterValues,
      members: assignableMembers,
      query: taskSearchQuery,
      ownerNameMap,
      sprintNameMap: sprintMap,
      stateNameMap,
    });
  }, [assignableMembers, hasLocalTaskFilters, localTaskFilterValues, ownerNameMap, showLocalTaskControls, sprintMap, stateNameMap, taskSearchQuery, tasks]);

  const clearLocalTaskFieldFilters = useCallback(() => {
    setOwnerFilter(TASK_LIST_FILTER_ALL);
    setRequesterFilter(TASK_LIST_FILTER_ALL);
    setStateFilter(TASK_LIST_FILTER_ALL);
    setTypeFilter(TASK_LIST_FILTER_ALL);
    setPriorityFilter(TASK_LIST_FILTER_ALL);
    setSeverityFilter(TASK_LIST_FILTER_ALL);
    setLabelFilter(TASK_LIST_FILTER_ALL);
    setSprintFilter(TASK_LIST_FILTER_ALL);
    setBlockedFilter(TASK_LIST_FILTER_ALL);
    setBlockingFilter(TASK_LIST_FILTER_ALL);
  }, []);

  // ── Flat pagination (non-state grouping) ──
  const fetchTasksFlat = useCallback(async (page = 1, append = false) => {
    if (isExternal) return;
    if (page === 1) setLoading(true);
    else setLoadingMore(true);
    const apiFilters: Record<string, string | number | boolean | undefined> = {
      per_page: LIST_PAGE_SIZE,
      page,
      workflow_id: workflow.workflow.id,
      archived: false,
      ...filters,
    };
    if (teamId) apiFilters.team_id = teamId;
    Object.assign(apiFilters, includeAssociationData);

    const res = await pmTaskService.list(workspaceId, apiFilters as Record<string, string>);
    if (res.data) {
      const incoming = res.data.data;
      setTasks((prev) => append ? [...prev, ...incoming] : incoming);
      setHasMore(page < res.data.total_pages);
      setCurrentPage(page);
    }
    setLoading(false);
    setLoadingMore(false);
  }, [workspaceId, workflow.workflow.id, filters, teamId, isExternal, includeAssociationData]);

  // ── Per-state pagination (workflow_state grouping) ──
  const fetchTasksByState = useCallback(async () => {
    if (isExternal) return;
    setLoading(true);
    const boardFilters: Record<string, string | undefined> = {};
    if (filters) {
      for (const [k, v] of Object.entries(filters)) {
        if (v !== undefined && v !== null && v !== '') boardFilters[k] = String(v);
      }
    }
    if (teamId) boardFilters.team_id = teamId;

    const res = await pmTaskService.listBoard(workspaceId, workflow.workflow.id, boardFilters, LIST_PAGE_SIZE, includeAssociationData);
    if (res.data) {
      const allTasks: Task[] = [];
      const perGroup = new Map<string, { hasMore: boolean; total: number; loaded: number }>();
      for (const col of res.data) {
        allTasks.push(...col.tasks);
        perGroup.set(col.state.id, {
          hasMore: col.has_more,
          total: col.task_count,
          loaded: col.tasks.length,
        });
      }
      setTasks(allTasks);
      setGroupHasMore(perGroup);
      setHasMore(false); // disable global load more
    }
    setLoading(false);
  }, [workspaceId, workflow.workflow.id, filters, teamId, isExternal, includeAssociationData]);

  // Load more tasks for a specific state group
  const loadMoreForGroup = useCallback(async (stateId: string) => {
    const info = groupHasMore.get(stateId);
    if (!info?.hasMore || groupLoadingRef.current) return;
    groupLoadingRef.current = true;
    setGroupLoadingId(stateId);

    const boardFilters: Record<string, string | undefined> = {};
    if (filters) {
      for (const [k, v] of Object.entries(filters)) {
        if (v !== undefined && v !== null && v !== '') boardFilters[k] = String(v);
      }
    }
    if (teamId) boardFilters.team_id = teamId;

    const res = await pmTaskService.listBoardColumn(workspaceId, stateId, info.loaded, LIST_PAGE_SIZE, boardFilters, includeAssociationData);
    if (res.data) {
      const newTasks = res.data.tasks;
      const newTotal = res.data.total;
      const newLoaded = info.loaded + newTasks.length;

      // Insert new tasks after the last existing task of this state
      setTasks((prev) => {
        let lastStateIdx = -1;
        for (let i = 0; i < prev.length; i++) {
          if (prev[i].workflow_state_id === stateId) lastStateIdx = i;
        }
        const result = [...prev];
        if (lastStateIdx >= 0) {
          result.splice(lastStateIdx + 1, 0, ...newTasks);
        } else {
          result.push(...newTasks);
        }
        return result;
      });

      setGroupHasMore((prev) => {
        const next = new Map(prev);
        next.set(stateId, {
          hasMore: newLoaded < newTotal,
          total: newTotal,
          loaded: newLoaded,
        });
        return next;
      });
    }
    setGroupLoadingId(null);
    groupLoadingRef.current = false;
  }, [workspaceId, filters, teamId, groupHasMore, includeAssociationData]);

  const loadMore = useCallback(() => {
    if (!loadingMore && hasMore) {
      fetchTasksFlat(currentPage + 1, true);
    }
  }, [fetchTasksFlat, currentPage, loadingMore, hasMore]);

  // Fetch on mount and when dependencies change
  useEffect(() => {
    if (isExternal) return;
    const refresh = () => {
      if (isPerGroupMode) void fetchTasksByState();
      else void fetchTasksFlat(1, false);
    };
    refresh();
    // A handoff can change many assignments and the results of owner filters.
    window.addEventListener('workspace_member-updated', refresh);
    return () => window.removeEventListener('workspace_member-updated', refresh);
  }, [isExternal, isPerGroupMode, fetchTasksByState, fetchTasksFlat]);

  // Sync external tasks when they change
  useEffect(() => {
    if (isExternal && externalTasks) setTasks(externalTasks);
  }, [isExternal, externalTasks]);

  const applyTasksUpdate = useCallback(
    (updater: TaskListTasksUpdater) => {
      setTasks(updater);
      onExternalTasksChange?.(updater);
    },
    [onExternalTasksChange],
  );

  const beginInlineUpdate = useCallback(() => {
    pendingInlineUpdatesRef.current += 1;
    if (pendingInlineUpdatesRef.current === 1) {
      onInlineUpdateSavingChange?.(true);
    }
    onInlineUpdateError?.(null);
  }, [onInlineUpdateError, onInlineUpdateSavingChange]);

  const endInlineUpdate = useCallback(() => {
    pendingInlineUpdatesRef.current = Math.max(pendingInlineUpdatesRef.current - 1, 0);
    if (pendingInlineUpdatesRef.current === 0) {
      onInlineUpdateSavingChange?.(false);
    }
  }, [onInlineUpdateSavingChange]);

  // Optimistic inline update with rollback on failure
  const updateTaskField = useCallback(
    async (taskId: string, patch: Partial<Task>) => {
      const previousTask = tasks.find((task) => task.id === taskId) ?? null;
      applyTasksUpdate((current) => applyTaskListInlinePatch(current, taskId, patch));
      const apiPatch = { ...patch };
      delete apiPatch.epic_name;
      delete apiPatch.labels;
      beginInlineUpdate();
      try {
        const { data, error } = await pmTaskService.update(workspaceId, taskId, apiPatch);
        if (error) {
          if (previousTask) {
            applyTasksUpdate((current) => mergeTaskListInlineUpdate(current, previousTask));
          }
          onInlineUpdateError?.(error);
        } else if (data?.task) {
          applyTasksUpdate((current) => mergeTaskListInlineUpdate(current, data.task));
        }
        if (!error && patch.workflow_state_id !== undefined) {
          const previousStateId = previousTask?.workflow_state_id;
          if (shouldNotifyAgentAutoRunStateChange({
            fromStateId: previousStateId,
            toStateId: patch.workflow_state_id,
            automatedStateIds,
          })) {
            const stateName = workflow.states.find((state) => state.id === patch.workflow_state_id)?.name ?? 'this state';
            toast.info(getAgentAutoRunStateChangeMessage(stateName), { id: getAgentAutoRunStateChangeToastId(patch.workflow_state_id) });
          }
        }
      } finally {
        endInlineUpdate();
      }
    },
    [
      workspaceId,
      automatedStateIds,
      workflow.states,
      applyTasksUpdate,
      beginInlineUpdate,
      endInlineUpdate,
      onInlineUpdateError,
      tasks,
    ],
  );

  const handleRowCheckboxToggle = useCallback((taskId: string, checked: boolean, shiftKey: boolean) => {
    setRowSelection((current) => {
      const next = { ...current };
      const currentIndex = tasks.findIndex((task) => task.id === taskId);
      const previousIndex = lastClickedTaskIdRef.current
        ? tasks.findIndex((task) => task.id === lastClickedTaskIdRef.current)
        : -1;

      if (shiftKey && previousIndex >= 0 && currentIndex >= 0) {
        const start = Math.min(previousIndex, currentIndex);
        const end = Math.max(previousIndex, currentIndex);
        for (const task of tasks.slice(start, end + 1)) {
          if (checked) next[task.id] = true;
          else delete next[task.id];
        }
      } else if (checked) {
        next[taskId] = true;
      } else {
        delete next[taskId];
      }

      return next;
    });
    lastClickedTaskIdRef.current = taskId;
  }, [tasks]);

  const clearSelection = useCallback(() => {
    setRowSelection({});
    lastClickedTaskIdRef.current = null;
  }, []);

  useEffect(() => {
    const taskIds = new Set(tasks.map((task) => task.id));
    setRowSelection((current) => {
      const next = Object.fromEntries(
        Object.entries(current).filter(([id, selected]) => selected && taskIds.has(id)),
      );
      return Object.keys(next).length === Object.keys(current).length ? current : next;
    });
  }, [tasks]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') clearSelection();
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [clearSelection]);

  // Listen for task events (only for self-fetching mode)
  useEffect(() => {
    if (isExternal) return;
    const handleDeleted = (event: Event) => {
      const detail = (event as CustomEvent)?.detail;
      const taskId = detail?.entity_id as string | undefined;
      if (!taskId) return;
      setTasks((current) => current.filter((s) => s.id !== taskId));
    };

    const handleUpdated = async (event: Event) => {
      const detail = (event as CustomEvent)?.detail;
      const taskId = detail?.entity_id as string | undefined;
      if (!taskId) return;

      let shouldPatch = false;
      setTasks((current) => {
        shouldPatch = current.some((s) => s.id === taskId);
        return current;
      });
      if (!shouldPatch) return;

      const res = await pmTaskService.get(workspaceId, taskId);
      if (!res.data?.task) return;
      const taskDetail = res.data!;
      const merged: Task = {
        ...taskDetail.task,
        labels: taskDetail.labels,
        epic_name: taskDetail.epic_name ?? taskDetail.task.epic_name,
        sprint_name: taskDetail.sprint_name ?? taskDetail.task.sprint_name,
      };
      setTasks((current) =>
        current.map((s) => (
          s.id === taskId
            ? {
                ...merged,
                contacts: s.contacts,
                companies: s.companies,
                deals: s.deals,
                support_conversations: s.support_conversations,
              }
            : s
        )),
      );
    };

    window.addEventListener('task-deleted', handleDeleted);
    window.addEventListener('task-updated', handleUpdated);

    return () => {
      window.removeEventListener('task-deleted', handleDeleted);
      window.removeEventListener('task-updated', handleUpdated);
    };
  }, [isExternal, workspaceId]);

  const nameColumnSize = useMemo(
    () =>
      computeAutoFitColumnWidth(
        filteredTasks.map((t) => t.name),
        { minWidth: 220, maxWidth: 440, extraPx: 74 },
      ),
    [filteredTasks],
  );

  // Table columns
  const tableColumns = useMemo(
    () => [
      columnHelper.display({
        id: 'select',
        size: CHECKBOX_COL_SIZE,
        enableGrouping: false,
        enableSorting: false,
        enableResizing: false,
        header: ({ table }) => {
          const selectableRows = getSelectableTaskRows(table.getRowModel().rows as Row<Task>[]);
          const selectedCount = selectableRows.filter((row) => row.getIsSelected()).length;
          const checked = selectedCount === 0
            ? false
            : selectedCount === selectableRows.length ? true : 'indeterminate';

          return (
            <Checkbox
              checked={checked}
              onCheckedChange={(value) => {
                const shouldSelect = value === true;
                setRowSelection((current) => {
                  const next = { ...current };
                  for (const row of selectableRows) {
                    if (shouldSelect) next[row.id] = true;
                    else delete next[row.id];
                  }
                  return next;
                });
              }}
              aria-label="Select all tasks"
              onClick={(event) => event.stopPropagation()}
            />
          );
        },
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            onMouseDown={(event) => {
              checkboxShiftKeyRef.current = event.shiftKey;
            }}
            onCheckedChange={(value) => {
              handleRowCheckboxToggle(row.original.id, value === true, checkboxShiftKeyRef.current);
              checkboxShiftKeyRef.current = false;
            }}
            onClick={(event) => event.stopPropagation()}
            aria-label={`Select ${row.original.task_key}`}
          />
        ),
      }),
      columnHelper.accessor('task_key', {
        id: 'displayId',
        header: 'ID',
        size: 92,
        cell: (info) => {
          const val = info.getValue();
          return (
            <>
              <span className="truncate font-mono text-table text-muted-foreground">{val}</span>
              <TableCellCopyAction value={val} label="Copy task ID" />
            </>
          );
        },
      }),
      columnHelper.accessor('name', {
        id: 'name',
        header: 'Name',
        size: nameColumnSize,
        enableGrouping: false,
        cell: (info) => (
          <>
            <button
              type="button"
              className={`flex min-w-0 max-w-full cursor-pointer items-center gap-1.5 rounded-md px-1 py-0.5 -ml-1 text-left ${TABLE_NAME_TEXT} hover:text-primary transition-colors hover:bg-muted/80`}
              onClick={(e) => {
                e.stopPropagation();
                handleOpenTask(info.row.original);
              }}
            >
              {fieldVis.task_type && displayProps.task_type ? (
                <TaskListTaskTypeIcon taskType={info.row.original.task_type} className="h-[18px] w-[18px] shrink-0" />
              ) : null}
              {info.row.original.recurring_template_id ? (
                <span className="inline-flex items-center gap-1 rounded-md border border-sky-200 bg-sky-50 px-1.5 py-0 text-[10px] text-sky-700 dark:border-sky-900/60 dark:bg-sky-950/30 dark:text-sky-200">
                  <TaskListRecurringIcon className="h-2.5 w-2.5 shrink-0" />
                  <span className="truncate">
                    {info.row.original.recurring_occurrence_number ? `Recurring #${info.row.original.recurring_occurrence_number}` : 'Recurring'}
                  </span>
                </span>
              ) : null}
              <span className="min-w-0 truncate">{info.getValue()}</span>
              {info.row.original.latest_run_agent_id && (
                <TaskListLatestRunAgentBadge
                  agent={agentById.get(info.row.original.latest_run_agent_id) ?? null}
                  latestRunStatus={info.row.original.latest_run_status}
                />
              )}
            </button>
            <TableCellCopyAction value={info.getValue()} label="Copy task title" />
          </>
        ),
      }),
      // Group by state identity, not state name, because different workflows can
      // have separate states with the same visible label and independent order.
      columnHelper.accessor(
        (row) => row.workflow_state_id,
        {
          id: 'stateName',
          header: 'State',
          size: 190,
          sortingFn: (a, b) => {
            const aState = stateMap.get(a.original.workflow_state_id);
            const bState = stateMap.get(b.original.workflow_state_id);
            const labelCompare = (aState?.groupLabel ?? '').localeCompare(bState?.groupLabel ?? '');
            if (labelCompare !== 0) return labelCompare;
            return (aState?.position ?? 0) - (bState?.position ?? 0);
          },
          cell: (info) => (
            <InlineStateCell
              task={info.row.original}
              states={statesByWorkflowId.get(info.row.original.workflow_id) ?? workflow.states}
              stateMap={stateMap}
              onUpdate={updateTaskField}
            />
          ),
        }
      ),
      columnHelper.accessor('priority', {
        id: 'priorityIcon',
        header: 'Priority',
        size: 130,
        enableGrouping: false,
        cell: (info) => (
          <InlinePriorityCell
            task={info.row.original}
            onUpdate={updateTaskField}
          />
        ),
      }),
      columnHelper.accessor('severity', {
        id: 'severityIcon',
        header: 'Severity',
        size: 130,
        enableGrouping: false,
        cell: (info) => (
          <InlineSeverityCell
            task={info.row.original}
            onUpdate={updateTaskField}
          />
        ),
      }),
      columnHelper.accessor('estimate', {
        id: 'estimate',
        header: 'Estimate',
        size: 100,
        enableGrouping: false,
        cell: (info) => (
          <InlineEstimateCell
            task={info.row.original}
            estimateSettings={info.row.original.team_id ? estimateSettingsByTeamId.get(info.row.original.team_id) ?? null : null}
            onUpdate={updateTaskField}
          />
        ),
      }),
      columnHelper.accessor(
        (row) => {
          const ownerKeys = row.owner_member_ids ?? [];
          return ownerKeys.length > 0
            ? ownerKeys.map((ownerKey) => ownerNameMap.get(ownerKey) ?? 'Unknown').join(', ')
            : 'Unassigned';
        },
        {
          id: 'ownerName',
          header: 'Owner',
          size: 200,
          cell: (info) => (
            <InlineOwnerCell
              task={info.row.original}
              assignableMembers={assignableMembers}
              ownerNameMap={ownerNameMap}
              onUpdate={updateTaskField}
            />
          ),
        }
      ),
      columnHelper.accessor(
        (row) => (row.team_id ? teamMap.get(row.team_id) ?? 'Unknown' : 'No Team'),
        {
          id: 'teamName',
          header: 'Team',
          size: 180,
          cell: (info) => (
            <InlineTeamCell
              task={info.row.original}
              teams={teams}
              teamMap={teamMap}
              onUpdate={updateTaskField}
            />
          ),
        }
      ),
      columnHelper.accessor(
        (row) => (row.epic_id ? epicMap.get(row.epic_id)?.name ?? row.epic_name ?? 'Unknown' : 'No Epic'),
        {
          id: 'epicName',
          header: 'Epic',
          size: 200,
          cell: (info) => (
            <InlineEpicCell
              task={info.row.original}
              epicMap={epicMap}
              onUpdate={updateTaskField}
            />
          ),
        }
      ),
      columnHelper.accessor(
        (row) => (row.sprint_id ? sprintMap.get(row.sprint_id) ?? 'Unknown' : 'No Sprint'),
        {
          id: 'sprintName',
          header: 'Sprint',
          size: 190,
          cell: (info) => (
            <InlineSprintCell
              task={info.row.original}
              taskTeamId={info.row.original.team_id}
              listTeamId={teamId}
              sprints={sprints}
              sprintMap={sprintMap}
              onUpdate={updateTaskField}
            />
          ),
        }
      ),
      columnHelper.display({
        id: 'contacts',
        header: 'Contacts',
        size: 220,
        enableGrouping: false,
        enableSorting: false,
        cell: (info) => <InlineAssociationListCell items={info.row.original.contacts} emptyLabel="No contacts" />,
      }),
      columnHelper.display({
        id: 'companies',
        header: 'Companies',
        size: 220,
        enableGrouping: false,
        enableSorting: false,
        cell: (info) => <InlineAssociationListCell items={info.row.original.companies} emptyLabel="No companies" />,
      }),
      columnHelper.display({
        id: 'deals',
        header: 'Deals',
        size: 220,
        enableGrouping: false,
        enableSorting: false,
        cell: (info) => <InlineAssociationListCell items={info.row.original.deals} emptyLabel="No deals" />,
      }),
      columnHelper.display({
        id: 'support',
        header: 'Support',
        size: 220,
        enableGrouping: false,
        enableSorting: false,
        cell: (info) => <InlineAssociationListCell items={info.row.original.support_conversations} emptyLabel="No tickets" />,
      }),
      columnHelper.accessor(
        (row) => (row.task_type ? TASK_TYPE_CONFIG[row.task_type].label : 'Unknown'),
        {
          id: 'typeName',
          header: 'Type',
          size: 0,
          enableHiding: true,
          cell: () => null,
        }
      ),
      columnHelper.accessor(
        (row) => PRIORITY_CONFIG[row.priority].label,
        {
          id: 'priorityName',
          header: 'Priority Group',
          size: 0,
          enableHiding: true,
          cell: () => null,
        }
      ),
      columnHelper.accessor(
        (row) => SEVERITY_CONFIG[row.severity].label,
        {
          id: 'severityName',
          header: 'Severity Group',
          size: 0,
          enableHiding: true,
          cell: () => null,
        }
      ),
      columnHelper.accessor('deadline', {
        id: 'deadline',
        header: 'Deadline',
        size: 150,
        enableGrouping: false,
        cell: (info) => (
          <InlineDeadlineCell
            task={info.row.original}
            onUpdate={updateTaskField}
          />
        ),
      }),
      columnHelper.display({
        id: 'labels',
        header: 'Labels',
        size: 260,
        enableGrouping: false,
        enableSorting: false,
        cell: (info) => (
          <InlineLabelsCell
            task={info.row.original}
            workspaceId={workspaceId}
            allLabels={allLabels}
            onLabelsChange={setAllLabels}
            setTasks={setTasks}
          />
        ),
      }),
      columnHelper.accessor('updated_at', {
        id: 'updatedAt',
        header: 'Last Updated',
        size: 120,
        enableGrouping: false,
        cell: (info) => {
          const val = info.getValue();
          if (!val) return null;
          return (
            <span className="text-table text-muted-foreground whitespace-nowrap">
              {format(parseISO(val), 'MMM d')}
            </span>
          );
        },
      }),
      columnHelper.display({
        id: 'actions',
        header: '',
        size: ACTIONS_COL_SIZE,
        enableGrouping: false,
        enableSorting: false,
        enableResizing: false,
        cell: (info) => (
            <InlineActionsCell
              task={info.row.original}
              workspaceId={workspaceId}
              workspaceSlug={workspaceSlug}
              automatedStateIds={automatedStateIds}
              onOpenTask={handleOpenTask}
              setTasks={setTasks}
            />
          ),
        }),
    ],
    [nameColumnSize, stateMap, statesByWorkflowId, ownerNameMap, teamMap, epicMap, sprintMap, estimateSettingsByTeamId, handleOpenTask, workflow.states, assignableMembers, teams, epics, sprints, updateTaskField, allLabels, workspaceId, workspaceSlug, fieldVis.task_type, displayProps.task_type, agentById, handleRowCheckboxToggle]
  );

  // Team-level disabled keys (for hiding toggles in display menu)
  const teamDisabledKeys = useMemo(() => {
    const keys = new Set<DisplayPropertyKey>();
    // Team-level field visibility
    if (!fieldVis.priority) keys.add('priority');
    if (!fieldVis.severity) keys.add('severity');
    if (!fieldVis.task_type) keys.add('task_type');
    if (!fieldVis.estimate) keys.add('estimate');
    if (!fieldVis.epic) keys.add('epic');
    if (!fieldVis.sprint) keys.add('sprint');
    if (!fieldVis.due_date) keys.add('due_date');
    if (!fieldVis.labels) keys.add('labels');
    if (teamId) keys.add('team');
    // Context scoping: hide columns that are redundant in the current view
    if (epicId) keys.add('epic');
    if (sprintId) keys.add('sprint');
    // CRM columns are not useful inside epic/sprint detail views
    if (epicId || sprintId) {
      keys.add('contacts');
      keys.add('companies');
      keys.add('deals');
      keys.add('support');
    }
    return keys;
  }, [fieldVis, teamId, epicId, sprintId]);

  const visibleGroupOptions = useMemo(
    () =>
      getVisibleTaskListGroupOptions(
        {
          task_type: fieldVis.task_type,
          priority: fieldVis.priority,
          severity: fieldVis.severity,
          epic: fieldVis.epic,
          sprint: fieldVis.sprint,
        },
        { epicId: epicId ?? undefined, sprintId: sprintId ?? undefined },
      ),
    [fieldVis.epic, fieldVis.priority, fieldVis.severity, fieldVis.sprint, fieldVis.task_type, epicId, sprintId],
  );

  useEffect(() => {
    if (visibleGroupOptions.some((option) => option.value === groupBy)) {
      return;
    }
    setGroupBy('workflow_state');
  }, [groupBy, setGroupBy, visibleGroupOptions]);

  const columnVisibility = useMemo(() => {
    const vis: Record<string, boolean> = {};
    for (const c of HIDDEN_GROUP_COLUMNS) vis[c] = false;
    // Team-level visibility (overrides everything)
    if (!fieldVis.priority) { vis['priorityIcon'] = false; vis['priorityName'] = false; }
    if (!fieldVis.severity) { vis['severityIcon'] = false; vis['severityName'] = false; }
    if (!fieldVis.task_type) { vis['typeName'] = false; }
    if (!fieldVis.estimate) vis['estimate'] = false;
    if (!fieldVis.epic) vis['epicName'] = false;
    if (!fieldVis.sprint) vis['sprintName'] = false;
    if (!fieldVis.due_date) vis['deadline'] = false;
    if (!fieldVis.labels) vis['labels'] = false;
    if (teamId) vis['teamName'] = false;
    // Context-scoping: when the list lives inside a specific epic/sprint, the
    // corresponding column is the same value for every row and adds only noise.
    if (epicId) vis['epicName'] = false;
    if (sprintId) vis['sprintName'] = false;
    // User-level display preferences (only hides columns the team allows)
    if (!displayProps.state) vis['stateName'] = false;
    if (!displayProps.priority && vis['priorityIcon'] !== false) vis['priorityIcon'] = false;
    if (!displayProps.severity && vis['severityIcon'] !== false) vis['severityIcon'] = false;
    if (!displayProps.estimate && vis['estimate'] !== false) vis['estimate'] = false;
    if (!displayProps.assignee) vis['ownerName'] = false;
    if (!displayProps.team && vis['teamName'] !== false) vis['teamName'] = false;
    if (!displayProps.epic && vis['epicName'] !== false) vis['epicName'] = false;
    if (!displayProps.sprint && vis['sprintName'] !== false) vis['sprintName'] = false;
    if (!displayProps.contacts) vis['contacts'] = false;
    if (!displayProps.companies) vis['companies'] = false;
    if (!displayProps.deals) vis['deals'] = false;
    if (!displayProps.support) vis['support'] = false;
    if (!displayProps.due_date && vis['deadline'] !== false) vis['deadline'] = false;
    if (!displayProps.labels && vis['labels'] !== false) vis['labels'] = false;
    if (!displayProps.updated_at) vis['updatedAt'] = false;
    return vis;
  }, [fieldVis, teamId, epicId, sprintId, displayProps]);

  const grouping: GroupingState = useMemo(() => {
    const colId = GROUP_COLUMN_MAP[groupBy];
    return colId ? [colId] : [];
  }, [groupBy]);
  const hasGroupedRows = grouping.length > 0;

  const table = useReactTable({
    data: filteredTasks,
    columns: tableColumns,
    state: {
      grouping,
      expanded,
      rowSelection,
      columnVisibility,
      sorting,
      columnSizing,
    },
    onExpandedChange: setExpanded,
    onRowSelectionChange: setRowSelection,
    onSortingChange: setSorting,
    onColumnSizingChange: setColumnSizing,
    enableRowSelection: true,
    enableColumnResizing: true,
    columnResizeMode: 'onChange',
    autoResetExpanded: false,
    getRowId: (row) => row.id,
    getExpandedRowModel: getExpandedRowModel(),
    getGroupedRowModel: getGroupedRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getCoreRowModel: getCoreRowModel(),
  });

  const { rows } = table.getRowModel();
  const selectWidth = table.getColumn('select')?.getSize() ?? CHECKBOX_COL_SIZE;
  const displayIdWidth = table.getColumn('displayId')?.getSize() ?? 90;
  const typeIconColumn = table.getAllLeafColumns().find((column) => column.id === 'typeIcon');
  const typeIconWidth = typeIconColumn?.getSize() ?? 40;
  const showTypeIcon = typeIconColumn?.getIsVisible() ?? false;
  const pinnedOffsets = useMemo(() => {
    const offsets = getTaskListPinnedOffsets({
        displayIdWidth,
        typeIconWidth,
        showTypeIcon,
      });
    return {
      displayId: offsets.displayId + selectWidth,
      typeIcon: offsets.typeIcon + selectWidth,
      name: offsets.name + selectWidth,
    };
  }, [displayIdWidth, selectWidth, typeIconWidth, showTypeIcon]);

  const getTrailingGroupStateId = useCallback(
    (index: number): string | null => {
      if (!isPerGroupMode) return null;

      const row = rows[index];
      if (!row || row.getIsGrouped()) return null;

      const nextRow = rows[index + 1];
      const isLastInGroup = !nextRow || nextRow.getIsGrouped();
      if (!isLastInGroup) return null;

      return row.original.workflow_state_id;
    },
    [isPerGroupMode, rows],
  );

  const estimateSize = useCallback(
    (index: number) => {
      const row = rows[index];
      if (!row) return ROW_HEIGHT;
      if (row.getIsGrouped()) {
        return GROUP_ROW_HEIGHT + (row.getIsExpanded() ? GROUP_HEADER_REPEAT_HEIGHT : 0);
      }

      const trailingGroupStateId = getTrailingGroupStateId(index);
      const hasLoadingSentinel = trailingGroupStateId !== null && groupLoadingId === trailingGroupStateId;

      return ROW_HEIGHT + (hasLoadingSentinel ? GROUP_LOAD_SENTINEL_HEIGHT : 0);
    },
    [getTrailingGroupStateId, groupLoadingId, rows],
  );

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize,
    overscan: hasGroupedRows ? GROUPED_OVERSCAN : FLAT_OVERSCAN,
  });

  const groupSummaries = useMemo(() => {
    const summaries = new Map<string, PMGroupSummary>();

    for (const row of rows) {
      if (!row.getIsGrouped()) continue;

      const subRows = row.subRows;
      let totalPoints = 0;
      let completedPoints = 0;

      for (const subRow of subRows) {
        const estimate = subRow.original.estimate ?? 0;
        totalPoints += estimate;
        const stateInfo = stateMap.get(subRow.original.workflow_state_id);
        if (stateInfo?.stateType === 'done') completedPoints += estimate;
      }

      const taskCount = isPerGroupMode && subRows[0]
        ? (groupHasMore.get(subRows[0].original.workflow_state_id)?.total ?? subRows.length)
        : subRows.length;

      const stateType =
        groupBy === 'workflow_state' && subRows[0]
          ? (stateMap.get(subRows[0].original.workflow_state_id)?.stateType as StateType | undefined)
          : undefined;
      const groupLabel =
        groupBy === 'workflow_state' && subRows[0]
          ? (stateMap.get(subRows[0].original.workflow_state_id)?.groupLabel ?? String(row.groupingValue))
          : String(row.groupingValue);

      summaries.set(row.id, {
        groupLabel,
        taskCount,
        totalPoints,
        completedPoints,
        stateType,
      });
    }

    return summaries;
  }, [groupBy, groupHasMore, isPerGroupMode, rows, stateMap]);

  useEffect(() => {
    const headerEl = headerRef.current;
    const scrollEl = parentRef.current;
    if (!headerEl || !scrollEl) return;

    const updateHeight = () => {
      scrollEl.style.setProperty('--task-list-header-height', `${headerEl.offsetHeight}px`);
    };

    updateHeight();

    if (typeof ResizeObserver === 'undefined') return;

    const observer = new ResizeObserver(() => {
      updateHeight();
    });
    observer.observe(headerEl);

    return () => observer.disconnect();
  }, []);

  // Compute total task count (including unloaded) for per-group mode
  const totalTaskCount = isPerGroupMode && groupHasMore.size > 0
    ? Array.from(groupHasMore.values()).reduce((sum, info) => sum + info.total, 0)
    : tasks.length;
  const displayTaskCount = showLocalTaskControls && hasLocalTaskFilters ? filteredTasks.length : totalTaskCount;
  const hasLocalSearchQuery = showLocalTaskControls && taskSearchQuery.trim() !== '';
  const showTaskCount = !showLocalTaskControls || hasLocalSearchQuery;

  const selectedTasks = useMemo(
    () => tasks.filter((task) => rowSelection[task.id]),
    [rowSelection, tasks],
  );

  const handleBulkOperationComplete = useCallback(async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: queryKeys.pm.tasks(workspaceId) }),
      queryClient.invalidateQueries({ queryKey: ['pm', workspaceId, 'board'] }),
      queryClient.invalidateQueries({ queryKey: queryKeys.pm.sprintPlanning(workspaceId) }),
      queryClient.invalidateQueries({ queryKey: queryKeys.pm.sprintPreviewTasksRoot(workspaceId) }),
      epicId ? queryClient.invalidateQueries({ queryKey: queryKeys.pm.epicTasks(workspaceId, epicId) }) : Promise.resolve(),
      sprintId ? queryClient.invalidateQueries({ queryKey: queryKeys.pm.sprintTasks(workspaceId, sprintId) }) : Promise.resolve(),
    ]);

    if (onBulkOperationComplete) {
      await onBulkOperationComplete();
      return;
    }

    if (isExternal) return;
    if (isPerGroupMode) {
      await fetchTasksByState();
    } else {
      await fetchTasksFlat(1, false);
    }
  }, [
    epicId,
    fetchTasksByState,
    fetchTasksFlat,
    isExternal,
    isPerGroupMode,
    onBulkOperationComplete,
    queryClient,
    sprintId,
    workspaceId,
  ]);

  const toggleGroupSelection = useCallback(
    (groupRow: Row<Task>, checked: boolean) => {
      setRowSelection((current) => computeGroupSelectionToggle(groupRow, current, checked));
    },
    [],
  );

  const getGroupSelectionState = useCallback(
    (groupRow: Row<Task>): boolean | 'indeterminate' =>
      resolveGroupSelectionState(groupRow, rowSelection),
    [rowSelection],
  );

  const renderColumnHeaderRow = (opts?: {
    groupRow?: Row<Task>;
    groupSelectionState?: boolean | 'indeterminate';
  }) => {
    const groupRow = opts?.groupRow;
    const isGroupRepeat = !!groupRow;
    return table.getHeaderGroups().map((headerGroup) => (
      <div key={`${headerGroup.id}-${groupRow ? groupRow.id : 'main'}`} className="flex items-center">
        {headerGroup.headers.map((header) => {
          if (header.column.getIsGrouped()) return null;
          const defSize = header.column.columnDef.size ?? 150;
          const runtimeSize = header.getSize();
          if (defSize === 0 && runtimeSize === 0) return null;
          const isResized = !!columnSizing[header.column.id];
          const canSort = header.column.getCanSort();
          const colId = header.column.id;
          const pinnedClass = colId === 'name'
            ? TABLE_PINNED_HEADER_LEFT_NAME
            : colId === 'select' || colId === 'displayId' || colId === 'typeIcon'
            ? TABLE_PINNED_HEADER_LEFT
            : '';
          const pinnedSt = colId === 'select' ? pinnedStyle('left', 0)
            : colId === 'displayId' ? pinnedStyle('left', pinnedOffsets.displayId)
            : colId === 'typeIcon' ? pinnedStyle('left', pinnedOffsets.typeIcon)
            : colId === 'name' ? pinnedStyle('left', pinnedOffsets.name)
            : colId === 'actions' ? pinnedStyle('right', 0) : {};
          const isGroupSelectCell = isGroupRepeat && colId === 'select';
          if (colId === 'actions') {
            return (
              <div
                key={header.id}
                className={TABLE_HEADER_CELL_ACTIONS}
                style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 400), ...pinnedSt }}
                aria-hidden="true"
              />
            );
          }
          if (colId === 'select') {
            return (
              <div
                key={header.id}
                className={`${TABLE_HEADER_CELL_SELECT} ${pinnedClass}`}
                style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 400), ...pinnedSt }}
              >
                {isGroupSelectCell ? (
                  <div
                    className="flex items-center"
                    onClick={(event) => event.stopPropagation()}
                  >
                    <Checkbox
                      checked={opts?.groupSelectionState ?? false}
                      onCheckedChange={(value) => {
                        if (groupRow) toggleGroupSelection(groupRow, value === true);
                      }}
                      aria-label="Select all in group"
                    />
                  </div>
                ) : (
                  header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())
                )}
              </div>
            );
          }
          return (
            <div
              key={header.id}
              className={`${TABLE_HEADER_CELL} ${canSort ? TABLE_HEADER_CELL_SORTABLE : ''} ${pinnedClass}`}
              style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 400), ...pinnedSt }}
            >
              <TableColumnHeader
                header={header}
                icon={TASK_COLUMN_ICONS[colId]}
                canHide={false}
                disableMenu={isGroupRepeat}
                onResetWidth={(id) => {
                  setColumnSizing((prev) => {
                    const next = { ...prev };
                    delete next[id];
                    return next;
                  });
                }}
                label={
                  header.isPlaceholder
                    ? null
                    : flexRender(header.column.columnDef.header, header.getContext())
                }
              />
            </div>
          );
        })}
      </div>
    ));
  };

  if (loading) {
    return (
      <div className="flex flex-1 items-center justify-center text-sm text-muted-foreground">
        <Loading01Icon className="mr-2 h-4 w-4 animate-spin" />
        Loading tasks...
      </div>
    );
  }

  const bulkActionsBar = (
    <TaskBulkActionsBar
      selectedTasks={selectedTasks}
      workspaceId={workspaceId}
      teamId={teamId}
      workflow={workflow}
      workflows={workflows}
      teams={teams}
      assignableMembers={assignableMembers}
      epics={epics}
      sprints={sprints}
      labels={allLabels}
      onComplete={handleBulkOperationComplete}
      onClearSelection={clearSelection}
    />
  );

  const portalContainer = bulkTriggerContainer ?? null;
  const usePortal = !!portalContainer;

  return (
    <div className={cn(
      'relative flex min-h-0 flex-col gap-2',
      fitContent ? 'flex-none' : 'flex-1',
    )}>
      {usePortal && selectedTasks.length > 0 ? createPortal(bulkActionsBar, portalContainer) : null}
      {showToolbar ? (
        <div className="flex flex-wrap items-center gap-2 px-3 pt-2">
          {showLocalTaskControls ? (
            <QuietSearchInput
                containerClassName="min-w-[160px] flex-1 sm:max-w-[220px]"
                value={taskSearchQuery}
                onChange={(event) => setTaskSearchQuery(event.target.value)}
                placeholder="Search"
                trailing={taskSearchQuery ? (
                <button
                  type="button"
                  className="rounded p-0.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                  onClick={() => setTaskSearchQuery('')}
                  aria-label="Clear search"
                >
                  <Cancel01Icon className="h-3.5 w-3.5" />
                </button>
                ) : null}
            />
          ) : null}
          {showTaskCount ? (
            <span className="text-ui text-muted-foreground">
              {displayTaskCount}{showLocalTaskControls && hasLocalTaskFilters ? ` of ${totalTaskCount}` : ''}{' '}
              {totalTaskCount === 1 ? 'task' : 'tasks'}{!isPerGroupMode && hasMore ? '+' : ''}
            </span>
          ) : null}
          {showLocalTaskControls ? (
            <LocalTaskFilterControls
              definitions={localTaskFilterDefinitions}
              values={localTaskFilterValues}
              onChange={handleLocalTaskFilterChange}
              onClear={clearLocalTaskFieldFilters}
            />
          ) : null}
          <div className="ml-auto flex items-center gap-1.5">
            {toolbarActions}
            <TaskListGroupingDropdown
              value={groupBy}
              options={visibleGroupOptions}
              onChange={setGroupBy}
            />
            {!usePortal ? bulkActionsBar : null}
            <ListDisplayMenu disabledKeys={teamDisabledKeys} />
          </div>
        </div>
      ) : !usePortal && selectedTasks.length > 0 ? (
        <div className="flex items-center justify-end gap-2 px-3 pt-2">
          {bulkActionsBar}
        </div>
      ) : null}

      {/* Table */}
      <div
        ref={tableSurfaceRef}
        className={cn(TABLE_CONTAINER, fitContent && 'max-h-[370px] flex-none')}
        onScroll={(e) => {
          const el = e.currentTarget;
          const scrollTop = el.scrollTop;

          // Infinite loading (only for flat/global pagination, not per-group mode)
          if (!isExternal && !isPerGroupMode && hasMore && !loadingMore) {
            if (scrollTop + el.clientHeight >= el.scrollHeight - 200) {
              loadMore();
            }
          }
        }}
      >
        <div className="flex min-h-full min-w-fit flex-col">
        {/* Header */}
        <div ref={headerRef} className={TABLE_HEADER}>
          {hasGroupedRows ? null : renderColumnHeaderRow()}
        </div>

        {/* Virtualized body */}
          <div className="flex-1" style={{ height: `${virtualizer.getTotalSize()}px`, minHeight: `${virtualizer.getTotalSize()}px`, position: 'relative', width: '100%' }}>
            {hasGroupedRows ? (
              <StickyPinnedGroupOverlay
                parentRef={parentRef}
                items={rows}
                virtualizer={virtualizer}
                isPinnedItem={(row) => row.getIsGrouped()}
                renderHeader={(row) => (
                  <MemoGroupHeaderRow row={row} summary={groupSummaries.get(row.id)} />
                )}
                top="var(--task-list-header-height, 0px)"
              />
            ) : null}
            {virtualizer.getVirtualItems().map((virtualRow) => {
              const row = rows[virtualRow.index] as Row<Task>;
              const isGrouped = row.getIsGrouped();

              // Determine if this is the last data row before the next group (for per-group "Load more")
              let showGroupLoadMore = false;
              let groupStateId = '';
              if (isPerGroupMode && !isGrouped) {
                const nextRow = rows[virtualRow.index + 1] as Row<Task> | undefined;
                const isLastInGroup = !nextRow || nextRow.getIsGrouped();
                if (isLastInGroup) {
                  groupStateId = row.original.workflow_state_id;
                  const info = groupHasMore.get(groupStateId);
                  if (info?.hasMore) {
                    showGroupLoadMore = true;
                  }
                }
              }

              return (
                <div
                  key={row.id}
                  data-index={virtualRow.index}
                  style={virtualRowStyle(virtualRow.start)}
                >
                  {isGrouped ? (
                    <>
                      <MemoGroupHeaderRow
                        row={row}
                        summary={groupSummaries.get(row.id)}
                      />
                      {row.getIsExpanded() ? (
                        <div className={TABLE_GROUP_HEADER_REPEAT}>
                          {renderColumnHeaderRow({
                            groupRow: row,
                            groupSelectionState: getGroupSelectionState(row),
                          })}
                        </div>
                      ) : null}
                    </>
                  ) : (
                    <>
                      <MemoDataRow
                        row={row}
                        isSelected={!!rowSelection[row.original.id]}
                        onOpenTask={handleOpenTask}
                        onToggleSelection={handleRowCheckboxToggle}
                        columnSizing={columnSizing}
                        columnSizingVersion={`${nameColumnSize}:${columnSizingVersion}`}
                        pinnedOffsets={pinnedOffsets}
                      />
                      {showGroupLoadMore && (
                        <GroupLoadSentinel
                          stateId={groupStateId}
                          isLoading={groupLoadingId === groupStateId}
                          onLoadMore={loadMoreForGroup}
                        />
                      )}
                    </>
                  )}
                </div>
              );
            })}
          </div>
          {loadingMore && !isPerGroupMode && (
            <div className="flex items-center justify-center py-3 text-sm text-muted-foreground">
              <Loading01Icon className="mr-2 h-4 w-4 animate-spin" />
              Loading more tasks...
            </div>
          )}
          {!fitContent && !footer && filteredTasks.length > 0 && (
            <TableSummaryFooter
              columns={
                (table.getHeaderGroups()[0]?.headers ?? [])
                  .filter((h) => {
                    if (h.column.getIsGrouped()) return false;
                    const d = h.column.columnDef.size ?? 150;
                    const r = h.getSize();
                    return !(d === 0 && r === 0);
                  })
                  .map<TableSummaryColumnSpec<Task>>((h) => {
                    const colId = h.column.id;
                    const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(h.column, columnSizing);
                    return {
                      id: colId,
                      defSize,
                      runtimeSize,
                      isResized,
                      minFlexWidth: 400,
                      pinnedLeftOffset:
                        colId === 'select' ? 0
                        : colId === 'displayId' ? pinnedOffsets.displayId
                        : colId === 'typeIcon' ? pinnedOffsets.typeIcon
                        : colId === 'name' ? pinnedOffsets.name
                        : undefined,
                      isPinnedLeftEdge: colId === 'name',
                      isPinnedRight: colId === 'actions',
                      isSelect: colId === 'select',
                      isActions: colId === 'actions',
                      valueType: colId === 'estimate' ? 'number' : 'text',
                      getValue: (t: Task) => {
                        switch (colId) {
                          case 'displayId': return t.task_key;
                          case 'name': return t.name;
                          case 'stateName': return t.workflow_state_id;
                          case 'priority':
                          case 'priorityIcon': return t.priority !== 'none' ? t.priority : null;
                          case 'severity':
                          case 'severityIcon': return t.severity !== 'none' ? t.severity : null;
                          case 'ownerName': return (t.owner_member_ids?.length ?? 0) > 0 ? t.owner_member_ids : null;
                          case 'epicName': return t.epic_id;
                          case 'sprintName': return t.sprint_id;
                          case 'estimate': return t.estimate;
                          case 'deadline': return t.deadline;
                          case 'labels': return (t.labels?.length ?? 0) > 0 ? t.labels : null;
                          case 'updatedAt': return t.updated_at;
                          default: return undefined;
                        }
                      },
                    };
                  })
              }
              rows={filteredTasks}
              defaultAggregations={{ name: 'filled' }}
              storageKey={`${workspaceId}:pm-tasks`}
            />
          )}
        </div>
      </div>
      {footer ? (
        <div className={`border-t border-border/60 ${TABLE_SURFACE}`}>
          {footer}
        </div>
      ) : null}
    </div>
  );
}

interface PMGroupRowProps {
  row: Row<Task>;
  summary?: PMGroupSummary;
}

function arePMGroupRowPropsEqual(prev: PMGroupRowProps, next: PMGroupRowProps): boolean {
  return (
    prev.row.id === next.row.id &&
    prev.row.getIsExpanded() === next.row.getIsExpanded() &&
    prev.row.subRows.length === next.row.subRows.length &&
    prev.summary?.groupLabel === next.summary?.groupLabel &&
    prev.summary?.taskCount === next.summary?.taskCount &&
    prev.summary?.totalPoints === next.summary?.totalPoints &&
    prev.summary?.completedPoints === next.summary?.completedPoints &&
    prev.summary?.stateType === next.summary?.stateType
  );
}

const MemoGroupHeaderRow = memo(function GroupHeaderRow({
  row,
  summary,
}: PMGroupRowProps) {
  const taskCount = summary?.taskCount ?? row.subRows.length;
  const totalPoints = summary?.totalPoints ?? 0;
  const completedPoints = summary?.completedPoints ?? 0;
  const stateType = summary?.stateType;
  const groupLabel = summary?.groupLabel ?? String(row.groupingValue);

  return (
    <button
      className={`${TABLE_GROUP_ROW} w-full text-left`}
      onClick={row.getToggleExpandedHandler()}
    >
      <span className={TABLE_GROUP_ROW_INNER}>
        {row.getIsExpanded() ? (
          <TaskListChevronDownIcon className="h-3.5 w-3.5 text-muted-foreground" />
        ) : (
          <TaskListChevronRightIcon className="h-3.5 w-3.5 text-muted-foreground" />
        )}
        {stateType && <TaskListStateTypeIcon stateType={stateType} className="h-4 w-4" />}
        <span>{groupLabel}</span>
        <span className="flex items-center gap-3 ml-1 font-normal text-muted-foreground">
          <QuickTooltip label={`${taskCount} ${taskCount === 1 ? 'task' : 'tasks'}`}>
            <span className="flex items-center gap-1">
              <TaskListNoteIcon className="h-3 w-3" /> {taskCount}
            </span>
          </QuickTooltip>
          <QuickTooltip label={`${totalPoints} total ${totalPoints === 1 ? 'point' : 'points'}`}>
            <span className="flex items-center gap-1">
              <TaskListChartIcon className="h-3 w-3" /> {totalPoints}
            </span>
          </QuickTooltip>
          <QuickTooltip label={`${completedPoints} completed ${completedPoints === 1 ? 'point' : 'points'}`}>
            <span className="flex items-center gap-1">
              <TaskListDoneCircleIcon className="h-3 w-3" /> {completedPoints}
            </span>
          </QuickTooltip>
        </span>
      </span>
    </button>
  );
}, arePMGroupRowPropsEqual);

interface PMGroupSummary {
  groupLabel: string;
  taskCount: number;
  totalPoints: number;
  completedPoints: number;
  stateType?: StateType;
}

function DataRowSelectCheckbox({
  taskId,
  taskKey,
  isSelected,
  onToggleSelection,
}: {
  taskId: string;
  taskKey: string;
  isSelected: boolean;
  onToggleSelection: (taskId: string, checked: boolean, shiftKey: boolean) => void;
}) {
  const shiftRef = useRef(false);
  return (
    <Checkbox
      checked={isSelected}
      onMouseDown={(event) => {
        shiftRef.current = event.shiftKey;
      }}
      onCheckedChange={(value) => {
        onToggleSelection(taskId, value === true, shiftRef.current);
        shiftRef.current = false;
      }}
      onClick={(event) => event.stopPropagation()}
      className={TABLE_CHECKBOX_HOVER}
      aria-label={`Select ${taskKey}`}
    />
  );
}

interface PMDataRowProps {
  row: Row<Task>;
  isSelected: boolean;
  onOpenTask: (task: Task) => void;
  onToggleSelection: (taskId: string, checked: boolean, shiftKey: boolean) => void;
  columnSizing: ColumnSizingState;
  columnSizingVersion: string;
  pinnedOffsets: TaskListPinnedOffsets;
}

function arePMDataRowPropsEqual(prev: PMDataRowProps, next: PMDataRowProps): boolean {
  return (
    prev.row.id === next.row.id &&
    prev.row.original === next.row.original &&
    prev.isSelected === next.isSelected &&
    prev.columnSizingVersion === next.columnSizingVersion &&
    prev.pinnedOffsets === next.pinnedOffsets &&
    prev.onOpenTask === next.onOpenTask &&
    prev.onToggleSelection === next.onToggleSelection
  );
}

const MemoDataRow = memo(function DataRow({
  row,
  isSelected,
  onOpenTask,
  onToggleSelection,
  columnSizing,
  columnSizingVersion,
  pinnedOffsets,
}: PMDataRowProps) {
  void columnSizingVersion; // used by arePMDataRowPropsEqual for memo comparison
  return (
    <div
      className={`${TABLE_ROW} cursor-pointer`}
      data-state={isSelected ? 'selected' : undefined}
      onClick={() => onOpenTask(row.original)}
    >
      {row.getVisibleCells().map((cell) => {
        // Skip the grouped column entirely — header does the same, keeping alignment
        if (cell.column.getIsGrouped()) return null;
        const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(cell.column, columnSizing);
        if (defSize === 0 && runtimeSize === 0) return null;
        const colId = cell.column.id;
        const pinnedClass = colId === 'name'
          ? TABLE_PINNED_LEFT_NAME
          : colId === 'select' || colId === 'displayId' || colId === 'typeIcon'
          ? TABLE_PINNED_LEFT
          : colId === 'actions' ? TABLE_PINNED_RIGHT : '';
        const pinnedSt = colId === 'select' ? pinnedStyle('left', 0)
          : colId === 'displayId' ? pinnedStyle('left', pinnedOffsets.displayId)
          : colId === 'typeIcon' ? pinnedStyle('left', pinnedOffsets.typeIcon)
          : colId === 'name' ? pinnedStyle('left', pinnedOffsets.name)
          : colId === 'actions' ? pinnedStyle('right', 0) : {};
        return (
          <div
            key={cell.id}
            className={`${colId === 'select' ? TABLE_CELL_SELECT : TABLE_CELL} ${colId === 'actions' ? 'justify-center px-0' : ''} overflow-hidden ${pinnedClass}`}
            style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 400), ...pinnedSt }}
          >
            {colId === 'select' ? (
              <DataRowSelectCheckbox
                taskId={row.original.id}
                taskKey={row.original.task_key}
                isSelected={isSelected}
                onToggleSelection={onToggleSelection}
              />
            ) : (
              flexRender(cell.column.columnDef.cell, cell.getContext())
            )}
          </div>
        );
      })}
    </div>
  );
}, arePMDataRowPropsEqual);

// Auto-loading sentinel: triggers loadMore when the virtualizer renders it (i.e. near viewport)
function GroupLoadSentinel({
  stateId,
  isLoading,
  onLoadMore,
}: {
  stateId: string;
  isLoading: boolean;
  onLoadMore: (id: string) => void;
}) {
  const triggered = useRef(false);

  useEffect(() => {
    triggered.current = false;
  }, [stateId]);

  useEffect(() => {
    if (!isLoading && !triggered.current) {
      triggered.current = true;
      onLoadMore(stateId);
    }
  }, [stateId, isLoading, onLoadMore]);

  return isLoading ? (
    <div className="flex w-full items-center justify-center gap-2 py-1.5 text-table text-muted-foreground">
      <Loading01Icon className="h-3 w-3 animate-spin" />
      Loading...
    </div>
  ) : null;
}

// ── Inline editable cells ──────────────────────────────────────────

function InlinePriorityCell({
  task,
  onUpdate,
}: {
  task: Task;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useQuietDropdownFocusReturn(open);
  const p = task.priority;

  if (!open) {
    return (
      <button ref={triggerRef}
        type="button"
        className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
        onClick={(e) => { e.stopPropagation(); setOpen(true); }}
      >
        <TaskListPriorityIcon priority={p} className="h-4 w-4" />
        {PRIORITY_CONFIG[p].label}
      </button>
    );
  }

  return (
    <QuietDropdownRoot open={open} onOpenChange={setOpen}>
      <QuietDropdownTrigger asChild>
        <button
          type="button"
          className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
          onClick={(e) => { e.stopPropagation(); setOpen(true); }}
        >
          <TaskListPriorityIcon priority={p} className="h-4 w-4" />
          {PRIORITY_CONFIG[p].label}
        </button>
      </QuietDropdownTrigger>
      {open && (
        <PMDropdownContent
          className="w-[180px] p-0"
          align="start"
          side="bottom"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <QuietDropdownOptions searchPlaceholder="Search...">
              <QuietDropdownEmpty className="py-3 text-center text-ui text-muted-foreground">No match</QuietDropdownEmpty>
              <QuietDropdownGroup>
                {ALL_PRIORITIES.map((pri) => {
                  const cfg = PRIORITY_CONFIG[pri];
                  return (
                    <QuietDropdownItem data-checked={p === pri}
                      key={pri}
                      value={pri} keywords={[cfg.label]}
                      onSelect={() => {
                        if (pri !== p) onUpdate(task.id, { priority: pri });
                        setOpen(false);
                      }}
                      className="flex items-center gap-2 text-ui"
                    >
                      <TaskListPriorityIcon priority={pri} className="h-4 w-4" />
                      <span>{cfg.label}</span>

                    </QuietDropdownItem>
                  );
                })}
              </QuietDropdownGroup>
            </QuietDropdownOptions>
        </PMDropdownContent>
      )}
    </QuietDropdownRoot>
  );
}

function InlineStateCell({
  task,
  states,
  stateMap,
  onUpdate,
}: {
  task: Task;
  states: WorkflowWithStates['states'];
  stateMap: Map<string, { name: string; stateType: string }>;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useQuietDropdownFocusReturn(open);
  const current = stateMap.get(task.workflow_state_id);

  if (!open) {
    return (
      <button ref={triggerRef}
        type="button"
        className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
        onClick={(e) => { e.stopPropagation(); setOpen(true); }}
      >
        {current && (
          <TaskListStateTypeIcon stateType={current.stateType as 'backlog' | 'unstarted' | 'started' | 'done'} className="h-3.5 w-3.5" />
        )}
        {current?.name ?? 'Unknown'}
      </button>
    );
  }

  return (
    <QuietDropdownRoot open={open} onOpenChange={setOpen}>
      <QuietDropdownTrigger asChild>
        <button
          type="button"
          className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
          onClick={(e) => { e.stopPropagation(); setOpen(true); }}
        >
          {current && (
            <TaskListStateTypeIcon stateType={current.stateType as 'backlog' | 'unstarted' | 'started' | 'done'} className="h-3.5 w-3.5" />
          )}
          {current?.name ?? 'Unknown'}
        </button>
      </QuietDropdownTrigger>
      {open && (
        <PMDropdownContent
          className="w-[200px] p-0"
          align="start"
          side="bottom"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <QuietDropdownOptions searchPlaceholder="Search...">
              <QuietDropdownEmpty className="py-3 text-center text-ui text-muted-foreground">No match</QuietDropdownEmpty>
              <QuietDropdownGroup>
                {states.map((s) => (
                  <QuietDropdownItem data-checked={task.workflow_state_id === s.id}
                    key={s.id}
                    value={s.id} keywords={[s.name]}
                    onSelect={() => {
                      if (s.id !== task.workflow_state_id)
                        onUpdate(task.id, { workflow_state_id: s.id });
                      setOpen(false);
                    }}
                    className="flex items-center gap-2 text-ui"
                  >
                    <TaskListStateTypeIcon stateType={s.state_type} className="h-3.5 w-3.5" />
                    <span>{s.name}</span>

                  </QuietDropdownItem>
                ))}
              </QuietDropdownGroup>
            </QuietDropdownOptions>
        </PMDropdownContent>
      )}
    </QuietDropdownRoot>
  );
}

function InlineOwnerCell({
  task,
  assignableMembers,
  ownerNameMap,
  onUpdate,
}: {
  task: Task;
  assignableMembers: AssignableMember[];
  ownerNameMap: Map<string, string>;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const ownerMemberIds = task.owner_member_ids ?? [];

  return (
    <MultiMemberPickerPopover allowRemoveUnavailable
      values={ownerMemberIds}
      members={assignableMembers}
      lazyMount
      triggerClassName="text-table"
      onChange={(nextOwnerIds) => {
        void onUpdate(task.id, { owner_member_ids: nextOwnerIds });
      }}
      renderTrigger={() => {
        return ownerMemberIds.length > 0 ? (
          <OwnerAvatarStack
            memberIds={ownerMemberIds}
            nameMap={ownerNameMap}
            members={assignableMembers}
            size="sm"
            singleAvatarClassName="h-4 w-4"
            singleFallbackClassName="text-[7px]"
            max={3}
          />
        ) : (
          <>
            <TaskListUserAddIcon className="h-3.5 w-3.5 text-muted-foreground" />
            <span className="text-muted-foreground">Assign</span>
          </>
        );
      }}
    />
  );
}

function InlineSeverityCell({
  task,
  onUpdate,
}: {
  task: Task;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useQuietDropdownFocusReturn(open);
  const s = task.severity;

  if (!open) {
    return (
      <button ref={triggerRef}
        type="button"
        className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
        onClick={(e) => { e.stopPropagation(); setOpen(true); }}
      >
        {s !== 'none' ? (
          <>
            <TaskListSeverityIcon severity={s} className="h-4 w-4" />
            {SEVERITY_CONFIG[s].label}
          </>
        ) : (
          <span className="text-muted-foreground">None</span>
        )}
      </button>
    );
  }

  return (
    <QuietDropdownRoot open={open} onOpenChange={setOpen}>
      <QuietDropdownTrigger asChild>
        <button
          type="button"
          className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
          onClick={(e) => { e.stopPropagation(); setOpen(true); }}
        >
          {s !== 'none' ? (
            <>
              <TaskListSeverityIcon severity={s} className="h-4 w-4" />
              {SEVERITY_CONFIG[s].label}
            </>
          ) : (
            <span className="text-muted-foreground">None</span>
          )}
        </button>
      </QuietDropdownTrigger>
      {open && (
        <PMDropdownContent
          className="w-[180px] p-0"
          align="start"
          side="bottom"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <QuietDropdownOptions searchPlaceholder="Search...">
              <QuietDropdownEmpty className="py-3 text-center text-ui text-muted-foreground">No match</QuietDropdownEmpty>
              <QuietDropdownGroup>
                {ALL_SEVERITIES.map((sev) => {
                  const cfg = SEVERITY_CONFIG[sev];
                  return (
                    <QuietDropdownItem data-checked={s === sev}
                      key={sev}
                      value={sev} keywords={[cfg.label]}
                      onSelect={() => {
                        if (sev !== s) onUpdate(task.id, { severity: sev });
                        setOpen(false);
                      }}
                      className="flex items-center gap-2 text-ui"
                    >
                      <TaskListSeverityIcon severity={sev} className="h-4 w-4" />
                      <span>{cfg.label}</span>

                    </QuietDropdownItem>
                  );
                })}
              </QuietDropdownGroup>
            </QuietDropdownOptions>
        </PMDropdownContent>
      )}
    </QuietDropdownRoot>
  );
}

function InlineEstimateCell({
  task,
  estimateSettings,
  onUpdate,
}: {
  task: Task;
  estimateSettings: TeamEstimateSettings | null;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  return (
    <div onClick={(e) => e.stopPropagation()}>
      <EstimatePicker
        value={task.estimate?.toString() ?? ''}
        teamId={task.team_id}
        estimateSettings={estimateSettings}
        lazyMount
        className="text-table"
        onChange={(_displayValue, apiValue) => {
          const next = apiValue ?? null;
          if (next !== task.estimate) {
            onUpdate(task.id, { estimate: next as number });
          }
        }}
      />
    </div>
  );
}

function InlineTeamCell({
  task,
  teams,
  teamMap,
  onUpdate,
}: {
  task: Task;
  teams: WorkspaceTeam[];
  teamMap: Map<string, string>;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useQuietDropdownFocusReturn(open);
  const teamName = task.team_id ? teamMap.get(task.team_id) ?? 'Unknown' : null;

  if (!open) {
    return (
      <button ref={triggerRef}
        type="button"
        className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
        onClick={(e) => { e.stopPropagation(); setOpen(true); }}
      >
        {teamName ? (
          <TeamLabel team={{ name: teamName, color: teams.find(team => team.id === task.team_id)?.color }} />
        ) : (
          <span className="text-muted-foreground">No Team</span>
        )}
      </button>
    );
  }

  return (
    <QuietDropdownRoot open={open} onOpenChange={setOpen}>
      <QuietDropdownTrigger asChild>
        <button
          type="button"
          className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
          onClick={(e) => { e.stopPropagation(); setOpen(true); }}
        >
          {teamName ? (
            <TeamLabel team={{ name: teamName, color: teams.find(team => team.id === task.team_id)?.color }} />
          ) : (
            <span className="text-muted-foreground">No Team</span>
          )}
        </button>
      </QuietDropdownTrigger>
      {open && (
        <PMDropdownContent
          className="w-[200px] p-0"
          align="start"
          side="bottom"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <QuietDropdownOptions searchPlaceholder="Search teams...">
              <QuietDropdownEmpty className="py-3 text-center text-ui text-muted-foreground">No teams found</QuietDropdownEmpty>
              <QuietDropdownGroup>
                {teams.map((t) => (
                  <QuietDropdownItem data-checked={task.team_id === t.id}
                    key={t.id}
                    value={t.id} keywords={[t.name]}
                    onSelect={() => {
                      const newTeamId = task.team_id === t.id ? undefined : t.id;
                      onUpdate(task.id, { team_id: newTeamId });
                      setOpen(false);
                    }}
                    className="flex items-center gap-2 text-ui"
                  >
                    <TeamLabel team={t} />

                  </QuietDropdownItem>
                ))}
              </QuietDropdownGroup>
            </QuietDropdownOptions>
        </PMDropdownContent>
      )}
    </QuietDropdownRoot>
  );
}

function InlineSprintCell({
  task,
  taskTeamId,
  listTeamId,
  sprints,
  sprintMap,
  onUpdate,
}: {
  task: Task;
  taskTeamId?: string | null;
  listTeamId?: string | null;
  sprints: SprintWithStats[];
  sprintMap: Map<string, string>;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useQuietDropdownFocusReturn(open);
  const sprintName = task.sprint_id ? sprintMap.get(task.sprint_id) ?? 'Unknown' : null;
  const visibleSprints = useMemo(
    () => getVisibleSprintsForTaskScope(sprints, { taskTeamId, listTeamId, currentSprintId: task.sprint_id }),
    [listTeamId, sprints, task.sprint_id, taskTeamId],
  );

  if (!open) {
    return (
      <button ref={triggerRef}
        type="button"
        className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
        onClick={(e) => { e.stopPropagation(); setOpen(true); }}
      >
        {sprintName ? (
          <span className="truncate">{sprintName}</span>
        ) : (
          <span className="text-muted-foreground">No Sprint</span>
        )}
      </button>
    );
  }

  return (
    <QuietDropdownRoot open={open} onOpenChange={setOpen}>
      <QuietDropdownTrigger asChild>
        <button
          type="button"
          className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
          onClick={(e) => { e.stopPropagation(); setOpen(true); }}
        >
          {sprintName ? (
            <span className="truncate">{sprintName}</span>
          ) : (
            <span className="text-muted-foreground">No Sprint</span>
          )}
        </button>
      </QuietDropdownTrigger>
      {open && (
        <PMDropdownContent
          className="w-[220px] p-0"
          align="start"
          side="bottom"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <QuietDropdownOptions searchPlaceholder="Search sprints...">
              <QuietDropdownEmpty className="py-3 text-center text-ui text-muted-foreground">No sprints found</QuietDropdownEmpty>
              <QuietDropdownGroup>
                {visibleSprints.map((sp) => (
                  <QuietDropdownItem data-checked={task.sprint_id === sp.sprint.id}
                    key={sp.sprint.id}
                    value={sp.sprint.id} keywords={[sp.sprint.name]}
                    onSelect={() => {
                      const newSprintId = task.sprint_id === sp.sprint.id ? undefined : sp.sprint.id;
                      onUpdate(task.id, { sprint_id: newSprintId });
                      setOpen(false);
                    }}
                    className="flex items-center gap-2 text-ui"
                  >
                    <span className="truncate">{sp.sprint.name}</span>

                  </QuietDropdownItem>
                ))}
              </QuietDropdownGroup>
            </QuietDropdownOptions>
        </PMDropdownContent>
      )}
    </QuietDropdownRoot>
  );
}

function InlineAssociationListCell({
  items,
  emptyLabel,
}: {
  items?: AssociationObjectSummary[];
  emptyLabel: string;
}) {
  if (!items || items.length === 0) {
    return <span className="text-table text-muted-foreground">{emptyLabel}</span>;
  }

  const visible = items.slice(0, 2);
  const remaining = items.length - visible.length;
  const label = visible.map((item) => item.title).join(', ');
  const fullLabel = items.map((item) => item.title).join(', ');

  return (
    <span className="flex min-w-0 items-center gap-1 text-table" title={fullLabel}>
      <span className="truncate">{label}</span>
      {remaining > 0 ? (
        <span className="shrink-0 text-muted-foreground">+{remaining}</span>
      ) : null}
    </span>
  );
}

function InlineDeadlineCell({
  task,
  onUpdate,
}: {
  task: Task;
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const v = task.deadline;
  const selected = v ? parseISO(v) : undefined;
  const isOverdue = selected ? selected < new Date() : false;

  if (!open) {
    return (
      <button
        type="button"
        className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
        onClick={(e) => { e.stopPropagation(); setOpen(true); }}
      >
        {selected ? (
          <>
            <TaskListCalendarIcon className="h-3.5 w-3.5 text-muted-foreground" />
            <span className={isOverdue ? 'text-red-500' : 'text-muted-foreground'}>
              {format(selected, 'MMM d, yyyy')}
            </span>
          </>
        ) : (
          <>
            <TaskListCalendarIcon className="h-3.5 w-3.5 text-muted-foreground" />
            <span className="text-muted-foreground">No date</span>
          </>
        )}
      </button>
    );
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer"
          onClick={(e) => { e.stopPropagation(); setOpen(true); }}
        >
          {selected ? (
            <>
              <TaskListCalendarIcon className="h-3.5 w-3.5 text-muted-foreground" />
              <span className={isOverdue ? 'text-red-500' : 'text-muted-foreground'}>
                {format(selected, 'MMM d, yyyy')}
              </span>
            </>
          ) : (
            <>
              <TaskListCalendarIcon className="h-3.5 w-3.5 text-muted-foreground" />
              <span className="text-muted-foreground">No date</span>
            </>
          )}
        </button>
      </PopoverTrigger>
      {open && (
        <PopoverContent
          className="w-auto p-0"
          align="start"
          side="bottom"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <Calendar
            mode="single"
            selected={selected}
            defaultMonth={selected}
            onSelect={(date) => {
              onUpdate(task.id, { deadline: date ? format(date, 'yyyy-MM-dd') : undefined });
              setOpen(false);
            }}
          />
        </PopoverContent>
      )}
    </Popover>
  );
}

function InlineLabelsCell({
  task,
  workspaceId,
  allLabels,
  onLabelsChange,
  setTasks,
}: {
  task: Task;
  workspaceId: string;
  allLabels: Label[];
  onLabelsChange: (labels: Label[]) => void;
  setTasks: React.Dispatch<React.SetStateAction<Task[]>>;
}) {
  const taskLabels = task.labels ?? [];
  return (
    <div className="w-full min-w-0 overflow-hidden" onClick={(e) => e.stopPropagation()}>
      <LabelPicker
        workspaceId={workspaceId}
        teamId={task.team_id || undefined}
        labels={allLabels}
        selectedLabelIds={taskLabels.map((l) => l.id)}
        triggerClassName="text-table"
        singleLine
        onLabelsChange={onLabelsChange}
        onChange={async (labelIds) => {
          const currentIds = taskLabels.map((l) => l.id);
          setTasks((current) =>
            current.map((s) =>
              s.id === task.id
                ? { ...s, labels: allLabels.filter((l) => labelIds.includes(l.id)) }
                : s
            )
          );
          await pmTaskService.syncLabels(workspaceId, task.id, currentIds, labelIds);
        }}
      />
    </div>
  );
}

function InlineActionsCell({
  task,
  workspaceId,
  workspaceSlug,
  automatedStateIds,
  onOpenTask,
  setTasks,
}: {
  task: Task;
  workspaceId: string;
  workspaceSlug: string | null;
  automatedStateIds: Set<string>;
  onOpenTask: (task: Task) => void;
  setTasks: React.Dispatch<React.SetStateAction<Task[]>>;
}) {
  const [menuOpen, setMenuOpen] = useState(false);
  const [archiveOpen, setArchiveOpen] = useState(false);
  const [duplicateConfirmOpen, setDuplicateConfirmOpen] = useState(false);
  const [duplicating, setDuplicating] = useState(false);
  const { copy } = useCopyToClipboard();

  const copyLink = (e: React.MouseEvent) => {
    e.stopPropagation();
    const url = buildTaskCopyUrl({
      currentHref: window.location.href,
      displayId: task.display_id,
      taskKey: task.task_key,
      origin: window.location.origin,
      slug: workspaceSlug,
      taskId: task.id,
    });
    copy(url);
  };

  const archiveTask = async () => {
    const { error } = await pmTaskService.remove(workspaceId, task.id);
    if (!error) {
      setTasks((current) => current.filter((s) => s.id !== task.id));
    }
  };

  const duplicateTask = async () => {
    if (duplicating) return;
    setDuplicateConfirmOpen(false);
    setDuplicating(true);
    try {
      const { data, error } = await pmTaskService.duplicate(workspaceId, task.id);
      if (error || !data) {
        toast.error(error ?? 'Failed to duplicate task');
        return;
      }
      setTasks((current) => [data.task, ...current]);
      showTaskDuplicatedToast({
        taskName: data.task.name,
        taskKey: data.task.task_key,
        taskType: data.task.task_type,
        onOpen: () => onOpenTask(data.task),
      });
    } finally {
      setDuplicating(false);
    }
  };

  const requestDuplicateTask = () => {
    if (automatedStateIds.has(task.workflow_state_id)) {
      setDuplicateConfirmOpen(true);
      return;
    }
    void duplicateTask();
  };

  const trigger = (
    <button
      type="button"
      aria-label="Task actions"
      className={`grid size-[36px] cursor-pointer place-items-center text-muted-foreground transition-colors hover:bg-muted/80 hover:text-foreground ${TABLE_ROW_ACTION_HOVER}`}
      onClick={(event) => {
        event.stopPropagation();
        if (!menuOpen) {
          setMenuOpen(true);
        }
      }}
    >
      <MoreHorizontalIcon className="size-4" />
    </button>
  );

  if (!menuOpen && !archiveOpen && !duplicateConfirmOpen) {
    return <div onClick={(e) => e.stopPropagation()}>{trigger}</div>;
  }

  return (
    <div onClick={(e) => e.stopPropagation()}>
      <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
        <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem className="text-ui" onClick={requestDuplicateTask} disabled={duplicating}>
            <Copy01Icon className="mr-2 h-3.5 w-3.5" />
            Duplicate Task
          </DropdownMenuItem>
          <DropdownMenuItem className="text-ui" onClick={() => onOpenTask(task)}>
            <TaskListOpenTaskIcon className="mr-2 h-3.5 w-3.5" />
            Open Task
          </DropdownMenuItem>
          <DropdownMenuItem className="text-ui" onClick={copyLink}>
            <TaskListLinkIcon className="mr-2 h-3.5 w-3.5" />
            Copy Link
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => setArchiveOpen(true)}
            className="text-ui text-destructive focus:text-destructive"
          >
            <TaskListArchiveIcon className="mr-2 h-3.5 w-3.5" />
            Archive Task
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {archiveOpen ? (
        <ConfirmDialog
          open={archiveOpen}
          onOpenChange={setArchiveOpen}
          title="Archive Task"
          description="This task will be hidden from the board and lists. You can restore it later from archived items."
          confirmLabel="Archive"
          onConfirm={archiveTask}
        />
      ) : null}
      {duplicateConfirmOpen ? (
        <ConfirmDialog
          open={duplicateConfirmOpen}
          onOpenChange={setDuplicateConfirmOpen}
          title="Duplicate task and start agent?"
          description="This task is in an auto-run state. Duplicating it will create a copy in the same state and start the assigned agent automatically."
          confirmLabel="Duplicate and start agent"
          onConfirm={duplicateTask}
        />
      ) : null}
    </div>
  );
}
