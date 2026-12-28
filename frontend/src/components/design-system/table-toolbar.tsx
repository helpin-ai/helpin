import { useContext, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { FilterHorizontalIcon } from '@/lib/icons';
import { TablePageContext } from '@/hooks/useToolbarTable';
import { bindTableToolbar } from '@/lib/tableToolbar';
import { Button } from '@/components/ui/button';

export function TablePage({ className, children }: { className: string; children: ReactNode }) {
  const [viewport, setViewport] = useState<HTMLDivElement | null>(null);
  const [slot, setSlot] = useState<HTMLSpanElement | null>(null);
  const [scrollMargin, setScrollMargin] = useState(0);
  return (
    <TablePageContext.Provider value={{ viewport, setViewport, slot, setSlot, scrollMargin, setScrollMargin }}>
      <div className={className}>{children}</div>
    </TablePageContext.Provider>
  );
}

/** Space in the page header for restoring the toolbar without leaving the current row. */
export function TableToolbarSlot() {
  const scope = useContext(TablePageContext);
  return <span className="contents" ref={scope?.setSlot} />;
}

export function TableToolbar({ count, children, padded = false }: {
  count: number;
  children: ReactNode;
  /** Cover the gutter above a table with p-3 content padding. */
  padded?: boolean;
}) {
  const scope = useContext(TablePageContext);
  const { viewport, slot, setScrollMargin } = scope ?? {};
  const controls = useRef<HTMLDivElement>(null);
  const shortcut = useRef<HTMLButtonElement>(null);
  const id = useId();

  useLayoutEffect(() => {
    if (!viewport || !controls.current || !shortcut.current || !setScrollMargin) return;
    return bindTableToolbar(viewport, controls.current, shortcut.current, setScrollMargin);
  }, [viewport, slot, setScrollMargin]);

  if (!scope) return <>{children}</>;
  return (
    <>
      {slot && viewport && createPortal(
        <Button type="button" ref={shortcut} variant="ghost" size="sm" data-table-shortcut=""
          aria-label={count ? `Show table controls, ${count} active ${count === 1 ? 'filter' : 'filters'}` : 'Show table controls'}
          aria-controls={id} className="relative h-8 min-w-9 gap-1.5 rounded-md px-1.5 text-quiet-text-primary pointer-coarse:after:absolute pointer-coarse:after:-inset-y-1 pointer-coarse:after:inset-x-0">
          <FilterHorizontalIcon aria-hidden="true" className="size-4" />
          <span className="max-[375px]:sr-only">Filters</span>
          {count > 0 && <span className="text-quiet-text-secondary tabular-nums">{count}</span>}
        </Button>, slot,
      )}
      <div className="shrink-0" data-table-toolbar={padded ? 'padded' : ''}>
        <div ref={controls} id={id} className="flex flex-col">{children}</div>
      </div>
    </>
  );
}
