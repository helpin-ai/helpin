import { useEffect, useRef, type ComponentPropsWithoutRef, type PointerEvent } from 'react';
import { cn } from '@/lib/utils';
import './board-scroller.css';

const PAN_THRESHOLD_PX = 4;
// The glide after a flick uses the average speed over this window. One move is too noisy on a fast mouse,
// and holding still for this long before letting go means "stop here".
const FLICK_WINDOW_MS = 80;
const GLIDE_DECAY_MS = 100;
const MIN_GLIDE_SPEED = 0.03;
// Cards start their own drag, and controls keep their click.
const NOT_EMPTY_SPACE = 'a, button, input, textarea, select, [role="button"], [contenteditable="true"]';

interface Pull {
  x: number;
  y: number;
  left: number;
  top: number;
  moved: boolean;
  /** Pointer positions within the flick window. */
  recent: { x: number; y: number; time: number }[];
}

/** Scroll area for a board: pulling empty space with the mouse moves it, and its scrollbar stays visible while columns are cut off. */
export function BoardScroller({ className, children, ...props }: ComponentPropsWithoutRef<'div'>) {
  const pull = useRef<Pull | null>(null);
  const suppressClick = useRef(false);
  const glideFrame = useRef(0);
  const stopGlide = () => cancelAnimationFrame(glideFrame.current);
  useEffect(() => () => cancelAnimationFrame(glideFrame.current), []);

  const glide = (view: HTMLDivElement, vx: number, vy: number) => {
    let left = view.scrollLeft;
    let top = view.scrollTop;
    let previous = performance.now();
    const step = (now: number) => {
      const elapsed = Math.max(0, now - previous);
      previous = now;
      const decay = Math.exp(-elapsed / GLIDE_DECAY_MS);
      // Distance covered while the speed decays, so a slow frame does not lengthen the glide.
      left -= vx * GLIDE_DECAY_MS * (1 - decay);
      top -= vy * GLIDE_DECAY_MS * (1 - decay);
      vx *= decay;
      vy *= decay;
      view.scrollLeft = left;
      view.scrollTop = top;
      if (Math.hypot(vx, vy) > MIN_GLIDE_SPEED) glideFrame.current = requestAnimationFrame(step);
    };
    glideFrame.current = requestAnimationFrame(step);
  };

  const endPull = (event: PointerEvent<HTMLDivElement>) => {
    const ended = pull.current;
    pull.current = null;
    event.currentTarget.removeAttribute('data-panning');
    if (!ended?.moved) return;
    // The click of this pull, if there is one, arrives before the timeout.
    setTimeout(() => { suppressClick.current = false; });
    if (event.type !== 'pointerup' || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    const recent = ended.recent.filter(point => event.timeStamp - point.time < FLICK_WINDOW_MS);
    if (recent.length < 2) return;
    const first = recent[0];
    const last = recent[recent.length - 1];
    const elapsed = Math.max(1, event.timeStamp - first.time);
    glide(event.currentTarget, (last.x - first.x) / elapsed, (last.y - first.y) / elapsed);
  };

  const movePull = (event: PointerEvent<HTMLDivElement>) => {
    const start = pull.current;
    if (!start) return;
    if (event.buttons !== 1) { endPull(event); return; }
    const view = event.currentTarget;
    const { clientX: x, clientY: y, timeStamp: time } = event;
    if (!start.moved) {
      if (Math.hypot(x - start.x, y - start.y) < PAN_THRESHOLD_PX) return;
      start.moved = true;
      suppressClick.current = true;
      view.setPointerCapture(event.pointerId);
      view.setAttribute('data-panning', '');
    }
    start.recent = [...start.recent.filter(point => time - point.time < FLICK_WINDOW_MS), { x, y, time }];
    view.scrollLeft = start.left - (x - start.x);
    view.scrollTop = start.top - (y - start.y);
  };

  return (
    <div
      {...props}
      className={cn('board-scroller select-none', className)}
      onWheel={stopGlide}
      onKeyDownCapture={stopGlide}
      onFocusCapture={stopGlide}
      onPointerDown={event => {
        stopGlide();
        const view = event.currentTarget;
        const target = event.target as Element;
        // Touch already scrolls natively. Popovers opened from a card bubble here through React, not the DOM.
        if (event.pointerType !== 'mouse' || event.button !== 0 || !view.contains(target)) return;
        if (target.closest(NOT_EMPTY_SPACE)) return;
        const { clientX: x, clientY: y, timeStamp: time } = event;
        pull.current = { x, y, left: view.scrollLeft, top: view.scrollTop, moved: false, recent: [{ x, y, time }] };
      }}
      onPointerMove={movePull}
      // A fast pull can leave the board before its first move arrives.
      onPointerLeave={movePull}
      onPointerUp={endPull}
      onPointerCancel={endPull}
      onLostPointerCapture={endPull}
      onDragStart={event => {
        // Text that was already selected would start a browser drag and cancel the pull.
        if (pull.current) event.preventDefault();
      }}
      onClickCapture={event => {
        // A pull that starts on a collapsed column must not expand it.
        if (!suppressClick.current) return;
        suppressClick.current = false;
        event.stopPropagation();
      }}
    >
      {children}
    </div>
  );
}
