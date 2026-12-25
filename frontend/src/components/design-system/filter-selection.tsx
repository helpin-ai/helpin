import { useLayoutEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';

import { selectionDescription, type FilterChoice } from './filterChoices';

function ChoiceLabel({ item }: { item: FilterChoice }) {
  return <>{item.leading}<span className={cn('min-w-0 truncate', item.labelClassName)}>{item.label}</span></>;
}

/** Try complete labels first. Only the single-value presentation allows an ellipsis. */
export function FilterSelection({ items, people = false, placeholder = 'Choose value' }: {
  items: FilterChoice[];
  people?: boolean;
  placeholder?: ReactNode;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  const [layout, setLayout] = useState<{ mode: 'pair' | 'more' | 'count' }>({ mode: 'pair' });
  const count = items.length;
  const labels = selectionDescription(items);
  const pair = !people && count === 2;
  const first = pair ? 'pair' : 'more';
  const display = layout.mode === 'pair' ? first : layout.mode;

  // Measure the actual typeface and space inside the trigger, including adjacent controls.
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    const container = node.closest('[data-filter-row]') ?? node.parentElement;
    if (!container) return;
    // Even the preferred mode needs a fresh measurement when the available width shrinks.
    const resize = () => setLayout({ mode: first });
    let width: number | undefined;
    if (typeof ResizeObserver === 'undefined') {
      window.addEventListener('resize', resize);
      return () => window.removeEventListener('resize', resize);
    }
    const observer = new ResizeObserver(entries => {
      const current = entries[0]?.contentRect.width;
      if (current !== width) resize();
      width = current;
    });
    observer.observe(container);
    document.fonts?.addEventListener('loadingdone', resize);
    return () => {
      observer.disconnect();
      document.fonts?.removeEventListener('loadingdone', resize);
    };
  }, [first, labels]);
  useLayoutEffect(() => {
    const node = ref.current;
    if (node && display !== 'count' && node.scrollWidth > node.clientWidth + 1) {
      setLayout({ mode: display === 'pair' ? 'more' : 'count' });
    }
  }, [display, labels, layout]);

  if (!count) return <span className="min-w-0 truncate text-quiet-text-tertiary">{placeholder}</span>;
  if (count === 1) return <ChoiceLabel item={items[0]} />;
  return (
    <span ref={ref} data-slot="filter-summary" className="inline-flex max-w-56 min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap tabular-nums">
      {people || display === 'count' ? (
        <>
          {people && display !== 'count' && items.some(item => item.leading) && (
            <span aria-hidden="true" className="flex shrink-0 -space-x-[3px]">
              {items.filter(item => item.leading).slice(0, 3).map(item => (
                <span key={item.value} className="relative inline-flex rounded-full ring-1 ring-quiet-surface">{item.leading}</span>
              ))}
            </span>
          )}
          <span className="shrink-0">{count} {people ? 'people' : 'selected'}</span>
        </>
      ) : (
        <>
          <span className="inline-flex shrink-0 items-center gap-1.5">
            <ChoiceLabel item={items[0]} />
          </span>
          {display === 'pair' ? (
            <><span className="-ml-1.5">, </span><span className="inline-flex shrink-0 items-center gap-1.5"><ChoiceLabel item={items[1]} /></span></>
          ) : <span className="shrink-0 font-medium text-quiet-text-secondary">+{count - 1} more</span>}
        </>
      )}
    </span>
  );
}

export function SelectionDetails({ items, children, open }: {
  items: FilterChoice[];
  children: ReactElement;
  open: boolean;
}) {
  return (
    <TooltipProvider><Tooltip>
      <TooltipTrigger asChild onFocus={event => {
        // Pointer dismissal restores focus too. Keep the tooltip for deliberate hover or keyboard focus.
        if (!event.currentTarget.matches(':focus-visible')) event.preventDefault();
      }}>{children}</TooltipTrigger>
      {!open && items.length > 1 && (
        <TooltipContent sideOffset={5} collisionPadding={10} aria-label={selectionDescription(items)}
          className="block max-w-[min(310px,calc(100vw-24px))] space-y-1 rounded-lg px-3 py-2">
          {items.slice(0, 6).map(item => (
            <span key={item.value} data-slot="filter-choice" className="flex items-center gap-1.5">
              {item.leading}<span className="min-w-0 whitespace-normal wrap-anywhere">{item.label}</span>
            </span>
          ))}
          {items.length > 6 && <span className="block">+{items.length - 6} more</span>}
        </TooltipContent>
      )}
    </Tooltip></TooltipProvider>
  );
}

const action = 'rounded-md px-2 py-1.5 text-ui text-quiet-text-secondary hover:bg-quiet-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring pointer-coarse:min-h-9';

export function FilterSelectionFooter({ label, count, onClear, onDone, limit }: {
  label: string;
  count: number;
  onClear?: () => void;
  onDone: () => void;
  limit?: number;
}) {
  return (
    <div data-slot="selection-footer" className="flex shrink-0 flex-wrap items-center gap-0.5 whitespace-nowrap">
      <span className="mr-auto pl-2 text-xs text-quiet-text-secondary tabular-nums" role="status" aria-atomic="true">
        {!count ? 'Select one or more' : limit && count >= limit ? `${count} selected (max)` : `${count} selected`}
      </span>
      {count > 0 && onClear && (
        <button type="button" className={action} aria-label={`Clear ${label} selections`} onClick={event => {
          const menu = event.currentTarget.closest('[data-dropdown-content]');
          const input = menu?.querySelector<HTMLInputElement>('[cmdk-input]');
          const target = input?.offsetWidth ? input : menu?.querySelector<HTMLElement>('[cmdk-list]');
          target?.focus({ preventScroll: true });
          onClear();
        }}>Clear</button>
      )}
      <button type="button" className={cn(action, 'font-semibold text-quiet-text-primary')} onClick={onDone}>Done</button>
    </div>
  );
}
