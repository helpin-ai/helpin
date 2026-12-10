import { useDroppable } from '@dnd-kit/core';
import { cn } from '@/lib/utils';

/** One drop zone per workflow state, shown over a category column while a card is dragged. */
export function StateDropBlock({
  droppableId,
  name,
  isCurrent,
  compact = false,
}: {
  droppableId: string;
  name: string;
  isCurrent: boolean;
  compact?: boolean;
}) {
  const { setNodeRef, isOver } = useDroppable({ id: droppableId, disabled: isCurrent });

  return (
    <div
      ref={setNodeRef}
      className={cn(
        'flex items-center justify-center rounded-md border border-dashed px-3 text-center text-xs font-medium transition-[background-color,border-color,color,opacity] duration-150',
        compact ? 'min-h-9 flex-none py-1.5' : 'min-h-8 max-h-28 flex-1',
        isCurrent ? 'border-border/50 bg-muted/45 text-muted-foreground/60' : 'border-border bg-background/90 text-foreground/80',
        isOver && 'border-primary bg-primary/10 text-primary ring-1 ring-primary/20',
      )}
    >
      <span className="truncate">{name}</span>
      {isCurrent && <span className="ml-1 text-[10px] font-normal">Current</span>}
    </div>
  );
}
