import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { TabsList } from '@/components/ui/tabs';
import { ArrowLeft01Icon, ArrowRight01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import './quiet-scrollable-tabs.css';

const clearance = 44;
const chevronWidth = 20;

function tabBounds(view: HTMLDivElement) {
  return Array.from(view.querySelectorAll('[role="tab"]'), tab => tab.getBoundingClientRect());
}

// Hide short fragments of a label behind the chevron. Longer labels fade at the edge.
function edgeInset(tabs: DOMRect[], edge: number, side: 'left' | 'right') {
  const inner = side === 'left' ? edge + chevronWidth : edge - chevronWidth;
  const clipped = tabs.find(tab => tab.left < inner && tab.right > inner);
  if (!clipped) return chevronWidth;
  const fragment = side === 'left' ? clipped.right - inner : inner - clipped.left;
  return fragment <= 32 ? chevronWidth + fragment + 2 : chevronWidth;
}

function updateEdges(view: HTMLDivElement) {
  const left = view.scrollLeft > 1;
  const right = view.scrollWidth - view.clientWidth - view.scrollLeft > 1;
  const bounds = view.getBoundingClientRect();
  const tabs = left || right ? tabBounds(view) : [];
  view.toggleAttribute('data-left', left);
  view.toggleAttribute('data-right', right);
  view.style.setProperty('--left-inset', left ? edgeInset(tabs, bounds.left, 'left') + 'px' : '0px');
  view.style.setProperty('--right-inset', right ? edgeInset(tabs, bounds.right, 'right') + 'px' : '0px');
}

// Only move this row. scrollIntoView can also move the page or a surrounding drawer.
function revealSelection(view: HTMLDivElement, animate: boolean) {
  const active = view.querySelector('[role="tab"][aria-selected="true"]');
  if (active && view.scrollWidth > view.clientWidth) {
    const bounds = view.getBoundingClientRect();
    const tab = active.getBoundingClientRect();
    const start = tab.left - bounds.left - clearance;
    const end = tab.right - bounds.right + clearance;
    const delta = start < 0 ? start : Math.max(0, end);
    if (delta) view.scrollBy({ left: delta, behavior: animate ? 'auto' : 'instant' });
  }
  updateEdges(view);
}

function browse(view: HTMLDivElement, forward: boolean) {
  const bounds = view.getBoundingClientRect();
  const tabs = tabBounds(view);
  const next = forward
    ? tabs.find(tab => tab.right > bounds.right - clearance)
    : tabs.findLast(tab => tab.left < bounds.left + clearance);
  // Align the first obscured tab at the opposite edge without changing the selection.
  const distance = forward
    ? (next?.left ?? bounds.right) - bounds.left - clearance
    : bounds.right - (next?.right ?? bounds.left) - clearance;
  const step = distance > 0 ? distance : view.clientWidth / 2;
  view.scrollBy({ left: forward ? step : -step });
}

export function QuietTabCount({ children }: { children: number }) {
  return <span className="text-xs font-medium tabular-nums text-quiet-text-tertiary [[aria-selected=true]_&]:text-quiet-text-secondary">{children}</span>;
}

/** A single row of Quiet tabs. The surrounding Radix Tabs still owns selection and focus. */
export function QuietScrollableTabsList({ value, children, className, 'aria-label': label }: {
  value: string;
  children: ReactNode;
  className?: string;
  'aria-label': string;
}) {
  const viewport = useRef<HTMLDivElement>(null);
  const previous = useRef<string | undefined>(undefined);

  useLayoutEffect(() => {
    const view = viewport.current;
    if (!view) return;
    revealSelection(view, previous.current !== undefined && previous.current !== value);
    previous.current = value;

    if (typeof ResizeObserver === 'undefined') return;
    // Track both widths for late fonts, permissions and counts. Ignore the initial
    // observer notification so it doesn't interrupt a selection's smooth scroll.
    let width = view.clientWidth;
    let content = view.scrollWidth;
    const resize = new ResizeObserver(() => {
      if (width === view.clientWidth && content === view.scrollWidth) return;
      width = view.clientWidth;
      content = view.scrollWidth;
      revealSelection(view, false);
    });
    resize.observe(view);
    if (view.firstElementChild) resize.observe(view.firstElementChild);
    return () => resize.disconnect();
  }, [value]);

  return (
    <div className="relative min-w-0 shrink-0">
      <div
        ref={viewport}
        className="quiet-tab-scroll scrollbar-hide overflow-x-auto overscroll-x-contain motion-safe:scroll-smooth"
        onScroll={event => updateEdges(event.currentTarget)}
        onFocusCapture={event => {
          // A user can pan away from the selection, then tab back into the row.
          if (event.target.matches('[role="tab"][aria-selected="true"]')) revealSelection(event.currentTarget, false);
        }}
        onKeyDownCapture={event => {
          if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
          if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
          const view = event.currentTarget;
          view.dataset.keyboard = '';
          // Home and End may leave both focus and selection on the same tab.
          if (event.key === 'Home') view.scrollLeft = 0;
          if (event.key === 'End') view.scrollLeft = view.scrollWidth;
        }}
        onPointerDownCapture={event => { delete event.currentTarget.dataset.keyboard; }}
        onBlurCapture={event => {
          if (!event.currentTarget.contains(event.relatedTarget)) delete event.currentTarget.dataset.keyboard;
        }}
      >
        <TabsList variant="quiet" aria-label={label} className={cn(
          'flex w-max min-w-full gap-4 sm:gap-6 data-[variant=quiet]:border-b-0',
          className,
        )}>
          {children}
        </TabsList>
      </div>
      {(['left', 'right'] as const).map(side => {
        const forward = side === 'right';
        const Icon = forward ? ArrowRight01Icon : ArrowLeft01Icon;
        return (
          <button
            key={side}
            data-side={side}
            type="button"
            tabIndex={-1}
            aria-label={forward ? 'Show more tabs' : 'Show previous tabs'}
            className={cn(
              'quiet-tab-edge absolute inset-y-0 w-8 items-center text-quiet-text-secondary hover:text-quiet-text-primary',
              forward ? 'right-0 justify-end pr-0.5' : 'left-0 justify-start pl-0.5',
            )}
            onMouseDown={event => event.preventDefault()}
            onClick={() => { if (viewport.current) browse(viewport.current, forward); }}
          >
            <Icon className="size-[18px] [&_path]:stroke-2" />
          </button>
        );
      })}
    </div>
  );
}
