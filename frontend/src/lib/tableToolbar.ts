// The toolbar and sticky headings share one offset. Only the reserved height changes
// layout or the virtualizer's scroll margin, never the displacement during a gesture.
export function bindTableToolbar(
  table: HTMLDivElement, controls: HTMLDivElement, shortcut: HTMLButtonElement,
  setScrollMargin: (height: number) => void,
) {
  if (typeof matchMedia === 'undefined' || typeof ResizeObserver === 'undefined') return;
  const mobile = matchMedia('(width < 40rem)');
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  let disconnect: (() => void) | undefined;

  function connect() {
    disconnect?.();
    disconnect = mobile.matches ? trackScroll(table, controls, shortcut, setScrollMargin, reduced) : undefined;
  }
  connect();
  mobile.addEventListener('change', connect);
  return () => {
    mobile.removeEventListener('change', connect);
    disconnect?.();
  };
}

function trackScroll(
  table: HTMLDivElement, controls: HTMLDivElement, shortcut: HTMLButtonElement,
  setScrollMargin: (height: number) => void, reduced: MediaQueryList,
) {
  const frame = controls.parentElement!;
  const controller = new AbortController();
  const options = { passive: true, signal: controller.signal };
  const maxY = () => Math.max(0, table.scrollHeight - table.clientHeight);
  // Safari's elastic overscroll must not act like a change of direction.
  const position = () => Math.max(0, Math.min(table.scrollTop, maxY()));
  let previous = position();
  let horizontal = table.scrollLeft;
  let height = 0;
  let offset = 0;
  let touching = false;
  let animation = 0;
  let idle = 0;

  function draw(next: number) {
    offset = Math.max(0, Math.min(next, height));
    const progress = height ? offset / height : 0;
    controls.style.transform = `translate3d(0, ${-offset}px, 0)`;
    table.style.setProperty('--toolbar-visible', `${height - offset}px`);
    shortcut.style.opacity = String(Math.max(0, Math.min(1, (progress - 0.52) / 0.36)));
    shortcut.inert = progress < 0.8;
    controls.inert = progress === 1;
  }

  function cancel() {
    window.clearTimeout(idle);
    cancelAnimationFrame(animation);
    animation = 0;
  }

  function measure() {
    const next = controls.offsetHeight;
    if (height !== next) {
      cancel();
      height = next;
      frame.style.setProperty('--toolbar-height', `${height}px`);
      table.style.setProperty('--toolbar-height', `${height}px`);
      setScrollMargin(height);
      draw(0);
    } else if (offset > 0 && maxY() <= height) {
      cancel();
      draw(0);
    }
    previous = position();
  }

  function editing() {
    const focused = document.activeElement;
    if (focused && controls.contains(focused) && focused.matches('input,textarea,:focus-visible,[aria-expanded=true]')) return true;
    return !!document.querySelector('[data-state=open]:is([role=dialog],[role=listbox],[data-dropdown-content])');
  }

  // Never run an easing curve under a finger. A new gesture interrupts the finish
  // at its current position, including when the user reverses direction.
  function finish(target: number, focus = false) {
    cancel();
    const start = offset;
    const began = performance.now();
    const duration = reduced.matches ? 0 : Math.min(295, 125 + Math.abs(target - start) * 1.6);
    function tick(now: number) {
      const t = duration ? Math.min(1, Math.max(0, now - began) / duration) : 1;
      const next = start + (target - start) * t * t * (3 - 2 * t);
      // If released within the initial spacer, finish consuming just that space.
      // Moving the header alone here would leave a blank strip above the first row.
      if (next > previous) {
        table.scrollTop = Math.round(next);
        previous = position();
      }
      draw(Math.min(next, previous));
      animation = t < 1 ? requestAnimationFrame(tick) : 0;
      if (!animation) {
        // A pinned group may change under the heading even when the table is stationary.
        table.dispatchEvent(new Event('tabletoolbarsettled'));
        if (focus) {
          const field = controls.querySelector<HTMLInputElement>('input[type=search]') ??
            controls.querySelector<HTMLButtonElement>('button:not(:disabled)');
          field?.focus({ preventScroll: true });
        }
      }
    }
    tick(began);
  }

  function scheduleFinish(delay = 160) {
    window.clearTimeout(idle);
    if (reduced.matches || touching || animation || !offset || offset === height) return;
    idle = window.setTimeout(() => {
      if (!editing()) finish(offset >= height / 2 ? height : 0);
    }, delay);
  }

  function scroll() {
    const y = position();
    const dx = table.scrollLeft - horizontal;
    const dy = y - previous;
    previous = y;
    horizontal = table.scrollLeft;
    if (!dy) return;
    cancel();
    if (y === 0 || maxY() <= height) {
      if (offset) draw(0);
      return;
    }
    if (Math.abs(dx) > Math.abs(dy) || editing()) {
      if (offset > y) draw(y);
      return;
    }
    const next = Math.max(0, Math.min(height, y, offset + dy));
    if (offset !== next) draw(next);
    scheduleFinish();
  }

  frame.dataset.tracking = '';
  table.dataset.quickReturn = '';
  shortcut.dataset.tracking = '';
  measure();
  // Resizing the controls also changes the table's available height. Schedule that
  // write outside the observer delivery cycle, especially when rotating a phone.
  let resize = 0;
  const observer = new ResizeObserver(() => {
    cancelAnimationFrame(resize);
    resize = requestAnimationFrame(measure);
  });
  observer.observe(controls);
  observer.observe(table);
  if (table.firstElementChild) observer.observe(table.firstElementChild);

  const lift = (event: TouchEvent) => {
    touching = event.touches.length > 0;
    scheduleFinish();
  };
  table.addEventListener('touchstart', () => { touching = true; cancel(); }, options);
  table.addEventListener('touchend', lift, options);
  table.addEventListener('touchcancel', lift, options);
  table.addEventListener('wheel', () => { cancel(); scheduleFinish(); }, options);
  table.addEventListener('pointerdown', cancel, options);
  table.addEventListener('keydown', cancel, options);
  table.addEventListener('scroll', scroll, options);
  table.addEventListener('scrollend', () => scheduleFinish(85), options);
  controls.addEventListener('focusin', () => { cancel(); draw(0); }, options);
  shortcut.addEventListener('click', event => finish(0, event.detail === 0), options);

  return () => {
    controller.abort();
    observer.disconnect();
    cancelAnimationFrame(resize);
    cancel();
    delete frame.dataset.tracking;
    delete table.dataset.quickReturn;
    delete shortcut.dataset.tracking;
    frame.style.removeProperty('--toolbar-height');
    shortcut.style.removeProperty('opacity');
    shortcut.inert = false;
    table.style.removeProperty('--toolbar-height');
    table.style.removeProperty('--toolbar-visible');
    controls.style.removeProperty('transform');
    controls.inert = false;
    setScrollMargin(0);
  };
}
