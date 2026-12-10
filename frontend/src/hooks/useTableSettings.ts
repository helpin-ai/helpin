import { useState, useCallback, useRef, useEffect } from 'react';
import type { VisibilityState, ColumnSizingState } from '@tanstack/react-table';

interface TableSettings {
  columnVisibility: VisibilityState;
  columnSizing: ColumnSizingState;
  columnOrder: string[];
}

const STORAGE_PREFIX = 'teampulse:table-settings:';
const DEBOUNCE_MS = 300;
const DEFAULT_PINNED_START = ['select', 'email'];
const DEFAULT_PINNED_END = ['actions'];

/** Ensures pinned-start columns stay first and pinned-end columns stay last in column order. */
function normalizeColumnOrder(
  order: string[],
  allColumnIds?: string[],
  pinnedStart: readonly string[] = DEFAULT_PINNED_START,
  pinnedEnd: readonly string[] = DEFAULT_PINNED_END,
): string[] {
  if (order.length === 0 && !allColumnIds) return order;

  const pinnedSet = new Set([...pinnedStart, ...pinnedEnd]);
  const base = order.length > 0 ? order : (allColumnIds ?? []);
  const middle = base.filter((id) => !pinnedSet.has(id));

  if (allColumnIds) {
    const existing = new Set(middle);
    for (const id of allColumnIds) {
      if (!pinnedSet.has(id) && !existing.has(id)) {
        middle.push(id);
      }
    }
  }

  const all = allColumnIds ?? order;
  const result: string[] = [];
  for (const id of pinnedStart) {
    if (all.includes(id)) result.push(id);
  }
  result.push(...middle);
  for (const id of pinnedEnd) {
    if (all.includes(id)) result.push(id);
  }
  return result;
}

function loadSettings(tableId: string): Partial<TableSettings> | null {
  try {
    const raw = localStorage.getItem(STORAGE_PREFIX + tableId);
    return raw ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
}

function saveSettings(tableId: string, settings: Partial<TableSettings>) {
  try {
    localStorage.setItem(STORAGE_PREFIX + tableId, JSON.stringify(settings));
  } catch {
    // localStorage may be full or unavailable
  }
}

export function useTableSettings(
  tableId: string,
  defaults: {
    columnVisibility?: VisibilityState;
    columnOrder?: string[];
  } = {},
  /** All column IDs from column definitions, in definition order. Used to reconcile order on visibility changes. */
  allColumnIds?: string[],
  options?: {
    pinnedStart?: readonly string[];
    pinnedEnd?: readonly string[];
  },
) {
  const pinnedStart = options?.pinnedStart ?? DEFAULT_PINNED_START;
  const pinnedEnd = options?.pinnedEnd ?? DEFAULT_PINNED_END;
  const [stored] = useState(() => loadSettings(tableId));

  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>(
    stored?.columnVisibility ?? defaults.columnVisibility ?? {},
  );
  const [columnSizing, setColumnSizing] = useState<ColumnSizingState>(
    stored?.columnSizing ?? {},
  );
  const [columnOrder, setColumnOrderRaw] = useState<string[]>(
    normalizeColumnOrder(
      stored?.columnOrder ?? defaults.columnOrder ?? [],
      allColumnIds,
      pinnedStart,
      pinnedEnd,
    ),
  );

  const setColumnOrder = useCallback(
    (orderOrUpdater: string[] | ((prev: string[]) => string[])) => {
      setColumnOrderRaw((prev) => {
        const next = typeof orderOrUpdater === 'function' ? orderOrUpdater(prev) : orderOrUpdater;
        return normalizeColumnOrder(next, allColumnIds, pinnedStart, pinnedEnd);
      });
    },
    [allColumnIds, pinnedStart, pinnedEnd],
  );

  // When visibility changes, reconcile column order so new columns go before actions
  useEffect(() => {
    if (!allColumnIds) return;
    setColumnOrderRaw((prev) => normalizeColumnOrder(prev, allColumnIds, pinnedStart, pinnedEnd));
  }, [columnVisibility, allColumnIds, pinnedStart, pinnedEnd]);

  // Debounced persistence
  const timerRef = useRef<ReturnType<typeof setTimeout>>(undefined);
  const latestRef = useRef({ columnVisibility, columnSizing, columnOrder });
  latestRef.current = { columnVisibility, columnSizing, columnOrder };

  useEffect(() => {
    clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      saveSettings(tableId, latestRef.current);
    }, DEBOUNCE_MS);
    return () => clearTimeout(timerRef.current);
  }, [tableId, columnVisibility, columnSizing, columnOrder]);

  const resetColumnSize = useCallback(
    (columnId: string) => {
      setColumnSizing((prev) => {
        const next = { ...prev };
        delete next[columnId];
        return next;
      });
    },
    [],
  );

  return {
    columnVisibility,
    setColumnVisibility,
    columnSizing,
    setColumnSizing,
    columnOrder,
    setColumnOrder,
    resetColumnSize,
  };
}
