import { memo, useContext, useMemo } from 'react';
import { SortableContext, verticalListSortingStrategy } from '@dnd-kit/sortable';
import { Loading01Icon, PlusSignIcon } from '@/lib/icons';
import { ChartColumnIcon, StickyNote01Icon } from '@/lib/pmIcons';
import { StateTypeIcon } from '@/lib/pmConstants';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { Button } from '@/components/ui/button';
import type { TaskStateColumn } from '@/lib/pmTypes';
import { BoardCallbacksContext, BoardDataContext, DragPreviewContext } from './KanbanBoard.contexts';
import { getPMBoardScrollContainerClassName, useActiveTask } from './KanbanBoard.dnd';
import { StateDropBlock } from './StateDropBlock';
import { TaskCard } from './TaskCard';
import type { BoardColumnDef } from './swimlaneLanes';

/** Droppable ids of the per-state blocks in category columns. */
export const STATE_DROP_PREFIX = 'state-drop:';

interface BoardCategoryColumnProps {
  column: BoardColumnDef;
  /** The state columns this category merges, in state order. */
  stateColumns: TaskStateColumn[];
  loadingStateIds: Record<string, boolean>;
}

/** One column per state category; its tasks are the merged state columns, each card showing its state. */
export const BoardCategoryColumn = memo(function BoardCategoryColumn({ column, stateColumns, loadingStateIds }: BoardCategoryColumnProps) {
  const { automatedStateIds, findTeamName, findTeamColor } = useContext(BoardDataContext)!;
  const callbacksRef = useContext(BoardCallbacksContext)!;
  const activeTask = useActiveTask(useContext(DragPreviewContext)!);
  const tasks = useMemo(() => stateColumns.flatMap((state) => state.tasks), [stateColumns]);
  const sortableItems = useMemo(() => tasks.map((task) => task.id), [tasks]);
  const remaining = stateColumns.reduce((sum, state) => sum + state.task_count - state.tasks.length, 0);
  const loadingMore = stateColumns.some((state) => loadingStateIds[state.state.id]);
  const firstState = column.states[0];

  return (
    <section className="relative flex h-full min-w-[300px] flex-1 basis-[300px] flex-col" data-category-column={column.key}>
      <header className="group/header flex items-center justify-between px-3 pt-4 pb-3">
        <div className="min-w-0">
          <div className="flex min-w-0 items-center gap-1.5 text-sm font-semibold">
            <StateTypeIcon stateType={column.stateType} className="h-4 w-4 shrink-0" />
            <span className="min-w-0 truncate">{column.label}</span>
          </div>
          <p className="mt-1 flex items-center gap-3 text-xs text-muted-foreground">
            <QuickTooltip label={`${column.taskCount} ${column.taskCount === 1 ? 'task' : 'tasks'}`}>
              <span className="inline-flex items-center gap-1.5">
                <StickyNote01Icon className="h-3 w-3" />
                {column.taskCount}
              </span>
            </QuickTooltip>
            <QuickTooltip label={`${column.pointTotal} estimate ${column.pointTotal === 1 ? 'point' : 'points'}`}>
              <span className="inline-flex items-center gap-1.5">
                <ChartColumnIcon className="h-3 w-3" />
                {column.pointTotal}
              </span>
            </QuickTooltip>
          </p>
        </div>
        {firstState && (
          <QuickTooltip label="Create task">
            <Button variant="ghost" size="icon" className="h-7 w-7" onClick={() => callbacksRef.current.onCreate(firstState.id)}>
              <PlusSignIcon className="h-4 w-4" />
            </Button>
          </QuickTooltip>
        )}
      </header>

      <SortableContext items={sortableItems} strategy={verticalListSortingStrategy}>
        <div className={getPMBoardScrollContainerClassName({ variant: 'state', isOver: false })}>
          {tasks.map((task) => (
            <TaskCard key={task.id} task={task} teamName={findTeamName(task.team_id)} teamColor={findTeamColor(task.team_id)} showStateBadge />
          ))}
          {remaining > 0 ? (
            <Button
              variant="ghost"
              size="sm"
              className="w-full text-xs text-muted-foreground"
              disabled={loadingMore}
              onClick={() => {
                for (const state of stateColumns) if (state.has_more) callbacksRef.current.onLoadMore(state.state.id);
              }}
            >
              {loadingMore && <Loading01Icon className="h-3.5 w-3.5 animate-spin" />}
              Show {remaining} more
            </Button>
          ) : null}
        </div>
      </SortableContext>

      {activeTask && (
        <div className="absolute inset-x-1 bottom-2 top-[60px] z-20 flex flex-col gap-2 overflow-y-auto bg-background/94 p-2 backdrop-blur-[1px]">
          {column.states.length > 0 ? (
            column.states.map((state) => (
              <StateDropBlock
                key={state.id}
                droppableId={`${STATE_DROP_PREFIX}${state.id}`}
                name={automatedStateIds?.has(state.id) ? `${state.name} · Auto-run` : state.name}
                isCurrent={state.id === activeTask.workflow_state_id}
              />
            ))
          ) : (
            <div className="flex flex-1 items-center justify-center rounded-md border border-dashed border-border/60 px-4 text-center text-xs text-muted-foreground">
              No {column.label.toLowerCase()} states in this workflow
            </div>
          )}
        </div>
      )}
    </section>
  );
});
