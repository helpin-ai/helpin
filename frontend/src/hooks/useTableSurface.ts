import { useCallback, type RefObject } from 'react';
import { getTablePinning } from '@/lib/tablePinning';

/**
 * One set of offsets for the header, virtual rows and summary. Only observe the
 * sheet and its header. Recycling rows must not trigger per-cell layout reads.
 */
export function useTableSurface(scrollRef?: RefObject<HTMLDivElement | null>) {
  return useCallback((element: HTMLDivElement | null) => {
    if (scrollRef) scrollRef.current = element;
    if (!element) return;

    let frame: number | undefined;
    let threshold = 0;
    let pinnedWidth = 0;
    let actions = 0;
    const setSize = (name: string, value: number) => {
      const px = value + 'px';
      if (element.style.getPropertyValue(name) !== px) element.style.setProperty(name, px);
    };
    const syncEdges = () => {
      const x = element.scrollLeft;
      const remaining = element.scrollWidth - element.clientWidth - x;
      element.toggleAttribute('data-scrolled', x > threshold + 0.5);
      element.toggleAttribute('data-more', remaining > 1);
      element.toggleAttribute('data-down', element.scrollTop > 1);
    };
    const measure = () => {
      frame = undefined;
      // clientWidth excludes reserved scrollbars, even on a narrow phone.
      const width = element.clientWidth;
      if (!width) return;
      const header = element.querySelector<HTMLElement>('.shared-table-header, thead');
      const cells = header?.querySelectorAll<HTMLElement>('[data-column], th') ?? [];
      const stickyIndex = Number(element.dataset.stickyColumn);
      const columns = Array.from(cells, (cell, index) => ({
        id: cell.dataset.column ?? (index === stickyIndex ? 'name' : 'field'),
        width: cell.offsetWidth,
      }));
      const layout = getTablePinning(width, columns, element.dataset.tableSurface === 'tasks');
      const identity = columns.find(column => column.id === layout.identity);
      threshold = layout.threshold;
      pinnedWidth = identity ? identity.width + layout.offset : 0;
      actions = layout.actions;
      setSize('--table-width', width);
      setSize('--table-height', element.clientHeight);
      setSize('--table-header-height', header?.offsetHeight ?? 0);
      setSize('--table-name-max', layout.maxWidth);
      setSize('--table-offset', layout.offset);
      setSize('--table-pinned-width', pinnedWidth);
      setSize('--table-actions-width', actions);
      let start = 0;
      for (const column of layout.prefix) {
        setSize('--table-' + column.id + '-left', start);
        start += column.width;
      }
      const prefix = layout.prefix.map(column => column.id).join(' ');
      if (element.dataset.prefix !== prefix) element.dataset.prefix = prefix;
      element.toggleAttribute('data-pin-email', layout.identity === 'email');
      element.toggleAttribute('data-pin-actions', actions > 0);
      syncEdges();
    };
    const schedule = () => {
      if (frame === undefined) frame = requestAnimationFrame(measure);
    };
    const resize = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule);
    const observeHeader = () => {
      mutations.disconnect();
      resize?.disconnect();
      resize?.observe(element);
      if (element.firstElementChild) {
        resize?.observe(element.firstElementChild);
        mutations.observe(element.firstElementChild, { childList: true });
      }
      const header = element.querySelector('.shared-table-header, thead');
      if (header) {
        mutations.observe(header, { childList: true, subtree: true });
        resize?.observe(header);
        header.querySelectorAll('[data-column], th').forEach(cell => resize?.observe(cell));
      }
      schedule();
    };
    const mutations = new MutationObserver(observeHeader);
    observeHeader();

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.target !== element || event.altKey || event.metaKey || event.ctrlKey) return;
      const step = Math.max(80, (element.clientWidth - pinnedWidth - actions) * 0.8);
      switch (event.key) {
        case 'ArrowLeft': element.scrollLeft -= step; break;
        case 'ArrowRight': element.scrollLeft += step; break;
        case 'Home': element.scrollLeft = 0; break;
        case 'End': element.scrollLeft = element.scrollWidth; break;
        default: return;
      }
      event.preventDefault();
    };
    element.addEventListener('keydown', onKeyDown);
    element.addEventListener('scroll', syncEdges, { passive: true });

    return () => {
      if (frame !== undefined) cancelAnimationFrame(frame);
      element.removeEventListener('scroll', syncEdges);
      element.removeEventListener('keydown', onKeyDown);
      mutations.disconnect();
      resize?.disconnect();
      if (scrollRef) scrollRef.current = null;
    };
  }, [scrollRef]);
}
