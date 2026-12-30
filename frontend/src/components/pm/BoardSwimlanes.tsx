import { memo, useContext, useMemo, useState } from 'react';
import { useDroppable } from '@dnd-kit/core';
import { SortableContext, verticalListSortingStrategy } from '@dnd-kit/sortable';
import { Loading01Icon, UserIcon } from '@/lib/icons';
import { ChartColumnIcon, CheckmarkCircle02Icon, ChevronDownIcon, ChevronRightIcon, StickyNote01Icon } from '@/lib/pmIcons';
import { PriorityIcon, SeverityIcon, SprintIcon, StateTypeIcon, TaskTypeIcon } from '@/lib/pmConstants';
import { TABLE_GROUP_ROW, TABLE_GROUP_ROW_INNER } from '@/lib/tableStyles';
import { BoardScroller } from '@/components/design-system/board-scroller';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type { Priority, Severity, Task, TaskBoardGridCell, TaskType } from '@/lib/pmTypes';
import type { BoardGridLayout } from '@/stores/pmBoardStore';
import { gridCellKey } from '@/stores/pmBoardStore';
import { BoardDataContext, DragPreviewContext } from './KanbanBoard.contexts';
import { useActiveTask } from './KanbanBoard.dnd';
import { EpicColorSwatch } from './EpicColorSwatch';
import { StateDropBlock } from './StateDropBlock';
import { TaskCard } from './TaskCard';
import { UserAvatar } from './UserAvatar';
import { gridDragId, gridDropId, type BoardColumnDef, type BoardSwimlane } from './swimlaneLanes';

const CELL_WIDTH = 'min-w-[300px] flex-1 basis-[300px]';
const NO_TASKS: Task[] = [];

interface BoardSwimlanesProps {
  workspaceId: string;
  groupBy: BoardGridLayout['groupBy'];
  columns: BoardColumnDef[];
  lanes: BoardSwimlane[];
  loading: boolean;
  loadingCells: Record<string, boolean>;
  onLoadMore: (lane: string, column: string) => void;
}

export function BoardSwimlanes({ workspaceId, groupBy, columns, lanes, loading, loadingCells, onLoadMore }: BoardSwimlanesProps) {
  const storageKey = `pm_board_lanes_collapsed_${workspaceId}_${groupBy}`;
  const [collapsed, setCollapsed] = useState<Set<string>>(() => {
    try {
      return new Set(JSON.parse(localStorage.getItem(storageKey) ?? '[]') as string[]);
    } catch {
      return new Set();
    }
  });
  const toggleLane = (key: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      try {
        localStorage.setItem(storageKey, JSON.stringify([...next]));
      } catch {
        // Storage unavailable: collapsed lanes last for this visit only.
      }
      return next;
    });

  return (
    <BoardScroller className="min-h-0 flex-1 overflow-auto" data-pm-board-swimlanes>
      <div className="w-fit min-w-full pb-4">
        <div className="sticky top-0 z-20 flex gap-1.5 bg-background px-0 ui-divider-bottom-fade">
          {columns.map((column) => (
            <div key={column.key} className={cn(CELL_WIDTH, 'relative px-3 pt-3 pb-2')}>
              {column.color && <div className="absolute top-0 left-3 right-3 h-[3px] rounded-b-full" style={{ backgroundColor: column.color }} />}
              <div className="flex min-w-0 items-center gap-1.5 text-sm font-semibold">
                <StateTypeIcon stateType={column.stateType} className="h-4 w-4 shrink-0" />
                <span className="truncate">{column.label}</span>
                <span className="ml-1 text-xs font-normal tabular-nums text-muted-foreground">{column.taskCount}</span>
              </div>
            </div>
          ))}
        </div>

        {loading ? (
          <div className="flex h-32 items-center justify-center text-sm text-muted-foreground">
            <Loading01Icon className="mr-2 h-4 w-4 animate-spin" />
            Loading board...
          </div>
        ) : lanes.length === 0 ? (
          <div className="flex h-32 items-center justify-center text-sm text-muted-foreground">No tasks match these filters</div>
        ) : (
          lanes.map((lane) => (
            <section key={lane.key} className="[contain:inline-size]" aria-label={lane.label} data-swimlane={lane.key}>
              <SwimlaneDivider lane={lane} groupBy={groupBy} expanded={!collapsed.has(lane.key)} onToggle={() => toggleLane(lane.key)} />
              {!collapsed.has(lane.key) && (
                <div className="flex gap-1.5 py-1.5">
                  {columns.map((column) => (
                    <SwimlaneCell
                      key={column.key}
                      lane={lane.key}
                      column={column}
                      cell={lane.cells.get(column.key)}
                      showStateBadge={column.states.length !== 1}
                      isLoadingMore={!!loadingCells[gridCellKey(lane.key, column.key)]}
                      onLoadMore={onLoadMore}
                    />
                  ))}
                </div>
              )}
            </section>
          ))
        )}
      </div>
    </BoardScroller>
  );
}

function SwimlaneDivider({ lane, groupBy, expanded, onToggle }: { lane: BoardSwimlane; groupBy: BoardGridLayout['groupBy']; expanded: boolean; onToggle: () => void }) {
  const { epicById } = useContext(BoardDataContext)!;
  const Chevron = expanded ? ChevronDownIcon : ChevronRightIcon;
  const sharedNote = groupBy === 'owner' ? ', including tasks shared with other members' : '';
  return (
    <button type="button" className={cn(TABLE_GROUP_ROW, 'w-full text-left')} aria-expanded={expanded} onClick={onToggle}>
      <span className={TABLE_GROUP_ROW_INNER}>
        <Chevron className="h-3.5 w-3.5 text-muted-foreground" />
        <LaneIcon lane={lane} groupBy={groupBy} epicColor={lane.key ? epicById.get(lane.key)?.color : undefined} />
        <span>{lane.label}</span>
        <span className="ml-1 flex items-center gap-3 font-normal text-muted-foreground">
          <QuickTooltip label={`${lane.taskCount} ${lane.taskCount === 1 ? 'task' : 'tasks'}${sharedNote}`}>
            <span className="flex items-center gap-1">
              <StickyNote01Icon className="h-3 w-3" /> {lane.taskCount}
            </span>
          </QuickTooltip>
          <QuickTooltip label={`${lane.pointTotal} total ${lane.pointTotal === 1 ? 'point' : 'points'}`}>
            <span className="flex items-center gap-1">
              <ChartColumnIcon className="h-3 w-3" /> {lane.pointTotal}
            </span>
          </QuickTooltip>
          <QuickTooltip label={`${lane.completedPoints} completed ${lane.completedPoints === 1 ? 'point' : 'points'}`}>
            <span className="flex items-center gap-1">
              <CheckmarkCircle02Icon className="h-3 w-3" /> {lane.completedPoints}
            </span>
          </QuickTooltip>
        </span>
      </span>
    </button>
  );
}

function LaneIcon({ lane, groupBy, epicColor }: { lane: BoardSwimlane; groupBy: BoardGridLayout['groupBy']; epicColor?: string | null }) {
  switch (groupBy) {
    case 'owner':
      return lane.member ? (
        <UserAvatar
          name={lane.label}
          avatarUrl={lane.member.avatar_url}
          avatarStyle={lane.member.avatar_style}
          avatarSeed={lane.member.avatar_seed}
          avatarBackgroundMode={lane.member.avatar_background_mode}
          avatarBackgroundColor={lane.member.avatar_background_color}
          className="h-5 w-5 text-[10px]"
        />
      ) : (
        <UserIcon className="h-4 w-4 text-muted-foreground" />
      );
    case 'priority':
      return <PriorityIcon priority={(lane.key || 'none') as Priority} className="h-4 w-4" />;
    case 'severity':
      return <SeverityIcon severity={(lane.key || 'none') as Severity} className="h-4 w-4" />;
    case 'task_type':
      return lane.key ? <TaskTypeIcon taskType={lane.key as TaskType} className="h-4 w-4" /> : null;
    case 'epic':
      return lane.key ? <EpicColorSwatch color={epicColor} /> : null;
    case 'sprint':
      return <SprintIcon className="h-4 w-4 text-muted-foreground" />;
  }
}

interface SwimlaneCellProps {
  lane: string;
  column: BoardColumnDef;
  cell: TaskBoardGridCell | undefined;
  showStateBadge: boolean;
  isLoadingMore: boolean;
  onLoadMore: (lane: string, column: string) => void;
}

const SwimlaneCell = memo(function SwimlaneCell({ lane, column, cell, showStateBadge, isLoadingMore, onLoadMore }: SwimlaneCellProps) {
  const { findTeamName, findTeamColor } = useContext(BoardDataContext)!;
  const activeTask = useActiveTask(useContext(DragPreviewContext)!);
  const singleState = column.states.length === 1 ? column.states[0] : undefined;
  // A single-state cell is one drop target. A category cell shows one block per state while dragging.
  const { setNodeRef, isOver } = useDroppable({ id: singleState ? gridDropId(lane, singleState.id) : `grid-cell:${lane}|${column.key}`, disabled: !singleState });
  const tasks = cell?.tasks ?? NO_TASKS;
  const dragIds = useMemo(() => tasks.map((task) => gridDragId(lane, task.id)), [lane, tasks]);
  const remaining = (cell?.task_count ?? 0) - tasks.length;

  const showStateBlocks = !!activeTask && !singleState;
  const overlayMinHeight = showStateBlocks && column.states.length > 0
    ? Math.max(72, column.states.length * 36 + Math.max(0, column.states.length - 1) * 6 + 12)
    : undefined;

  return (
    <div
      ref={setNodeRef}
      data-swimlane-cell={`${lane}|${column.key}`}
      style={overlayMinHeight ? { minHeight: overlayMinHeight } : undefined}
      className={cn(
        CELL_WIDTH,
        'relative min-h-[72px] rounded-md p-1.5 transition-colors',
        isOver && 'bg-primary/10 ring-1 ring-inset ring-primary/40',
      )}
    >
      <SortableContext items={dragIds} strategy={verticalListSortingStrategy}>
        <div className="space-y-2">
          {tasks.map((task) => (
            <TaskCard key={task.id} dragId={gridDragId(lane, task.id)} task={task} teamName={findTeamName(task.team_id)} teamColor={findTeamColor(task.team_id)} showStateBadge={showStateBadge} />
          ))}
        </div>
      </SortableContext>
      {cell?.has_more ? (
        <Button variant="ghost" size="sm" className="mt-1 w-full text-xs text-muted-foreground" disabled={isLoadingMore} onClick={() => onLoadMore(lane, column.key)}>
          {isLoadingMore && <Loading01Icon className="h-3.5 w-3.5 animate-spin" />}
          Show {remaining} more
        </Button>
      ) : null}
      {showStateBlocks && (
        <div className="absolute inset-0 z-10 rounded-md bg-background/94 p-1.5 backdrop-blur-[1px]">
          <div className="sticky top-[48px] flex max-h-[calc(100dvh-14rem)] flex-col gap-1.5 overflow-y-auto">
            {column.states.length > 0 ? (
              column.states.map((state) => (
                <StateDropBlock key={state.id} droppableId={gridDropId(lane, state.id)} name={state.name} isCurrent={false} compact />
              ))
            ) : (
              <div className="flex min-h-12 items-center justify-center rounded-md border border-dashed border-border/60 px-4 text-center text-xs text-muted-foreground">
                No {column.label.toLowerCase()} states in this workflow
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
});
