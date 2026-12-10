// Shared table design tokens for consistent Clarify-inspired styling across all tables

/** Outer scrollable container */
export const TABLE_CONTAINER = 'min-h-0 flex-1 overflow-auto bg-[var(--table-surface)]';

/** Resting table surface. Matches workspace canvas in dark mode and card in light mode. */
export const TABLE_SURFACE = 'bg-[var(--table-surface)]';

/** Sticky header bar – subtle tinted surface with crisp top & bottom dividers */
export const TABLE_HEADER =
  'shared-table-header sticky top-0 z-10 border-t border-b border-t-[var(--table-border-subtle)] border-b-[var(--table-border-header)] bg-[var(--table-header-bg)]';

/** Repeated column header wrapper rendered under expanded group rows – matches TABLE_HEADER fill across full width */
export const TABLE_GROUP_HEADER_REPEAT =
  'border-b border-[var(--table-border-header)] bg-[var(--table-header-bg)]';

/** Individual header cell – exact 36px Clarify density, subtle vertical hairline, crisp 13px muted ink */
export const TABLE_HEADER_CELL =
  'shared-table-cell group/table-header relative flex h-[36px] shrink-0 items-center border-r border-[var(--table-border-subtle)] bg-[var(--table-header-bg)] px-2.5 text-left text-ui font-medium text-muted-foreground transition-colors';

/** Sortable / menu-enabled header cell */
export const TABLE_HEADER_CELL_SORTABLE =
  'cursor-pointer select-none hover:bg-[var(--table-header-hover)] hover:text-foreground';

/** Data row – pixel-pinned to ROW_HEIGHT (36px) so it matches the virtualizer's translateY spacing. */
export const TABLE_ROW =
  'shared-table-row group/row flex h-[36px] cursor-pointer items-center border-b border-[var(--table-border-subtle)] bg-[var(--table-surface)] text-ui transition-colors hover:bg-[var(--table-row-hover)] data-[state=selected]:bg-[var(--table-row-selected)]';

/** Data cell – crisp vertical spreadsheet hairline between columns */
export const TABLE_CELL =
  'shared-table-cell group/tablecell relative flex shrink-0 items-center self-stretch border-r border-[var(--table-border-subtle)] bg-inherit px-2.5 text-ui';

/** Checkbox column cell – centered in CHECKBOX_COL_SIZE, no right border so it unifies with primary entity column */
export const TABLE_CELL_SELECT =
  'shared-table-cell relative flex shrink-0 items-center justify-center self-stretch border-r-0! bg-inherit';

/** Checkbox column header cell – matches TABLE_CELL_SELECT, no right border */
export const TABLE_HEADER_CELL_SELECT =
  'shared-table-cell relative flex h-[36px] shrink-0 items-center justify-center border-r-0! bg-[var(--table-header-bg)] text-ui font-medium text-muted-foreground';

/** Editable cell inner container – full-bleed subtle hover tint layered over row hover */
export const TABLE_EDITABLE_CELL =
  'flex size-full items-center cursor-pointer transition-colors hover:bg-[var(--table-cell-edit-hover)]';

/** Primary entity name shown in table cells – unified 12.9px across all CRM, PM, and Docs tables. */
export const TABLE_NAME_TEXT = 'text-[12.9px] text-foreground/90';

/** Group header row (for grouped/expandable tables) – pixel-pinned to GROUP_ROW_HEIGHT */
export const TABLE_GROUP_ROW =
  'shared-table-row flex h-[36px] cursor-pointer items-center border-b border-[var(--table-border-subtle)] bg-[var(--table-header-bg)] text-ui font-semibold transition-colors hover:bg-[var(--table-header-hover)]';

/** Inner sticky wrapper for group row content – pins chevron/label to viewport left during horizontal scroll */
export const TABLE_GROUP_ROW_INNER =
  'shared-table-group-inner sticky left-0 z-[1] flex items-center gap-2 px-3';

/**
 * Clarify-style column resize handle:
 * 6px invisible hit target centered on right edge, 1px hairline at rest,
 * smoothly expands to a 3px brand-accent bar on hover/active drag.
 */
export const TABLE_RESIZE_HANDLE =
  'absolute -right-[3px] top-0 z-10 h-full w-1.5 cursor-col-resize touch-none select-none after:pointer-events-none after:absolute after:top-0 after:left-[2.5px] after:h-full after:w-px after:bg-transparent after:transition-all hover:after:left-[1.5px] hover:after:w-[3px] hover:after:bg-[var(--brand-500)] dark:hover:after:bg-[var(--brand-400)]';

export const TABLE_RESIZE_HANDLE_ACTIVE =
  'after:left-[1.5px] after:w-[3px] after:bg-[var(--brand-500)] dark:after:bg-[var(--brand-400)]';

/** Row & header heights for virtualizer estimateSize (36px Clarify density) */
export const HEADER_HEIGHT = 36;
export const ROW_HEIGHT = 36;
export const GROUP_ROW_HEIGHT = 36;

/** Checkbox column width (36px, Clarify !w-9) */
export const CHECKBOX_COL_SIZE = 36;

/** Actions / Add-field right-pinned column width (36px, Clarify !w-9) */
export const ACTIONS_COL_SIZE = 36;

/**
 * Right-pinned actions / add-field header cell – exact 36px sticky right with subtle left hairline.
 */
export const TABLE_HEADER_CELL_ACTIONS =
  'shared-table-cell shared-table-pinned-right sticky right-0 z-[11] ml-auto flex h-[36px] shrink-0 items-center justify-center border-l border-[var(--table-border-subtle)] bg-[var(--table-header-bg)]';

// --- Pinned column tokens ---

/** Pinned cell (left) – keeps subtle right hairline between pinned columns (select overrides with !border-r-0) */
export const TABLE_PINNED_LEFT =
  'shared-table-pinned-left sticky z-[3] border-r border-[var(--table-border-subtle)] bg-[var(--table-surface)]';

/** Pinned cell (left, last in the pinned group) – carries the crisp divider against scrollable columns */
export const TABLE_PINNED_LEFT_NAME =
  'shared-table-pinned-left sticky z-[4] bg-[var(--table-surface)] border-r border-[var(--table-border-header)]';

/** Pinned cell (right) – sticky right with subtle left edge divider */
export const TABLE_PINNED_RIGHT =
  'shared-table-pinned-right sticky right-0 z-[3] ml-auto bg-[var(--table-surface)] border-l border-[var(--table-border-subtle)]';

/** Pinned header cell (left) – higher z-index, keeps subtle hairline between non-select pinned columns */
export const TABLE_PINNED_HEADER_LEFT =
  'shared-table-pinned-left sticky z-[11] border-r border-[var(--table-border-subtle)] bg-[var(--table-header-bg)]';

/** Pinned header cell (left, last in the pinned group) – carries the crisp divider against scrollable columns */
export const TABLE_PINNED_HEADER_LEFT_NAME =
  'shared-table-pinned-left sticky z-[12] bg-[var(--table-header-bg)] border-r border-[var(--table-border-header)]';

/** Pinned header cell (right) – higher z-index, sticky right */
export const TABLE_PINNED_HEADER_RIGHT =
  'shared-table-pinned-right sticky right-0 z-[11] bg-[var(--table-header-bg)] border-l border-[var(--table-border-subtle)]';

/** Checkbox hover-reveal – hidden at rest, revealed on row hover or when checked/indeterminate */
export const TABLE_CHECKBOX_HOVER =
  'opacity-0 transition-opacity group-hover/row:opacity-100 focus-visible:opacity-100 data-[state=checked]:opacity-100 data-[state=indeterminate]:opacity-100 data-checked:opacity-100';

/** Right-pinned row actions button – hidden at rest, revealed on row hover or when menu is open */
export const TABLE_ROW_ACTION_HOVER =
  'opacity-0 transition-opacity group-hover/row:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100';

/** Sticky bottom summary/aggregation footer row */
export const TABLE_FOOTER_ROW =
  'sticky bottom-0 z-20 flex h-[36px] min-w-max items-center border-t border-[var(--table-border-header)] bg-[var(--table-surface)] text-ui';

/** Individual footer summary cell */
export const TABLE_FOOTER_CELL =
  'group/footer-cell relative flex h-full shrink-0 items-center justify-end border-r border-[var(--table-border-subtle)] bg-[var(--table-surface)] px-1 text-ui text-muted-foreground';

/**
 * Returns inline style for pinned columns.
 *
 * Horizontal pinning is a wide-viewport affordance only: below `md` the
 * `.shared-table-pinned-*` rule in index.css drops these back to static so the
 * pinned group cannot swallow a narrow viewport.
 */
export function pinnedStyle(
  position: 'left' | 'right',
  offset: number,
): React.CSSProperties {
  return { position: 'sticky', [position]: offset, zIndex: 2 };
}

/**
 * Returns inline style for a column cell/header based on the size convention.
 * size === 999 means "flex-grow to fill remaining space".
 */
export function cellStyle(size: number, minFlexWidth = 300): React.CSSProperties {
  if (size === 999) {
    return { flex: '1 1 0%', minWidth: minFlexWidth };
  }
  return { width: size };
}

/**
 * Returns inline style accounting for column resizing.
 * If the column has been resized (isResized=true), always use the runtime pixel width.
 * Otherwise, fall back to the original cellStyle logic (flex for 999).
 */
export function dynamicCellStyle(
  defSize: number,
  runtimeSize: number,
  isResized: boolean,
  minFlexWidth = 300,
): React.CSSProperties {
  if (defSize === 999 && !isResized) {
    return { flex: '1 1 0%', minWidth: minFlexWidth };
  }
  return { width: runtimeSize };
}

/**
 * Resolves a column's runtime width, preferring the live columnSizing entry
 * over the column.getSize() reading. Avoids stale sizes inside memoized rows
 * where react-table's internal column.getSize() may not have re-evaluated.
 */
export function resolveColumnRuntimeSize(
  column: { id: string; columnDef: { size?: number }; getSize: () => number },
  columnSizing: Record<string, number>,
): { defSize: number; runtimeSize: number; isResized: boolean } {
  const defSize = column.columnDef.size ?? 150;
  const resized = columnSizing[column.id];
  const runtimeSize = resized ?? column.getSize();
  return { defSize, runtimeSize, isResized: resized !== undefined };
}

let measureCtx: CanvasRenderingContext2D | null | undefined;

function measureTextPx(text: string, font: string): number {
  if (!text) return 0;
  if (measureCtx === undefined) {
    try {
      const isJsdom = typeof navigator !== 'undefined' && /jsdom/i.test(navigator.userAgent);
      const canvas = !isJsdom && typeof document !== 'undefined' ? document.createElement('canvas') : null;
      measureCtx = canvas ? canvas.getContext('2d') : null;
    } catch {
      measureCtx = null;
    }
  }
  if (measureCtx) {
    measureCtx.font = font;
    return measureCtx.measureText(text).width;
  }
  return text.length * 7.6;
}

export interface AutoFitColumnWidthOptions {
  /** Minimum width in px (default: 180) */
  minWidth?: number;
  /** Maximum width cap in px (default: 420) */
  maxWidth?: number;
  /** Fixed pixel allowance for cell padding, icons/avatars, and small breathing room (default: 58) */
  extraPx?: number;
  /** Canvas font matching the cell text (default: 13px medium Inter) */
  font?: string;
}

/**
 * Computes a snug pixel width that fits the longest text in a column without
 * trailing whitespace, clamped between `minWidth` and `maxWidth`.
 */
export function computeAutoFitColumnWidth(
  labels: Iterable<string | null | undefined>,
  options: AutoFitColumnWidthOptions = {},
): number {
  const {
    minWidth = 180,
    maxWidth = 420,
    extraPx = 58,
    font = '450 12.9px "Inter Variable", Inter, ui-sans-serif, system-ui, sans-serif',
  } = options;

  let maxMeasured = 0;
  let count = 0;
  for (const raw of labels) {
    if (++count > 500) break;
    if (!raw) continue;
    const width = measureTextPx(raw, font);
    if (width > maxMeasured) {
      maxMeasured = width;
      if (maxMeasured + extraPx >= maxWidth) return maxWidth;
    }
  }
  if (maxMeasured === 0) return minWidth;
  return Math.min(maxWidth, Math.max(minWidth, Math.ceil(maxMeasured + extraPx)));
}

/**
 * Style for a virtualized row's absolute container. Sized to max-content with
 * minWidth: 100% so the row's background + bottom border extend across the
 * full scrolled width, not just the visible viewport.
 */
export function virtualRowStyle(translateY: number): React.CSSProperties {
  return {
    position: 'absolute',
    top: 0,
    left: 0,
    width: 'max-content',
    minWidth: '100%',
    transform: `translateY(${translateY}px)`,
  };
}

/**
 * Resolves the collective selection state for a grouped row.
 * Returns 'indeterminate' when only some leaf rows are selected.
 */
export function getGroupSelectionState<T>(
  groupRow: {
    getLeafRows: () => Array<{ id: string; getIsGrouped: () => boolean; original?: T }>;
  },
  rowSelection: Record<string, boolean>,
): boolean | 'indeterminate' {
  const leaves = groupRow.getLeafRows().filter((leaf) => !leaf.getIsGrouped());
  if (leaves.length === 0) return false;
  let selected = 0;
  for (const leaf of leaves) {
    if (rowSelection[leaf.id]) selected += 1;
  }
  if (selected === 0) return false;
  if (selected === leaves.length) return true;
  return 'indeterminate';
}

/**
 * Returns the next rowSelection state after toggling all leaves under a group.
 * Pass this to setRowSelection: `setRowSelection((s) => toggleGroupSelection(groupRow, s, checked))`
 */
export function toggleGroupSelection<T>(
  groupRow: {
    getLeafRows: () => Array<{ id: string; getIsGrouped: () => boolean; original?: T }>;
  },
  rowSelection: Record<string, boolean>,
  checked: boolean,
): Record<string, boolean> {
  const leafIds = groupRow.getLeafRows()
    .filter((leaf) => !leaf.getIsGrouped())
    .map((leaf) => leaf.id);
  if (leafIds.length === 0) return rowSelection;
  const next = { ...rowSelection };
  for (const id of leafIds) {
    if (checked) next[id] = true;
    else delete next[id];
  }
  return next;
}
