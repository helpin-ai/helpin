import { TeamLabel } from '@/components/workspace/TeamLabel';
import type React from 'react';
import { memo, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { useSortable } from '@dnd-kit/sortable';
import {
  Alert01Icon,
} from '@/lib/icons';
import { Calendar03Icon, UserAdd01Icon } from '@/lib/pmIcons';
import { AgentAvatar, resolveAgentPersonaKey } from '@/components/agents/AgentAvatar';
import { differenceInDays, format, formatDistanceToNow, isBefore, parseISO, startOfDay } from 'date-fns';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { PMDropdownContent } from './PMDropdownContent';
import { QuietDropdownRoot, QuietDropdownTrigger, QuietDropdownOptions, QuietDropdownEmpty, QuietDropdownGroup, QuietDropdownItem } from "@/components/design-system/quiet-dropdown";
import { cn } from '@/lib/utils';
import { PRIORITY_BORDER_COLOR, PRIORITY_CONFIG, PriorityIcon, SEVERITY_CONFIG, SeverityIcon, SprintIcon, StateTypeIcon, TASK_TYPE_CONFIG, TaskTypeIcon } from '@/lib/pmConstants';
import { pmTaskService } from '@/lib/services/pmTaskService';
import { MultiMemberPickerPopover } from '@/components/pm/MemberPickerPopover';
import { OwnerAvatarStack } from '@/components/pm/OwnerAvatarStack';
import { RecurringTemplateBadge } from '@/components/pm/RecurringTemplateBadge';
import { UserAvatar } from './UserAvatar';
import { getSortableTaskCardStyle, animateCardLayoutChanges, shouldIgnoreTaskCardDrag } from './TaskCard.sortable';
import type { Agent, Priority, Severity, Task } from '@/lib/pmTypes';
import type { AssignableMember } from '@/lib/types';
import { EstimatePicker, formatEstimateDisplay } from '@/components/pm/EstimatePicker';
import { LabelBadge } from '@/components/pm/LabelPicker';
import { useTeamFieldVisibilityForTeam } from '@/hooks/queries';
import { useBoardDisplayStore } from '@/stores/boardDisplayStore';
import { BoardDataContext, BoardCallbacksContext } from './KanbanBoard.contexts';
import { ACTIVE_RUN_STATUSES } from './agentRunConstants';
import { EpicBadge } from './EpicBadge';
import { InlineEpicCell } from './InlineEpicCell';
import { toast } from 'sonner';
import { useQuietDropdownFocusReturn } from '@/components/design-system/use-quiet-dropdown-focus-return';

// ── Shared constants ────────────────────────────────────────────────

const pillBase = 'flex h-5 items-center gap-1 rounded-sm border-[0.5px] px-2 text-[11px] font-medium';


const ALL_PRIORITIES: Priority[] = ['urgent', 'high', 'medium', 'low', 'none'];
const ALL_SEVERITIES: Severity[] = ['critical', 'major', 'minor', 'none'];

// ── Component ───────────────────────────────────────────────────────

interface TaskCardProps {
  task: Task;
  /** @deprecated Use BoardCallbacksContext instead. Kept for backward compat outside KanbanBoard. */
  onOpen?: (task: Task) => void;
  /** @deprecated Use BoardCallbacksContext instead. Kept for backward compat outside KanbanBoard. */
  onOpenAgentRun?: (task: Task) => void;
  isOverlay?: boolean;
  teamName?: string;
  teamColor?: string | null;
  /** @deprecated Use BoardDataContext instead */
  workspaceId?: string;
  /** @deprecated Use BoardDataContext instead */
  assignableMembers?: AssignableMember[];
  /** @deprecated Use BoardDataContext instead */
  ownerNameMap?: Map<string, string>;
  /** @deprecated Use BoardCallbacksContext.onTaskPatched instead */
  onOwnerChanged?: (task: Task) => void;
  /** @deprecated Use BoardCallbacksContext.onTaskPatched instead */
  onPriorityChanged?: (task: Task) => void;
  /** @deprecated Use BoardCallbacksContext.onTaskPatched instead */
  onSeverityChanged?: (task: Task) => void;
  /** @deprecated Use BoardCallbacksContext.onTaskPatched instead */
  onEstimateChanged?: (task: Task) => void;
  showStateBadge?: boolean;
  /** Drag id when the same task can appear twice on a board, e.g. in two owners' swimlanes. Defaults to the task id. */
  dragId?: string;
}

const HOVER_ARM_DELAY_MS = 120;

/** Tooltip for a non-focusable label: renders only the label until the card is hovered. */
function HoverTooltip({ enabled, label, children }: { enabled: boolean; label: React.ReactNode; children: React.ReactElement }) {
  if (!enabled) return children;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side="top">{label}</TooltipContent>
    </Tooltip>
  );
}

const AGENT_OCTAGON_POINTS = '30,2 70,2 98,30 98,70 70,98 30,98 2,70 2,30';

const AWAITING_INPUT_LABELS: Record<string, string> = {
  human_input: 'Awaiting your input',
  awaiting_user_message: 'Awaiting your reply',
  human_approval: 'Awaiting approval',
  authentication: 'Needs auth',
};

function getAwaitingLabel(pauseReason?: string | null): string | null {
  if (!pauseReason || pauseReason === 'none') return null;
  return AWAITING_INPUT_LABELS[pauseReason] ?? 'Awaiting your input';
}

function TaskCardAgentBadge({
  agent,
  isWorking = false,
  latestRunStatus,
}: {
  agent?: Pick<Agent, 'id' | 'name' | 'preset_key' | 'status'> | null;
  isWorking?: boolean;
  latestRunStatus?: string | null;
}) {
  const isGenericAgent = resolveAgentPersonaKey({ agent }) === 'generic';
  const statusDotClassName = latestRunStatus === 'completed'
    ? 'bg-emerald-500 dark:bg-emerald-400'
    : latestRunStatus === 'failed'
      ? 'bg-red-500 dark:bg-red-400'
      : null;

  return (
    <span className="relative block h-7 w-7 shrink-0">
      {isWorking ? (
        <>
          <svg
            viewBox="0 0 100 100"
            aria-hidden="true"
            className="absolute inset-0 h-full w-full overflow-visible motion-safe:animate-spin motion-safe:[animation-duration:2.4s]"
          >
            <polygon
              points={AGENT_OCTAGON_POINTS}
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
          className="h-7 w-7 rounded-none border-0 bg-transparent shadow-none"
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

/**
 * Sortable shell of a board card. dnd-kit re-renders every `useSortable` user on each pointer move
 * while a card is dragged, so this shell stays small and the memoized TaskCardContent skips those renders.
 */
function TaskCardComponent(props: TaskCardProps) {
  const { task, isOverlay = false, showStateBadge = false, dragId, onOpen: onOpenProp } = props;
  const callbacksRef = useContext(BoardCallbacksContext);
  const [hovered, setHovered] = useState(false);
  const hoverTimer = useRef<number | undefined>(undefined);
  // Arm hover tooltips only after the pointer rests on the card, so cards passing under a still pointer
  // during a scroll do not mount tooltips. Tooltips open after 300 ms anyway.
  const armHover = (event: React.PointerEvent) => {
    if (hovered || hoverTimer.current !== undefined || event.buttons !== 0) return;
    hoverTimer.current = window.setTimeout(() => {
      hoverTimer.current = undefined;
      setHovered(true);
    }, HOVER_ARM_DELAY_MS);
  };
  const disarmHover = () => {
    window.clearTimeout(hoverTimer.current);
    hoverTimer.current = undefined;
    setHovered(false);
  };
  useEffect(() => () => window.clearTimeout(hoverTimer.current), []);

  const {
    attributes,
    listeners,
    setNodeRef,
    setActivatorNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: dragId ?? task.id, disabled: isOverlay, animateLayoutChanges: animateCardLayoutChanges });

  const style = getSortableTaskCardStyle({
    transform,
    transition,
    isDragging,
  });
  const setCardNodeRef = useCallback(
    (node: HTMLElement | null) => {
      setNodeRef(node);
      if (!isOverlay) {
        setActivatorNodeRef(node);
      }
    },
    [isOverlay, setActivatorNodeRef, setNodeRef],
  );
  const cardDragListeners = useMemo(() => {
    if (isOverlay || !listeners) return undefined;
    const pointerDown = listeners.onPointerDown as ((event: React.PointerEvent<HTMLElement>) => void) | undefined;
    return {
      ...listeners,
      onPointerDown: (event: React.PointerEvent<HTMLElement>) => {
        if (shouldIgnoreTaskCardDrag(event.target, event.currentTarget)) {
          return;
        }
        pointerDown?.(event);
      },
    };
  }, [isOverlay, listeners]);
  const openTask = () => (callbacksRef?.current.onOpen ?? onOpenProp)?.(task);

  return (
    <article
      ref={setCardNodeRef}
      style={style}
      data-pm-task-card="true"
      data-pm-task-card-id={task.id}
      {...(!isOverlay ? attributes : {})}
      {...(cardDragListeners ?? {})}
      role="button"
      tabIndex={0}
      // Hover tooltips mount only while the pointer rests on the card; pointer passes during a drag are skipped.
      // pointermove also arms a card that was under the pointer when a drag ended.
      onPointerEnter={armHover}
      onPointerMove={armHover}
      onPointerLeave={disarmHover}
      onClick={openTask}
      onKeyDown={(event) => {
        if (event.target !== event.currentTarget) return;
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          openTask();
        }
      }}
      className={cn(
        // isolate: without it, each column scroll step caused 85-330 ms paint long tasks in Chrome on large boards.
        'group/card relative isolate shrink-0 rounded-lg border border-border/60 bg-card shadow-sm transition-all overflow-hidden',
        !isOverlay && 'cursor-grab touch-none select-none active:cursor-grabbing',
        'hover:border-border hover:shadow-md',
        isDragging && 'opacity-50',
        isOverlay && 'opacity-80 ring-1 ring-primary/30 shadow-2xl',
        showStateBadge && task.state_color && 'flex flex-row',
      )}
    >
      <TaskCardContent {...props} hovered={hovered} />
    </article>
  );
}

interface TaskCardContentProps extends TaskCardProps {
  /**
   * Each Radix tooltip or menu root adds about 20 React fibers, and React walks every card's fibers on
   * each drag move. Tooltips on plain labels mount only while the card is hovered, and menus mount when opened.
   */
  hovered: boolean;
}

function TaskCardContentComponent({
  hovered,
  task,
  onOpen: onOpenProp,
  onOpenAgentRun: onOpenAgentRunProp,
  isOverlay = false,
  teamName,
  teamColor,
  workspaceId: workspaceIdProp,
  assignableMembers: assignableMembersProp,
  ownerNameMap: ownerNameMapProp,
  onOwnerChanged,
  onPriorityChanged,
  onSeverityChanged,
  onEstimateChanged,
  showStateBadge = false,
}: TaskCardContentProps) {
  // Consume board contexts (null when used outside KanbanBoard)
  const boardData = useContext(BoardDataContext);
  const callbacksRef = useContext(BoardCallbacksContext);

  // Resolve values: context first, then prop fallback
  const workspaceId = boardData?.workspaceId ?? workspaceIdProp;
  const assignableMembers = boardData?.assignableMembers ?? assignableMembersProp;
  const ownerNameMap = boardData?.ownerNameMap ?? ownerNameMapProp;
  const agentById = boardData?.agentById;
  const linkedEpic = task.epic_id ? boardData?.epicById.get(task.epic_id) : undefined;
  const latestRunAgent = agentById && task.latest_run_agent_id ? agentById.get(task.latest_run_agent_id) ?? null : null;
  const onOpen = callbacksRef?.current.onOpen ?? onOpenProp;
  const onOpenAgentRun = callbacksRef?.current.onOpenAgentRun ?? onOpenAgentRunProp ?? onOpen;
  const onTaskPatched = callbacksRef?.current.onTaskPatched;

  const [priorityOpen, setPriorityOpen] = useState(false);
  const [severityOpen, setSeverityOpen] = useState(false);
  const priorityTriggerRef = useQuietDropdownFocusReturn(priorityOpen);
  const severityTriggerRef = useQuietDropdownFocusReturn(severityOpen);
  const fieldVis = useTeamFieldVisibilityForTeam(workspaceId ?? '', task.team_id);
  const displayProps = useBoardDisplayStore((s) => s.properties);
  const vis = useMemo(() => ({
    task_id: displayProps.task_id,
    task_type: fieldVis.task_type && displayProps.task_type,
    priority: fieldVis.priority && displayProps.priority,
    severity: fieldVis.severity && displayProps.severity,
    agent: displayProps.agent,
    epic: fieldVis.epic && displayProps.epic,
    sprint: (fieldVis.sprint ?? true) && (displayProps.sprint ?? true),
    labels: (fieldVis.labels ?? true) && displayProps.labels,
    estimate: fieldVis.estimate && displayProps.estimate,
    due_date: fieldVis.due_date && displayProps.due_date,
    blocked: fieldVis.blocked && displayProps.blocked,
    assignee: displayProps.assignee,
  }), [fieldVis, displayProps]);

  const due = useMemo(() => {
    if (!task.deadline) return null;
    const date = parseISO(task.deadline);
    const today = startOfDay(new Date());
    const overdue = isBefore(date, today) && !task.completed;
    const daysAway = differenceInDays(date, today);
    const approaching = !task.completed && !overdue && daysAway <= 3;
    return {
      label: format(date, 'MMM d'),
      overdue,
      approaching,
    };
  }, [task.deadline, task.completed]);

  const severityCfg = task.severity !== 'none' && task.severity in SEVERITY_CONFIG
    ? SEVERITY_CONFIG[task.severity]
    : null;
  const blockedLabel = useMemo(() => {
    if (!task.blocked) return null;
    if (task.blocked_by_count && task.blocked_by_count > 0) {
      if (task.blocked_by_count === 1 && task.blocked_by_tasks?.[0]) {
        return `Blocked by ${task.blocked_by_tasks[0].task_key}`;
      }
      return `Blocked by ${task.blocked_by_count} tasks`;
    }
    if (task.blocker?.trim()) {
      return 'External blocker';
    }
    return 'Blocked';
  }, [task.blocked, task.blocked_by_count, task.blocked_by_tasks, task.blocker]);

  const priorityCfg = PRIORITY_CONFIG[task.priority];
  const taskTypeCfg = TASK_TYPE_CONFIG[task.task_type];
  const ownerMemberIds = task.owner_member_ids ?? [];
  const currentOwnerName = useMemo(() => {
    if (ownerMemberIds.length === 0) return null;
    return ownerMemberIds
      .map((ownerId) => ownerNameMap?.get(ownerId) ?? 'Unknown owner')
      .join(', ');
  }, [ownerMemberIds, ownerNameMap]);
  const shouldShowAgentRow = vis.agent && !!task.latest_run_agent_id;
  const hasActiveRun =
    shouldShowAgentRow
    && !isOverlay
    && !!task.latest_run_id
    && !!task.latest_run_status
    && ACTIVE_RUN_STATUSES.has(task.latest_run_status);
  const awaitingLabel = task.latest_run_status === 'paused'
    ? getAwaitingLabel(task.latest_run_pause_reason)
    : null;
  const runTimeLabel = task.latest_run_at
    ? `Last run ${formatDistanceToNow(new Date(task.latest_run_at), { addSuffix: true })}`
    : 'Last run';
  const agentStatusLabel = awaitingLabel
    ?? (task.latest_run_status === 'running'
      ? 'Running'
      : task.latest_run_status === 'queued'
        ? 'Queued'
        : task.latest_run_status === 'paused'
          ? 'Paused'
          : task.latest_run_status === 'failed'
            ? 'Failed'
            : task.latest_run_status === 'completed'
              ? 'Completed'
              : 'Last run');
  const agentTooltipLabel = awaitingLabel
    ? `${awaitingLabel}${latestRunAgent?.name ? ` · ${latestRunAgent.name}` : ''} · Open run`
    : hasActiveRun
      ? `${runTimeLabel}${latestRunAgent?.name ? `: ${latestRunAgent.name}` : ''} · Open run`
      : `${runTimeLabel}${latestRunAgent?.name ? `: ${latestRunAgent.name}` : ''}`;
  const handleAgentClick = useCallback(
    (e: React.MouseEvent | React.KeyboardEvent) => {
      e.stopPropagation();
      e.preventDefault();
      onOpenAgentRun?.(task);
    },
    [onOpenAgentRun, task],
  );
  const handleAssignOwner = useCallback(
    async (ownerIds: string[]) => {
      if (!workspaceId) return;
      try {
        const result = await pmTaskService.update(workspaceId, task.id, { owner_member_ids: ownerIds });
        if (result.data?.task) {
          (onTaskPatched ?? onOwnerChanged)?.(result.data.task);
        } else {
          toast.error(result.error || 'Failed to update owners');
        }
      } catch {
        toast.error('Failed to update owners');
      }
    },
    [workspaceId, task.id, onTaskPatched, onOwnerChanged],
  );

  const handleChangePriority = useCallback(
    async (priority: Priority) => {
      if (!workspaceId || priority === task.priority) {
        setPriorityOpen(false);
        return;
      }
      try {
        const result = await pmTaskService.update(workspaceId, task.id, { priority });
        if (result.data?.task) {
          (onTaskPatched ?? onPriorityChanged)?.(result.data.task);
        }
      } catch {
        // Board will show stale data until next refresh
      }
      setPriorityOpen(false);
    },
    [workspaceId, task.id, task.priority, onTaskPatched, onPriorityChanged],
  );

  const handleChangeSeverity = useCallback(
    async (severity: Severity) => {
      if (!workspaceId || severity === task.severity) {
        setSeverityOpen(false);
        return;
      }
      try {
        const result = await pmTaskService.update(workspaceId, task.id, { severity });
        if (result.data?.task) {
          (onTaskPatched ?? onSeverityChanged)?.(result.data.task);
        }
      } catch {
        // Board will show stale data until next refresh
      }
      setSeverityOpen(false);
    },
    [workspaceId, task.id, task.severity, onTaskPatched, onSeverityChanged],
  );

  const handleChangeEpic = useCallback(
    async (_taskId: string, patch: Partial<Task>) => {
      if (!workspaceId || !onTaskPatched) return;
      try {
        const { data, error } = await pmTaskService.update(workspaceId, task.id, {
          epic_id: patch.epic_id ?? '',
        });
        if (error || !data?.task) {
          toast.error(error || 'Failed to update epic');
          return;
        }
        // Cleared fields may be omitted by the API; explicitly clear them in the board merge.
        onTaskPatched({
          ...data.task,
          epic_id: data.task.epic_id ?? undefined,
          epic_name: data.task.epic_name ?? undefined,
        });
      } catch {
        toast.error('Failed to update epic');
      }
    },
    [workspaceId, task.id, onTaskPatched],
  );

  const handleChangeEstimate = useCallback(
    async (_display: string, apiValue: number | undefined) => {
      if (!workspaceId || apiValue === task.estimate) return;
      try {
        const result = await pmTaskService.update(workspaceId, task.id, { estimate: apiValue ?? 0 });
        if (result.data?.task) {
          (onTaskPatched ?? onEstimateChanged)?.(result.data.task);
        }
      } catch {
        // Board will show stale data until next refresh
      }
    },
    [workspaceId, task.id, task.estimate, onTaskPatched, onEstimateChanged],
  );

  const canEditEpic = !!(boardData && workspaceId && onTaskPatched && !isOverlay);
  const shouldShowTaskKey = vis.task_id && !!task.task_key;
  const taskTitleText = shouldShowTaskKey ? `${task.task_key}: ${task.name}` : task.name;
  const titleIsLong = taskTitleText.length > 60;
  const taskTitleContent = (
    <>
      {shouldShowTaskKey ? (
        <>
          <span className="font-mono text-[13px] text-muted-foreground">{task.task_key}:</span>{' '}
        </>
      ) : null}
      {task.name}
    </>
  );

  // Menu roots mount only while open, like InlineEpicCell, so closed cards stay light.
  const severityTrigger = severityCfg ? (
    <button
      ref={severityTriggerRef}
      type="button"
      className={cn(pillBase, 'border-border bg-muted/50 transition-colors hover:bg-muted', severityCfg.color)}
      onClick={(e) => { e.stopPropagation(); setSeverityOpen(true); }}
    >
      <SeverityIcon severity={task.severity} className="h-3 w-3" />
      {severityCfg.label}
    </button>
  ) : null;
  const priorityTrigger = (
    <button
      ref={priorityTriggerRef}
      type="button"
      aria-label={`Priority: ${priorityCfg.label}`}
      className={cn(
        'flex h-6 shrink-0 items-center rounded-sm border-[0.5px] bg-muted/50 px-1 transition-colors hover:bg-muted',
        PRIORITY_BORDER_COLOR[task.priority],
      )}
      onClick={(e) => { e.stopPropagation(); setPriorityOpen(true); }}
    >
      <PriorityIcon priority={task.priority} className="h-4 w-4" />
    </button>
  );

  return (
    <>
      {/* State color accent bar (member board only) */}
      {showStateBadge && task.state_color && (
        <div className="w-0.5 shrink-0 self-stretch rounded-l-lg" style={{ backgroundColor: task.state_color }} />
      )}
      <div className="p-3 flex-1 min-w-0">
      {/* Row 1: State badge + Team */}
      {((showStateBadge && task.state_name) || teamName) && (
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        {showStateBadge && task.state_name && (
          <span className={cn(pillBase, 'shrink-0 border-border bg-muted/50 text-muted-foreground')}>
            <StateTypeIcon stateType={(task.state_type as import('@/lib/pmTypes').StateType) ?? 'unstarted'} className="h-3 w-3" />
            {task.state_name}
          </span>
        )}

        <span className="flex-1" />

        {teamName && (
              <span className={cn(pillBase, 'shrink-0 border-border bg-muted/50 text-muted-foreground')}>
                <TeamLabel team={{ name: teamName, color: teamColor }} />
              </span>
        )}
      </div>
      )}

      {/* Row 2: Title + Task-type icon (right) */}
      {task.recurring_template_id ? (
        <div className="mt-3">
          <RecurringTemplateBadge compact occurrenceNumber={task.recurring_occurrence_number} />
        </div>
      ) : null}
      <div className="mb-3.5 mt-2 flex items-start gap-2">
        {titleIsLong && hovered ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <h4 className="m-0 flex-1 line-clamp-2 text-[0.84375rem] tracking-(--text-body--letter-spacing) font-medium leading-snug text-foreground">
                {taskTitleContent}
              </h4>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="max-w-[300px]">{taskTitleText}</TooltipContent>
          </Tooltip>
        ) : (
          <h4 className="m-0 flex-1 line-clamp-2 text-[0.84375rem] tracking-(--text-body--letter-spacing) font-medium leading-snug text-foreground">
            {taskTitleContent}
          </h4>
        )}
        {vis.task_type && (
          <HoverTooltip enabled={hovered} label={taskTypeCfg.label}>
            <span className="shrink-0">
              <TaskTypeIcon taskType={task.task_type} className="h-[18px] w-[18px]" />
            </span>
          </HoverTooltip>
        )}
      </div>

      {/* Epic row */}
      {vis.epic && (task.epic_id || canEditEpic) && (
        <div className="mt-1.5 flex min-w-0">
          {canEditEpic && boardData ? (
            <div data-no-task-card-drag="true" className="min-w-0" onKeyDown={(event) => event.stopPropagation()}>
              <InlineEpicCell
                task={task}
                epicMap={boardData.epicById}
                onUpdate={handleChangeEpic}
                triggerClassName="p-0"
              />
            </div>
          ) : (
            <EpicBadge name={linkedEpic?.name ?? task.epic_name ?? 'Unknown'} color={linkedEpic?.color} />
          )}
        </div>
      )}

      {/* Sprint row */}
      {vis.sprint && task.sprint_name && (
        <div className="mt-1 flex items-center gap-1.5 text-xs text-muted-foreground">
          <SprintIcon className="h-3 w-3 shrink-0 text-muted-foreground" />
          <span className="truncate">{task.sprint_name}</span>
        </div>
      )}

      {/* Row 3: Property pills */}
      <div className="mt-2 flex flex-wrap items-center gap-1.5">
        {/* Severity pill — clickable dropdown */}
        {vis.severity && (severityCfg && workspaceId ? (!severityOpen ? severityTrigger : (
          <QuietDropdownRoot open={severityOpen} onOpenChange={setSeverityOpen}>
                <QuietDropdownTrigger asChild>{severityTrigger}</QuietDropdownTrigger>
            {severityOpen && (
              <PMDropdownContent
                className="w-[180px] p-0"
                align="start"
                side="bottom"
                onClick={(e) => e.stopPropagation()}
                onKeyDown={(e) => e.stopPropagation()}
              >
                <QuietDropdownOptions searchPlaceholder="Search...">
                    <QuietDropdownEmpty className="py-3 text-center text-xs text-muted-foreground">No match</QuietDropdownEmpty>
                    <QuietDropdownGroup>
                      {ALL_SEVERITIES.map((sev) => {
                        const cfg = SEVERITY_CONFIG[sev];
                        return (
                          <QuietDropdownItem data-checked={task.severity === sev}
                            key={sev}
                            value={sev} keywords={[cfg.label]}
                            onSelect={() => handleChangeSeverity(sev)}
                            className="flex items-center gap-2 text-xs"
                          >
                            <SeverityIcon severity={sev} className="h-3.5 w-3.5" />
                            <span>{cfg.label}</span>

                          </QuietDropdownItem>
                        );
                      })}
                    </QuietDropdownGroup>
                  </QuietDropdownOptions>
              </PMDropdownContent>
            )}
          </QuietDropdownRoot>
        )) : severityCfg ? (
              <span className={cn(pillBase, 'border-border bg-muted/50', severityCfg.color)}>
                <SeverityIcon severity={task.severity} className="h-3 w-3" />
                {severityCfg.label}
              </span>
        ) : null)}

        {vis.blocked && task.blocked && blockedLabel && (
          <HoverTooltip enabled={hovered} label={blockedLabel}>
            <span className={cn(pillBase, 'border-red-300 bg-red-50 text-red-600 dark:border-red-800 dark:bg-red-950/50 dark:text-red-400')}>
              <Alert01Icon className="h-3 w-3" />
              {blockedLabel}
            </span>
          </HoverTooltip>
        )}

        {/* Labels */}
        {vis.labels && task.labels && task.labels.length > 0 && task.labels.map((label) => (
          <LabelBadge key={label.id} label={label} />
        ))}
      </div>

      {/* Row 4: Footer - priority, due date, estimate + assignee */}
      <div data-task-card-footer="true" className="mt-2 flex items-center gap-1.5">
        <div data-task-card-footer-metadata="true" className="flex min-w-0 items-center gap-1.5">
          {/* Priority pill — clickable dropdown (hidden when 'none') */}
          {vis.priority && task.priority !== 'none' && (workspaceId ? (!priorityOpen ? (
            // The tooltip stays mounted because the button can hold keyboard focus.
            <Tooltip>
              <TooltipTrigger asChild>{priorityTrigger}</TooltipTrigger>
              <TooltipContent side="top">Priority: {priorityCfg.label}</TooltipContent>
            </Tooltip>
          ) : (
            <QuietDropdownRoot open={priorityOpen} onOpenChange={setPriorityOpen}>
              <QuietDropdownTrigger asChild>{priorityTrigger}</QuietDropdownTrigger>
              {priorityOpen && (
                <PMDropdownContent
                  className="w-[180px] p-0"
                  align="start"
                  side="bottom"
                  onClick={(e) => e.stopPropagation()}
                  onKeyDown={(e) => e.stopPropagation()}
                >
                  <QuietDropdownOptions searchPlaceholder="Search...">
                      <QuietDropdownEmpty className="py-3 text-center text-xs text-muted-foreground">No match</QuietDropdownEmpty>
                      <QuietDropdownGroup>
                        {ALL_PRIORITIES.map((p) => {
                          const cfg = PRIORITY_CONFIG[p];
                          return (
                            <QuietDropdownItem data-checked={task.priority === p}
                              key={p}
                              value={p} keywords={[cfg.label]}
                              onSelect={() => handleChangePriority(p)}
                              className="flex items-center gap-2 text-xs"
                            >
                              <PriorityIcon priority={p} className="h-3.5 w-3.5" />
                              <span>{cfg.label}</span>

                            </QuietDropdownItem>
                          );
                        })}
                      </QuietDropdownGroup>
                    </QuietDropdownOptions>
                </PMDropdownContent>
              )}
            </QuietDropdownRoot>
          )) : (
            <HoverTooltip enabled={hovered} label={`Priority: ${priorityCfg.label}`}>
              <span className={cn(
                'flex h-6 shrink-0 items-center rounded-sm border-[0.5px] bg-muted/50 px-1',
                PRIORITY_BORDER_COLOR[task.priority],
              )}>
                <PriorityIcon priority={task.priority} className="h-4 w-4" />
              </span>
            </HoverTooltip>
          ))}
          {vis.due_date && due && (
            <HoverTooltip enabled={hovered} label={`${due.overdue ? 'Overdue' : due.approaching ? 'Due soon' : 'Due date'}: ${due.label}`}>
              <span className={cn(
                pillBase,
                due.overdue
                  ? 'border-red-300 bg-red-50 text-red-600 dark:border-red-800 dark:bg-red-950/50 dark:text-red-400'
                  : due.approaching
                    ? 'border-amber-300 bg-amber-50 text-amber-600 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-400'
                    : 'border-border bg-muted/50 text-muted-foreground',
              )}>
                <Calendar03Icon className="h-3 w-3 shrink-0" />
                {due.label}
              </span>
            </HoverTooltip>
          )}
          {vis.estimate && task.estimate != null && (workspaceId ? (
            <span data-no-task-card-drag="true" onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
              <EstimatePicker
                lazyMount
                value={task.estimate != null ? String(task.estimate) : ''}
                teamId={task.team_id}
                onChange={handleChangeEstimate}
                className={cn(pillBase, 'border-border bg-muted/50 text-muted-foreground hover:bg-muted cursor-pointer')}
              />
            </span>
          ) : task.estimate != null ? (
            <span className={cn(pillBase, 'border-border bg-muted/50 text-muted-foreground')}>
              {formatEstimateDisplay(task.estimate, task.team_id)}
            </span>
          ) : null)}
        </div>
        <span className="flex-1" />
        <div data-task-card-footer-owners="true" data-no-task-card-drag="true" className="flex min-w-0 items-center gap-1.5">
          {/* Assignee avatar / assign button */}
          {vis.assignee && (assignableMembers && workspaceId ? (
            <MultiMemberPickerPopover allowRemoveUnavailable lazyMount
              values={ownerMemberIds}
              members={assignableMembers}
              onChange={(nextOwnerIds) => {
                void handleAssignOwner(nextOwnerIds);
              }}
              align="end"
              triggerClassName="group shrink-0 overflow-visible rounded-full px-0 py-0 hover:bg-transparent focus-visible:ring-2 focus-visible:ring-primary/40"
              triggerLabel={ownerMemberIds.length > 0 ? undefined : 'Assign owner'}
              contentClassName="w-[220px]"
              renderTrigger={() => {
                return ownerMemberIds.length > 0 ? (
                  <OwnerAvatarStack
                    memberIds={ownerMemberIds}
                    nameMap={ownerNameMap}
                    members={assignableMembers}
                    size="sm"
                    max={3}
                    showSingleName={false}
                    showHoverList={hovered}
                  />
                ) : (
                  <span className="flex h-7 w-7 items-center justify-center rounded-full border border-dashed border-border bg-muted/40 text-muted-foreground transition-colors group-hover:border-solid group-hover:bg-accent group-hover:text-foreground">
                    <UserAdd01Icon className="h-3.5 w-3.5" />
                  </span>
                );
              }}
            />
          ) : (
            <HoverTooltip enabled={hovered} label={currentOwnerName || 'Unassigned'}>
              <span className="shrink-0">
                {currentOwnerName ? (
                  <UserAvatar name={currentOwnerName} className="h-7 w-7" />
                ) : (
                  <span className="flex h-7 w-7 items-center justify-center rounded-full border border-dashed border-border bg-muted/40 text-muted-foreground">
                    <UserAdd01Icon className="h-3.5 w-3.5" />
                  </span>
                )}
              </span>
            </HoverTooltip>
          ))}
        </div>
      </div>
      {/* Agent row: fixed placement for latest/relevant agent run state */}
      {shouldShowAgentRow && (
        <div
          data-task-card-agent-row="true"
          className="mt-2 flex min-w-0 items-center"
        >
          <Tooltip>
            <TooltipTrigger asChild>
              {isOverlay ? (
                <span
                  className={cn(
                    'flex h-7 min-w-0 flex-1 items-center gap-2 rounded-sm text-xs',
                    awaitingLabel
                      ? 'text-amber-700 dark:text-amber-300'
                      : task.latest_run_status === 'failed'
                        ? 'text-red-600 dark:text-red-400'
                        : task.latest_run_status === 'running'
                          ? 'text-emerald-700 dark:text-emerald-400'
                        : 'text-muted-foreground',
                  )}
                  aria-label={agentTooltipLabel}
                >
                  <TaskCardAgentBadge
                    agent={latestRunAgent}
                    isWorking={hasActiveRun}
                    latestRunStatus={task.latest_run_status}
                  />
                  <span data-task-card-agent-label="true" className="min-w-0 flex-1 truncate font-medium">
                    {agentStatusLabel}
                    {latestRunAgent?.name ? ` · ${latestRunAgent.name}` : ''}
                  </span>
                </span>
              ) : (
                <button
                  type="button"
                  onClick={handleAgentClick}
                  onPointerDown={(e) => e.stopPropagation()}
                  onMouseDown={(e) => e.stopPropagation()}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      handleAgentClick(e);
                    }
                  }}
                  className={cn(
                    'flex h-7 min-w-0 flex-1 items-center gap-2 rounded-sm text-left text-xs transition-colors hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40',
                    awaitingLabel
                      ? 'text-amber-700 dark:text-amber-300'
                      : task.latest_run_status === 'failed'
                        ? 'text-red-600 dark:text-red-400'
                        : task.latest_run_status === 'running'
                          ? 'text-emerald-700 dark:text-emerald-400'
                        : 'text-muted-foreground',
                  )}
                  aria-label={agentTooltipLabel}
                >
                  <TaskCardAgentBadge
                    agent={latestRunAgent}
                    isWorking={hasActiveRun}
                    latestRunStatus={task.latest_run_status}
                  />
                  <span data-task-card-agent-label="true" className="min-w-0 flex-1 truncate font-medium">
                    {agentStatusLabel}
                    {latestRunAgent?.name ? ` · ${latestRunAgent.name}` : ''}
                  </span>
                </button>
              )}
            </TooltipTrigger>
            <TooltipContent side="top">{agentTooltipLabel}</TooltipContent>
          </Tooltip>
        </div>
      )}
      </div>
    </>
  );
}

function stringArrayEqual(prev: string[] | undefined, next: string[] | undefined) {
  if (prev === next) return true;
  if (!prev || !next) return prev === next;
  if (prev.length !== next.length) return false;
  return prev.every((value, index) => value === next[index]);
}

function labelsEqual(prev: Task['labels'], next: Task['labels']) {
  if (prev === next) return true;
  if (!prev || !next) return prev === next;
  if (prev.length !== next.length) return false;
  return prev.every((label, index) => {
    const nextLabel = next[index];
    return label.id === nextLabel.id
      && label.name === nextLabel.name
      && label.color === nextLabel.color
      && label.archived === nextLabel.archived;
  });
}

function dependencyTasksEqual(prev: Task['blocked_by_tasks'], next: Task['blocked_by_tasks']) {
  if (prev === next) return true;
  if (!prev || !next) return prev === next;
  if (prev.length !== next.length) return false;
  return prev.every((task, index) => {
    const nextTask = next[index];
    return task.id === nextTask.id
      && task.task_key === nextTask.task_key
      && task.name === nextTask.name
      && task.completed === nextTask.completed;
  });
}

function renderedTaskFieldsEqual(prev: Task, next: Task) {
  if (prev === next) return true;

  return prev.id === next.id
    && prev.updated_at === next.updated_at
    && prev.display_id === next.display_id
    && prev.task_key === next.task_key
    && prev.name === next.name
    && prev.task_type === next.task_type
    && prev.deadline === next.deadline
    && prev.completed === next.completed
    && prev.severity === next.severity
    && prev.priority === next.priority
    && prev.estimate === next.estimate
    && prev.team_id === next.team_id
    && stringArrayEqual(prev.owner_member_ids, next.owner_member_ids)
    && prev.blocked === next.blocked
    && prev.blocker === next.blocker
    && prev.blocked_by_count === next.blocked_by_count
    && dependencyTasksEqual(prev.blocked_by_tasks, next.blocked_by_tasks)
    && prev.recurring_template_id === next.recurring_template_id
    && prev.recurring_occurrence_number === next.recurring_occurrence_number
    && prev.state_color === next.state_color
    && prev.state_name === next.state_name
    && prev.state_type === next.state_type
    && prev.epic_name === next.epic_name
    && prev.epic_id === next.epic_id
    && prev.sprint_name === next.sprint_name
    && labelsEqual(prev.labels, next.labels)
    && prev.latest_run_id === next.latest_run_id
    && prev.latest_run_agent_id === next.latest_run_agent_id
    && prev.latest_run_status === next.latest_run_status
    && prev.latest_run_pause_reason === next.latest_run_pause_reason
    && prev.latest_run_at === next.latest_run_at;
}

function taskCardPropsEqual(prev: TaskCardProps, next: TaskCardProps) {
  return renderedTaskFieldsEqual(prev.task, next.task)
    && prev.isOverlay === next.isOverlay
    && prev.teamName === next.teamName
    && prev.teamColor === next.teamColor
    && prev.showStateBadge === next.showStateBadge;
}

const TaskCardContent = memo(TaskCardContentComponent, (prev, next) => taskCardPropsEqual(prev, next) && prev.hovered === next.hovered);
TaskCardContent.displayName = 'TaskCardContent';

export const TaskCard = memo(TaskCardComponent, (prev, next) => taskCardPropsEqual(prev, next) && prev.dragId === next.dragId);
TaskCard.displayName = 'TaskCard';
