// @vitest-environment jsdom
import { act, useRef } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, expect, it, vi } from 'vitest';
import { useTableSurface } from '../useTableSurface';

function Preview() {
  const ref = useRef<HTMLDivElement>(null);
  return (
    <div ref={useTableSurface(ref)} data-table-surface="tasks" tabIndex={0}>
      <div>
        <div className="shared-table-header">
          <div data-column="select" />
          <div data-column="displayId" />
          <div data-column="name" />
          <div data-column="actions" />
        </div>
        <div className="shared-table-row"><button type="button">Edit</button></div>
      </div>
    </div>
  );
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('tracks the sticky boundary and resize without measuring virtual rows on scroll', async () => {
  const frames = new Map<number, FrameRequestCallback>();
  let nextFrame = 0;
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => {
    frames.set(++nextFrame, callback);
    return nextFrame;
  });
  vi.stubGlobal('cancelAnimationFrame', (id: number) => frames.delete(id));
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const container = document.createElement('div');
  const root = createRoot(container);
  await act(async () => root.render(<Preview />));
  const viewport = container.firstElementChild as HTMLElement;
  const width = vi.spyOn(viewport, 'clientWidth', 'get').mockReturnValue(320);
  vi.spyOn(viewport, 'scrollWidth', 'get').mockReturnValue(1000);
  const row = container.querySelector('.shared-table-row')!;
  const readRow = vi.spyOn(row, 'getBoundingClientRect');
  const cells = viewport.querySelectorAll<HTMLElement>('[data-column]');
  cells.forEach((cell, index) => {
    vi.spyOn(cell, 'offsetWidth', 'get').mockReturnValue([36, 92, 128, 36][index]);
  });
  const flush = () => {
    const callbacks = [...frames.values()];
    frames.clear();
    callbacks.forEach(callback => callback(0));
  };
  flush();
  expect(viewport.style.getPropertyValue('--table-name-max')).toBe('128px');
  expect(viewport.hasAttribute('data-more')).toBe(true);
  for (const x of [0, 100, 128, 129, 680, 0]) {
    viewport.scrollLeft = x;
    viewport.dispatchEvent(new Event('scroll'));
    expect(viewport.hasAttribute('data-scrolled')).toBe(x > 128);
    expect(viewport.hasAttribute('data-more')).toBe(x < 680);
  }
  expect(readRow).not.toHaveBeenCalled();
  expect(frames.size).toBe(0);
  const arrow = () => new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true });
  row.querySelector('button')!.dispatchEvent(arrow());
  expect(viewport.scrollLeft).toBe(0);
  viewport.dispatchEvent(arrow());
  expect(viewport.scrollLeft).toBeGreaterThan(0);

  width.mockReturnValue(1200);
  cells[1].remove();
  await Promise.resolve();
  flush();
  expect(viewport.dataset.prefix).toBe('select');
  expect(viewport.style.getPropertyValue('--table-offset')).toBe('36px');
  expect(viewport.hasAttribute('data-pin-actions')).toBe(true);

  await act(async () => root.unmount());
  expect(frames.size).toBe(0);
});
