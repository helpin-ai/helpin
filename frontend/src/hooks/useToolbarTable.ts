import { createContext, useCallback, useContext, type RefObject } from 'react';
import { useTableSurface } from './useTableSurface';

export const TablePageContext = createContext<{
  viewport: HTMLDivElement | null;
  setViewport: (element: HTMLDivElement | null) => void;
  slot: HTMLSpanElement | null;
  setSlot: (element: HTMLSpanElement | null) => void;
  scrollMargin: number;
  setScrollMargin: (height: number) => void;
} | null>(null);

/** Only the page-level list participates. The same tables in detail panels work without a provider. */
export function useToolbarTable(parentRef: RefObject<HTMLDivElement | null>) {
  const surface = useTableSurface(parentRef);
  const scope = useContext(TablePageContext);
  const register = scope?.setViewport;
  const tableSurfaceRef = useCallback((element: HTMLDivElement | null) => {
    if (!element) return;
    const cleanup = surface(element);
    register?.(element);
    return () => {
      register?.(null);
      cleanup?.();
    };
  }, [register, surface]);

  return { tableSurfaceRef, scrollMargin: scope?.scrollMargin ?? 0 };
}
