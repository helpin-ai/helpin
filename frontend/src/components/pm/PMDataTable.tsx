import { useCallback, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  useReactTable,
  getCoreRowModel,
  getSortedRowModel,
  flexRender,
  type ColumnDef,
  type VisibilityState,
  type OnChangeFn,
  type SortingState,
  type ColumnSizingState,
} from '@tanstack/react-table';
import { useVirtualizer } from '@tanstack/react-virtual';
import { useTableSurface } from '@/hooks/useTableSurface';
import {
  TABLE_CONTAINER,
  TABLE_HEADER,
  TABLE_HEADER_CELL,
  TABLE_HEADER_CELL_SORTABLE,
  TABLE_ROW,
  TABLE_CELL,
  ROW_HEIGHT,
  dynamicCellStyle,
  resolveColumnRuntimeSize,
  virtualRowStyle,
} from '@/lib/tableStyles';
import {
  TableColumnHeader,
  TableSummaryFooter,
  type TableAggregationType,
  type TableSummaryColumnSpec,
} from '@/components/ui/data-table-primitives';

interface PMDataTableProps<T> {
  data: T[];
  label: string;
  getRowId?: (row: T) => string;
  columns: ColumnDef<T, any>[];
  columnIcons?: Record<string, ReactNode>;
  columnVisibility?: VisibilityState;
  onColumnVisibilityChange?: OnChangeFn<VisibilityState>;
  onRowClick?: (row: T) => void;
  sorting?: SortingState;
  onSortingChange?: OnChangeFn<SortingState>;
  columnSizing?: ColumnSizingState;
  onColumnSizingChange?: OnChangeFn<ColumnSizingState>;
  hideHeader?: boolean;
  showFooterSummary?: boolean;
  defaultSummaryAggregations?: Record<string, TableAggregationType>;
  summaryStorageKey?: string;
  containerClassName?: string;
  bodyClassName?: string;
  bodyStyle?: React.CSSProperties;
}

export function PMDataTable<T>({
  data,
  label,
  getRowId,
  columns,
  columnIcons,
  columnVisibility,
  onColumnVisibilityChange,
  onRowClick,
  sorting,
  onSortingChange,
  columnSizing,
  onColumnSizingChange,
  hideHeader = false,
  showFooterSummary = false,
  defaultSummaryAggregations,
  summaryStorageKey,
  containerClassName,
  bodyClassName,
  bodyStyle,
}: PMDataTableProps<T>) {
  const [internalSorting, setInternalSorting] = useState<SortingState>([]);
  const [internalColumnSizing, setInternalColumnSizing] = useState<ColumnSizingState>({});
  const resolvedSorting = sorting ?? internalSorting;
  const resolvedColumnSizing = columnSizing ?? internalColumnSizing;
  const setResolvedColumnSizing = onColumnSizingChange ?? setInternalColumnSizing;

  const resetColumnSize = useCallback(
    (columnId: string) => {
      setResolvedColumnSizing((prev) => {
        const next = { ...prev };
        delete next[columnId];
        return next;
      });
    },
    [setResolvedColumnSizing],
  );

  const table = useReactTable({
    data,
    getRowId,
    columns,
    state: {
      columnVisibility,
      sorting: resolvedSorting,
      columnSizing: resolvedColumnSizing,
    },
    onColumnVisibilityChange,
    onSortingChange: onSortingChange ?? setInternalSorting,
    onColumnSizingChange: setResolvedColumnSizing,
    enableColumnResizing: true,
    columnResizeMode: 'onChange',
    getSortedRowModel: getSortedRowModel(),
    getCoreRowModel: getCoreRowModel(),
  });
  const rows = table.getRowModel().rows;
  const scrollRef = useRef<HTMLDivElement>(null);
  const tableSurfaceRef = useTableSurface(scrollRef);
  const estimateSize = useCallback(() => ROW_HEIGHT, []);
  const virtualizer = useVirtualizer({
    useAnimationFrameWithResizeObserver: true,
    getItemKey: useCallback((index: number) => rows[index].id, [rows]),
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize,
    overscan: 8,
  });

  const summaryColumns = useMemo<TableSummaryColumnSpec<T>[]>(() => {
    if (!showFooterSummary) return [];
    const headers = table.getHeaderGroups()[0]?.headers ?? [];
    return headers.map((header) => {
      const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(header.column, resolvedColumnSizing);
      return {
        id: header.column.id,
        defSize,
        runtimeSize,
        isResized,
        minFlexWidth: 200,
        valueType: 'text',
        getValue: (row: T) => (row as Record<string, unknown>)[header.column.id],
      };
    });
  }, [showFooterSummary, table, resolvedColumnSizing, columnVisibility]);

  return (
    <div
      ref={tableSurfaceRef}
      data-table-surface="pm"
      role="region"
      aria-label={label}
      tabIndex={0}
      className={containerClassName ?? bodyClassName ?? TABLE_CONTAINER}
      style={bodyStyle}
    >
      <div className="shared-table-sheet flex min-h-full flex-col">
        {/* Header */}
        {!hideHeader ? (
          <div className={TABLE_HEADER}>
            {table.getHeaderGroups().map((headerGroup) => (
              <div key={headerGroup.id} className="flex items-center">
                {headerGroup.headers.map((header) => {
                  const defSize = header.column.columnDef.size ?? 150;
                  const runtimeSize = header.getSize();
                  const isResized = !!resolvedColumnSizing[header.column.id];
                  const canSort = header.column.getCanSort();
                  return (
                    <div
                      key={header.id}
                      data-column={header.column.id}
                      className={`${TABLE_HEADER_CELL} ${canSort ? TABLE_HEADER_CELL_SORTABLE : ''}`}
                      style={dynamicCellStyle(defSize, runtimeSize, isResized, 200)}
                    >
                      <TableColumnHeader
                        header={header}
                        icon={columnIcons?.[header.column.id]}
                        canHide={Boolean(onColumnVisibilityChange)}
                        onResetWidth={resetColumnSize}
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
            ))}
          </div>
        ) : null}

        {/* Body */}
        <div
          className="flex-1"
          style={{ height: `${virtualizer.getTotalSize()}px`, minHeight: `${virtualizer.getTotalSize()}px`, position: 'relative', width: '100%' }}
        >
          {virtualizer.getVirtualItems().map((virtualRow) => {
            const row = rows[virtualRow.index];
            if (!row) return null;
            return (
              <div
                key={row.id}
                ref={virtualizer.measureElement}
                data-index={virtualRow.index}
                className={`${TABLE_ROW}${onRowClick ? '' : ' cursor-default!'}`}
                onClick={onRowClick ? () => onRowClick(row.original) : undefined}
                style={virtualRowStyle(virtualRow.start)}
              >
                {row.getVisibleCells().map((cell) => {
                  const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(cell.column, resolvedColumnSizing);
                  return (
                    <div
                      key={cell.id}
                      data-column={cell.column.id}
                      className={`${TABLE_CELL} overflow-hidden`}
                      style={dynamicCellStyle(defSize, runtimeSize, isResized, 200)}
                    >
                      {flexRender(cell.column.columnDef.cell, cell.getContext())}
                    </div>
                  );
                })}
              </div>
            );
          })}
        </div>

        {showFooterSummary && summaryColumns.length > 0 && (
          <TableSummaryFooter
            columns={summaryColumns}
            rows={data}
            defaultAggregations={defaultSummaryAggregations}
            storageKey={summaryStorageKey}
          />
        )}
      </div>
    </div>
  );
}
