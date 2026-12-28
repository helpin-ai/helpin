import type { Table, VisibilityState } from '@tanstack/react-table';
import { ColumnsThreeCogIcon } from '@/lib/icons';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { FieldsPopoverContent } from '@/components/ui/data-table-primitives';

const NON_TOGGLEABLE = new Set(['select', 'actions']);

export function ColumnVisibilityPopover<T>({
  table,
  visibilityState,
  lockedColumnIds,
}: {
  table: Table<T>;
  visibilityState: VisibilityState;
  lockedColumnIds?: ReadonlySet<string>;
}) {
  const columns = table
    .getAllLeafColumns()
    .filter((col) => !NON_TOGGLEABLE.has(col.id));

  const options = columns.map((col) => ({
    id: col.id,
    label: typeof col.columnDef.header === 'string' ? col.columnDef.header : col.id,
    visible: visibilityState[col.id] !== false,
    locked: lockedColumnIds?.has(col.id) || !col.getCanHide(),
  }));

  const visibleCount = options.filter((o) => o.visible).length;

  return (
    <Popover>
      <QuickTooltip label="Manage fields">
        <PopoverTrigger asChild>
          <Button
            variant="ghost"
            size="sm"
            className="h-7 gap-1.5 px-2 text-ui font-medium text-muted-foreground hover:text-foreground"
            aria-label="Display settings"
          >
            <ColumnsThreeCogIcon className="size-3.5" />
            <span className="max-[365px]:hidden">Fields</span>
            <span className="text-xs tabular-nums text-muted-foreground/75 max-[365px]:hidden">{visibleCount}</span>
          </Button>
        </PopoverTrigger>
      </QuickTooltip>
      <PopoverContent
        align="end"
        sideOffset={4}
        className="w-auto bg-popover p-0 shadow-lg"
      >
        <FieldsPopoverContent
          options={options}
          onToggle={(id) => {
            const col = columns.find((c) => c.id === id);
            col?.toggleVisibility(visibilityState[id] === false);
          }}
          onShowAll={() => {
            for (const col of columns) {
              if (visibilityState[col.id] === false) col.toggleVisibility(true);
            }
          }}
          onHideAll={() => {
            for (const col of columns) {
              if (visibilityState[col.id] !== false && !lockedColumnIds?.has(col.id) && col.getCanHide()) {
                col.toggleVisibility(false);
              }
            }
          }}
        />
      </PopoverContent>
    </Popover>
  );
}
