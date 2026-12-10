import { memo, useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import type { Header, Table } from '@tanstack/react-table';
import {
  ArrowDown01Icon,
  ArrowDown02Icon,
  ArrowUp02Icon,
  Cancel01Icon,
  Copy01Icon,
  PlusSignIcon,
  RotateLeft01Icon,
  Search01Icon,
  Tick01Icon,
  ViewOffIcon,
} from '@/lib/icons';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Switch } from '@/components/ui/switch';
import {
  TABLE_FOOTER_CELL,
  TABLE_FOOTER_ROW,
  TABLE_HEADER_CELL_ACTIONS,
  TABLE_PINNED_LEFT,
  TABLE_PINNED_LEFT_NAME,
  TABLE_PINNED_RIGHT,
  TABLE_RESIZE_HANDLE,
  TABLE_RESIZE_HANDLE_ACTIVE,
  dynamicCellStyle,
  pinnedStyle,
} from '@/lib/tableStyles';
import { cn } from '@/lib/utils';

// ── Clarify-style Column Header with Icon, Gradient Chevron & Menu ──────────

interface TableColumnHeaderProps<T> {
  header: Header<T, unknown>;
  label: ReactNode;
  icon?: ReactNode;
  canHide?: boolean;
  onResetWidth?: (columnId: string) => void;
  /** Render inside a wrapper (e.g. SortableTableHeader) when reorder mode is active */
  disableMenu?: boolean;
  /** Optional extra className on the inner flex container */
  className?: string;
}

export function TableColumnHeader<T>({
  header,
  label,
  icon,
  canHide = true,
  onResetWidth,
  disableMenu = false,
  className,
}: TableColumnHeaderProps<T>) {
  const column = header.column;
  const canSort = column.getCanSort();
  const sorted = column.getIsSorted();
  const canResize = column.getCanResize();
  const isResizing = column.getIsResizing();
  const canToggleVisibility = canHide && column.getCanHide();
  const hasMenu = !disableMenu && (canSort || canToggleVisibility || Boolean(onResetWidth));

  const headerInner = (
    <div className={cn('relative flex h-full w-full min-w-0 items-center gap-1.5 pr-1', className)}>
      {icon && (
        <span className="flex shrink-0 items-center text-muted-foreground/75 [&>svg]:size-3.5" aria-hidden="true">
          {icon}
        </span>
      )}
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {sorted === 'asc' && (
        <ArrowUp02Icon className="size-3 shrink-0 text-foreground/80" />
      )}
      {sorted === 'desc' && (
        <ArrowDown02Icon className="size-3 shrink-0 text-foreground/80" />
      )}
      {hasMenu && (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute top-0 right-0 flex h-full items-center opacity-0 transition-opacity group-hover/table-header:opacity-100 group-data-[state=open]/table-header:opacity-100"
        >
          <span className="h-full w-2.5 bg-gradient-to-r from-transparent to-[var(--table-header-hover)]" />
          <span className="flex h-full items-center bg-[var(--table-header-hover)] pr-0.5 text-muted-foreground">
            <ArrowDown01Icon className="size-3" />
          </span>
        </span>
      )}
    </div>
  );

  const resizeHandle = canResize ? (
    <div
      onMouseDown={header.getResizeHandler()}
      onTouchStart={header.getResizeHandler()}
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => {
        e.stopPropagation();
        column.resetSize();
        onResetWidth?.(column.id);
      }}
      aria-label="Resize column"
      className={cn(TABLE_RESIZE_HANDLE, isResizing && TABLE_RESIZE_HANDLE_ACTIVE)}
    />
  ) : null;

  if (!hasMenu) {
    return (
      <>
        {headerInner}
        {resizeHandle}
      </>
    );
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            className="flex h-full w-full min-w-0 cursor-pointer items-center text-left focus:outline-none"
            onClick={(e) => e.stopPropagation()}
          >
            {headerInner}
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="start"
          className="w-44 bg-popover shadow-lg"
          onClick={(e) => e.stopPropagation()}
        >
          {canSort && (
            <>
              <DropdownMenuItem
                onClick={() => column.toggleSorting(false)}
                className="flex items-center justify-between text-ui"
              >
                <span className="flex items-center gap-2">
                  <ArrowUp02Icon className="size-3.5 text-muted-foreground" />
                  Sort ascending
                </span>
                {sorted === 'asc' && <Tick01Icon className="size-3.5 text-[var(--brand-500)]" />}
              </DropdownMenuItem>
              <DropdownMenuItem
                onClick={() => column.toggleSorting(true)}
                className="flex items-center justify-between text-ui"
              >
                <span className="flex items-center gap-2">
                  <ArrowDown02Icon className="size-3.5 text-muted-foreground" />
                  Sort descending
                </span>
                {sorted === 'desc' && <Tick01Icon className="size-3.5 text-[var(--brand-500)]" />}
              </DropdownMenuItem>
              {sorted && (
                <DropdownMenuItem
                  onClick={() => column.clearSorting()}
                  className="flex items-center gap-2 text-ui"
                >
                  <Cancel01Icon className="size-3.5 text-muted-foreground" />
                  Clear sort
                </DropdownMenuItem>
              )}
            </>
          )}
          {canSort && (canToggleVisibility || onResetWidth) && <DropdownMenuSeparator />}
          {onResetWidth && (
            <DropdownMenuItem
              onClick={() => {
                column.resetSize();
                onResetWidth(column.id);
              }}
              className="flex items-center gap-2 text-ui"
            >
              <RotateLeft01Icon className="size-3.5 text-muted-foreground" />
              Reset width
            </DropdownMenuItem>
          )}
          {canToggleVisibility && (
            <DropdownMenuItem
              onClick={() => column.toggleVisibility(false)}
              className="flex items-center gap-2 text-ui"
            >
              <ViewOffIcon className="size-3.5 text-muted-foreground" />
              Hide field
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {resizeHandle}
    </>
  );
}

// ── Clarify-style Floating Cell Copy Action Pill ────────────────────────────

export const TableCellCopyAction = memo(function TableCellCopyAction({
  value,
  label = 'Copy',
}: {
  value: string | null | undefined;
  label?: string;
}) {
  const [copied, setCopied] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => () => clearTimeout(timerRef.current), []);

  if (!value) return null;

  return (
    <div
      data-cell-action=""
      className="absolute top-1/2 right-1 z-20 hidden h-6 -translate-y-1/2 items-center gap-0.5 rounded-md bg-[var(--table-surface)]/95 p-0.5 shadow-xs ring-1 ring-border/70 group-hover/tablecell:flex group-focus-within/tablecell:hidden"
      onClick={(e) => e.stopPropagation()}
    >
      <button
        type="button"
        aria-label={copied ? 'Copied' : label}
        title={copied ? 'Copied' : label}
        onClick={(e) => {
          e.stopPropagation();
          void navigator.clipboard?.writeText(value);
          setCopied(true);
          clearTimeout(timerRef.current);
          timerRef.current = setTimeout(() => setCopied(false), 1400);
        }}
        className="grid size-5 cursor-pointer place-items-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
      >
        {copied ? (
          <Tick01Icon className="size-3 text-emerald-500" />
        ) : (
          <Copy01Icon className="size-3" />
        )}
      </button>
    </div>
  );
});

// ── Clarify-style Compact Pill (Domains, Emails, Tags, Overflow +N more) ───

export function TablePill({
  children,
  href,
  overflowCount,
  className,
}: {
  children: ReactNode;
  href?: string;
  overflowCount?: number;
  className?: string;
}) {
  const pillClasses = cn(
    'inline-flex h-5 max-w-full min-w-0 items-center rounded-full border border-border/50 bg-muted/85 px-2 text-xs font-medium whitespace-nowrap text-foreground/85 transition-colors',
    href && 'hover:border-border hover:bg-muted hover:text-foreground',
    className,
  );

  return (
    <div className="flex min-w-0 max-w-full items-center gap-1.5 overflow-hidden">
      {href ? (
        <a
          href={href}
          target={href.startsWith('http') ? '_blank' : undefined}
          rel={href.startsWith('http') ? 'noopener noreferrer' : undefined}
          onClick={(e) => e.stopPropagation()}
          className={pillClasses}
        >
          <span className="min-w-0 truncate">{children}</span>
        </a>
      ) : (
        <span className={pillClasses}>
          <span className="min-w-0 truncate">{children}</span>
        </span>
      )}
      {overflowCount != null && overflowCount > 0 && (
        <span className="shrink-0 text-xs text-muted-foreground">+{overflowCount} more</span>
      )}
    </div>
  );
}

// ── Deterministic Clarify-style Gradient Monogram (Square or Circle) ───────

const MONOGRAM_GRADIENTS = [
  'from-violet-400 to-purple-600 text-white',
  'from-sky-400 to-blue-600 text-white',
  'from-emerald-400 to-teal-600 text-white',
  'from-amber-400 to-orange-500 text-white',
  'from-rose-400 to-pink-600 text-white',
  'from-indigo-400 to-blue-600 text-white',
  'from-lime-400 to-green-600 text-white',
  'from-cyan-400 to-sky-600 text-white',
];

function hashSeed(seed: string): number {
  let h = 0;
  for (let i = 0; i < seed.length; i += 1) {
    h = ((h << 5) - h + seed.charCodeAt(i)) | 0;
  }
  return Math.abs(h);
}

export const TableMonogram = memo(function TableMonogram({
  name,
  shape = 'square',
  className,
}: {
  name: string;
  shape?: 'square' | 'circle';
  className?: string;
}) {
  const initial = (name.trim().charAt(0) || '?').toUpperCase();
  const gradient = MONOGRAM_GRADIENTS[hashSeed(name || '?') % MONOGRAM_GRADIENTS.length];
  return (
    <span
      aria-hidden="true"
      className={cn(
        'inline-flex size-5 shrink-0 items-center justify-center bg-gradient-to-tr text-[11px] font-semibold select-none',
        shape === 'circle' ? 'rounded-full' : 'rounded-[4px]',
        gradient,
        className,
      )}
    >
      {initial}
    </span>
  );
});

// ── Clarify-style Fields Popover (Searchable, Toggle Switches, Sections) ───

export interface FieldToggleOption {
  id: string;
  label: string;
  visible: boolean;
  locked?: boolean;
}

export function FieldsPopoverContent({
  options,
  onToggle,
  onShowAll,
  onHideAll,
  footer,
}: {
  options: FieldToggleOption[];
  onToggle: (id: string) => void;
  onShowAll?: () => void;
  onHideAll?: () => void;
  footer?: ReactNode;
}) {
  const [query, setQuery] = useState('');
  const normalized = query.trim().toLowerCase();

  const filtered = useMemo(
    () => (normalized ? options.filter((o) => o.label.toLowerCase().includes(normalized)) : options),
    [options, normalized],
  );
  const shown = useMemo(() => filtered.filter((o) => o.visible), [filtered]);
  const hidden = useMemo(() => filtered.filter((o) => !o.visible), [filtered]);

  return (
    <div className="flex w-64 flex-col overflow-hidden" onClick={(e) => e.stopPropagation()}>
      <div className="flex items-center gap-2 border-b border-border/70 px-2.5 py-2">
        <Search01Icon className="size-3.5 shrink-0 text-muted-foreground" />
        <input
          type="text"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search fields..."
          className="w-full bg-transparent text-ui text-foreground placeholder:text-muted-foreground focus:outline-none"
        />
        {query && (
          <button
            type="button"
            onClick={() => setQuery('')}
            aria-label="Clear field search"
            className="text-muted-foreground hover:text-foreground"
          >
            <Cancel01Icon className="size-3" />
          </button>
        )}
      </div>

      <div className="max-h-[340px] overflow-y-auto p-1.5">
        {shown.length > 0 && (
          <div>
            <div className="flex items-center justify-between px-2 py-1 text-[11px] font-medium text-muted-foreground">
              <span>Shown in view</span>
              {onHideAll && shown.some((o) => !o.locked) && (
                <button
                  type="button"
                  onClick={onHideAll}
                  className="cursor-pointer text-[11px] font-medium text-[var(--brand-500)] hover:underline dark:text-[var(--brand-300)]"
                >
                  Hide all
                </button>
              )}
            </div>
            <div className="space-y-0.5">
              {shown.map((opt) => (
                <div
                  key={opt.id}
                  onClick={() => {
                    if (!opt.locked) onToggle(opt.id);
                  }}
                  className={cn(
                    'flex items-center justify-between rounded-md px-2 py-1.5 text-ui transition-colors',
                    opt.locked ? 'opacity-60' : 'cursor-pointer hover:bg-muted/70',
                  )}
                >
                  <span className="min-w-0 truncate pr-2 text-foreground/90">{opt.label}</span>
                  <Switch
                    checked={opt.visible}
                    disabled={opt.locked}
                    onCheckedChange={() => {
                      if (!opt.locked) onToggle(opt.id);
                    }}
                    onClick={(e) => e.stopPropagation()}
                    className="scale-75"
                    aria-label={`Toggle ${opt.label}`}
                  />
                </div>
              ))}
            </div>
          </div>
        )}

        {hidden.length > 0 && (
          <div className={cn(shown.length > 0 && 'mt-2 border-t border-border/60 pt-2')}>
            <div className="flex items-center justify-between px-2 py-1 text-[11px] font-medium text-muted-foreground">
              <span>More fields ({hidden.length})</span>
              {onShowAll && (
                <button
                  type="button"
                  onClick={onShowAll}
                  className="cursor-pointer text-[11px] font-medium text-[var(--brand-500)] hover:underline dark:text-[var(--brand-300)]"
                >
                  Show all
                </button>
              )}
            </div>
            <div className="space-y-0.5">
              {hidden.map((opt) => (
                <div
                  key={opt.id}
                  onClick={() => onToggle(opt.id)}
                  className="flex cursor-pointer items-center justify-between rounded-md px-2 py-1.5 text-ui transition-colors hover:bg-muted/70"
                >
                  <span className="min-w-0 truncate pr-2 text-muted-foreground">{opt.label}</span>
                  <Switch
                    checked={opt.visible}
                    onCheckedChange={() => onToggle(opt.id)}
                    onClick={(e) => e.stopPropagation()}
                    className="scale-75"
                    aria-label={`Toggle ${opt.label}`}
                  />
                </div>
              ))}
            </div>
          </div>
        )}

        {filtered.length === 0 && (
          <div className="py-4 text-center text-xs text-muted-foreground">No matching fields</div>
        )}
      </div>

      {footer && (
        <div className="border-t border-border/60 p-1.5">{footer}</div>
      )}
    </div>
  );
}

// ── Right-Pinned `+` Add/Manage Field Header Cell ──────────────────────────

const NON_TOGGLEABLE_IDS = new Set(['select', 'actions']);

export function TableAddFieldHeaderCell<T>({
  table,
  style,
  lockedColumnIds,
}: {
  table: Table<T>;
  style?: CSSProperties;
  lockedColumnIds?: ReadonlySet<string>;
}) {
  const leafColumns = table
    .getAllLeafColumns()
    .filter((col) => !NON_TOGGLEABLE_IDS.has(col.id));

  const options: FieldToggleOption[] = leafColumns.map((col) => ({
    id: col.id,
    label: typeof col.columnDef.header === 'string' ? col.columnDef.header : col.id,
    visible: col.getIsVisible(),
    locked: lockedColumnIds?.has(col.id) || !col.getCanHide(),
  }));

  const handleToggle = (id: string) => {
    const col = leafColumns.find((c) => c.id === id);
    col?.toggleVisibility(!col.getIsVisible());
  };

  const handleShowAll = () => {
    for (const col of leafColumns) {
      if (!col.getIsVisible()) col.toggleVisibility(true);
    }
  };

  const handleHideAll = () => {
    for (const col of leafColumns) {
      if (col.getIsVisible() && !lockedColumnIds?.has(col.id) && col.getCanHide()) {
        col.toggleVisibility(false);
      }
    }
  };

  return (
    <div className={TABLE_HEADER_CELL_ACTIONS} style={style}>
      <Popover>
        <PopoverTrigger asChild>
          <button
            type="button"
            aria-label="Manage fields"
            title="Show or hide fields"
            className="grid size-[36px] cursor-pointer place-items-center text-muted-foreground transition-colors hover:bg-[var(--table-header-hover)] hover:text-foreground focus-visible:outline-none data-[state=open]:bg-[var(--table-header-hover)] data-[state=open]:text-foreground"
          >
            <PlusSignIcon className="size-3.5" />
          </button>
        </PopoverTrigger>
        <PopoverContent
          align="end"
          sideOffset={4}
          className="w-auto bg-popover p-0 shadow-lg"
        >
          <FieldsPopoverContent
            options={options}
            onToggle={handleToggle}
            onShowAll={handleShowAll}
            onHideAll={handleHideAll}
          />
        </PopoverContent>
      </Popover>
    </div>
  );
}

// ── Clarify-style Sticky Summary / Aggregation Footer Row ──────────────────

export type TableAggregationType =
  | 'none'
  | 'count'
  | 'filled'
  | 'empty'
  | 'percent_filled'
  | 'percent_empty'
  | 'sum'
  | 'average'
  | 'min'
  | 'max';

export interface TableSummaryColumnSpec<T> {
  id: string;
  defSize: number;
  runtimeSize: number;
  isResized: boolean;
  minFlexWidth?: number;
  pinnedLeftOffset?: number;
  isPinnedLeftEdge?: boolean;
  isPinnedRight?: boolean;
  isSelect?: boolean;
  isActions?: boolean;
  valueType?: 'text' | 'number' | 'currency' | 'percent';
  getValue?: (row: T) => unknown;
  formatNumber?: (value: number) => string;
}

const AGGREGATION_LABELS: Record<TableAggregationType, string> = {
  none: 'None',
  count: 'Count',
  filled: 'Filled',
  empty: 'Empty',
  percent_filled: '% Filled',
  percent_empty: '% Empty',
  sum: 'Sum',
  average: 'Average',
  min: 'Min',
  max: 'Max',
};

const AGGREGATION_SHORT_LABELS: Record<TableAggregationType, string> = {
  none: '',
  count: 'Count',
  filled: 'Filled',
  empty: 'Empty',
  percent_filled: 'Filled',
  percent_empty: 'Empty',
  sum: 'Sum',
  average: 'Avg',
  min: 'Min',
  max: 'Max',
};

const UNIVERSAL_AGGREGATIONS: TableAggregationType[] = [
  'none',
  'count',
  'filled',
  'empty',
  'percent_filled',
  'percent_empty',
];

const NUMERIC_AGGREGATIONS: TableAggregationType[] = [
  'sum',
  'average',
  'min',
  'max',
];

function isFilledValue(val: unknown): boolean {
  if (val === null || val === undefined) return false;
  if (typeof val === 'string') return val.trim().length > 0;
  if (Array.isArray(val)) return val.length > 0;
  return true;
}

function computeAggregation<T>(
  rows: T[],
  type: TableAggregationType,
  spec: TableSummaryColumnSpec<T>,
): string | null {
  if (type === 'none') return null;
  const total = rows.length;
  if (type === 'count') return new Intl.NumberFormat().format(total);

  const getter = spec.getValue;
  const values = getter ? rows.map(getter) : rows;
  const filledCount = values.filter(isFilledValue).length;
  const emptyCount = total - filledCount;

  if (type === 'filled') return new Intl.NumberFormat().format(filledCount);
  if (type === 'empty') return new Intl.NumberFormat().format(emptyCount);
  if (type === 'percent_filled') {
    const pct = total === 0 ? 0 : Math.round((filledCount / total) * 100);
    return `${pct}%`;
  }
  if (type === 'percent_empty') {
    const pct = total === 0 ? 0 : Math.round((emptyCount / total) * 100);
    return `${pct}%`;
  }

  const nums = values
    .map((v) => (typeof v === 'number' ? v : typeof v === 'string' && v.trim() !== '' ? Number(v) : NaN))
    .filter((n) => Number.isFinite(n));

  if (nums.length === 0) return '0';
  let result = 0;
  if (type === 'sum') result = nums.reduce((a, b) => a + b, 0);
  else if (type === 'average') result = nums.reduce((a, b) => a + b, 0) / nums.length;
  else if (type === 'min') result = Math.min(...nums);
  else if (type === 'max') result = Math.max(...nums);

  if (spec.formatNumber) return spec.formatNumber(result);
  if (spec.valueType === 'currency') {
    return `$${new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 }).format(result)}`;
  }
  if (spec.valueType === 'percent') {
    return `${Math.round(result)}%`;
  }
  return new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 }).format(result);
}

const FOOTER_STORAGE_PREFIX = 'teampulse:table-summary:';

export function TableSummaryFooter<T>({
  columns,
  rows,
  defaultAggregations,
  storageKey,
}: {
  columns: TableSummaryColumnSpec<T>[];
  rows: T[];
  defaultAggregations?: Record<string, TableAggregationType>;
  storageKey?: string;
}) {
  const [aggregations, setAggregations] = useState<Record<string, TableAggregationType>>(() => {
    if (storageKey) {
      try {
        const raw = localStorage.getItem(FOOTER_STORAGE_PREFIX + storageKey);
        if (raw) return { ...defaultAggregations, ...JSON.parse(raw) };
      } catch {
        // ignore storage errors
      }
    }
    return defaultAggregations ?? {};
  });

  const setColumnAggregation = useCallback(
    (colId: string, nextType: TableAggregationType) => {
      setAggregations((prev) => {
        const next = { ...prev, [colId]: nextType };
        if (storageKey) {
          try {
            localStorage.setItem(FOOTER_STORAGE_PREFIX + storageKey, JSON.stringify(next));
          } catch {
            // ignore storage errors
          }
        }
        return next;
      });
    },
    [storageKey],
  );

  return (
    <div className={TABLE_FOOTER_ROW} role="row" aria-label="Table summary">
      {columns.map((col) => {
        const baseStyle = dynamicCellStyle(
          col.defSize,
          col.runtimeSize,
          col.isResized,
          col.minFlexWidth ?? 300,
        );
        const pinStyle =
          col.pinnedLeftOffset !== undefined
            ? pinnedStyle('left', col.pinnedLeftOffset)
            : col.isPinnedRight
              ? pinnedStyle('right', 0)
              : {};
        const pinClass = col.isSelect
          ? cn(TABLE_PINNED_LEFT, 'border-r-0')
          : col.isPinnedLeftEdge
            ? TABLE_PINNED_LEFT_NAME
            : col.pinnedLeftOffset !== undefined
              ? TABLE_PINNED_LEFT
              : col.isPinnedRight
                ? TABLE_PINNED_RIGHT
                : '';

        if (col.isSelect || col.isActions) {
          return (
            <div
              key={col.id}
              className={cn(TABLE_FOOTER_CELL, col.isSelect && 'border-r-0', pinClass)}
              style={{ ...baseStyle, ...pinStyle }}
            />
          );
        }

        const activeType: TableAggregationType = aggregations[col.id] ?? 'none';
        const formatted = computeAggregation(rows, activeType, col);
        const isNumeric = col.valueType === 'number' || col.valueType === 'currency' || col.valueType === 'percent';
        const options = isNumeric
          ? [...UNIVERSAL_AGGREGATIONS, ...NUMERIC_AGGREGATIONS]
          : UNIVERSAL_AGGREGATIONS;

        return (
          <div
            key={col.id}
            className={cn(TABLE_FOOTER_CELL, pinClass)}
            style={{ ...baseStyle, ...pinStyle }}
          >
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button
                  type="button"
                  className={cn(
                    'flex size-full cursor-pointer items-center justify-end gap-1.5 rounded-none px-2 text-ui transition-all hover:bg-[var(--table-row-hover)] focus-visible:outline-none',
                    activeType === 'none'
                      ? 'opacity-0 group-hover/footer-cell:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100'
                      : 'opacity-100',
                  )}
                >
                  {activeType === 'none' ? (
                    <span className="truncate text-xs text-muted-foreground/80">Summary</span>
                  ) : (
                    <span className="flex min-w-0 items-center gap-1.5 truncate tabular-nums">
                      <span className="text-xs font-normal text-muted-foreground">
                        {AGGREGATION_SHORT_LABELS[activeType]}
                      </span>
                      <span className="font-medium text-foreground/90">{formatted}</span>
                    </span>
                  )}
                  <ArrowDown01Icon className="size-3 shrink-0 text-muted-foreground/70" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent
                align="end"
                side="top"
                className="w-40 bg-popover shadow-lg"
              >
                {options.map((opt) => (
                  <DropdownMenuItem
                    key={opt}
                    onClick={() => setColumnAggregation(col.id, opt)}
                    className="flex items-center justify-between text-ui"
                  >
                    <span>{AGGREGATION_LABELS[opt]}</span>
                    {activeType === opt && <Tick01Icon className="size-3.5 text-[var(--brand-500)]" />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        );
      })}
    </div>
  );
}
