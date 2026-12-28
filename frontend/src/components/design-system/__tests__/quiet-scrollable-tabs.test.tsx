// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Tabs, TabsTrigger } from '@/components/ui/tabs';
import { QuietScrollableTabsList, QuietTabCount } from '../quiet-scrollable-tabs';

describe('QuietScrollableTabsList', () => {
  let host: HTMLDivElement;
  let root: Root;
  let resize: () => void;
  const onChange = vi.fn();

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    vi.stubGlobal('ResizeObserver', class {
      constructor(callback: () => void) { resize = callback; }
      observe() {}
      disconnect() {}
    });
    host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    onChange.mockClear();
  });

  afterEach(() => {
    act(() => root.unmount());
    host.remove();
    vi.unstubAllGlobals();
  });

  function render(value: string, count = 2) {
    act(() => root.render(
      <Tabs value={value} onValueChange={onChange}>
        <QuietScrollableTabsList value={value} aria-label="Views">
          {['Overview', 'Tasks', 'Emails', 'Meetings', 'Notes'].map(label => (
            <TabsTrigger key={label} value={label}>
              {label}{label === 'Tasks' && <QuietTabCount>{count}</QuietTabCount>}
            </TabsTrigger>
          ))}
        </QuietScrollableTabsList>
      </Tabs>,
    ));
  }

  // jsdom has no layout. Give the real tab triggers 80px each in a resizable viewport.
  function layout(width: number) {
    const list = host.querySelector<HTMLElement>('[role="tablist"]')!;
    const view = list.parentElement!;
    Object.defineProperties(view, {
      clientWidth: { get: () => width },
      scrollWidth: { get: () => Math.max(width, 400) },
    });
    view.getBoundingClientRect = () => new DOMRect(0, 0, width, 44);
    list.querySelectorAll<HTMLElement>('[role="tab"]').forEach((tab, i) => {
      tab.getBoundingClientRect = () => new DOMRect(80 * i - view.scrollLeft, 0, 64, 44);
    });
    Object.defineProperty(view, 'scrollBy', { value: ({ left = 0 }: ScrollToOptions) => {
      view.scrollLeft = Math.min(view.scrollWidth - width, Math.max(0, view.scrollLeft + left));
      view.dispatchEvent(new Event('scroll'));
    } });
    resize();
    function setWidth(next: number) {
      width = next;
      view.scrollLeft = Math.min(view.scrollLeft, view.scrollWidth - width);
      resize();
    }
    return { view, setWidth };
  }

  it('reveals deep links and controlled changes without moving focus or changing selection', () => {
    render('Notes');
    const { view } = layout(240);
    expect(view.scrollLeft).toBe(160);
    expect(view.hasAttribute('data-left')).toBe(true);
    expect(view.hasAttribute('data-right')).toBe(false);
    expect(view.querySelector('[aria-selected=true]')?.textContent).toBe('Notes');
    render('Overview');
    expect(view.scrollLeft).toBe(0);
    expect(view.hasAttribute('data-right')).toBe(true);
    expect(onChange).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(document.body);
  });

  it('allows browsing hidden tabs without losing the selected view on unrelated renders', () => {
    render('Overview');
    const { view } = layout(240);
    host.querySelector<HTMLButtonElement>('[aria-label="Show more tabs"]')!.click();
    const position = view.scrollLeft;
    expect(position).toBeGreaterThan(0);
    render('Overview', 3);
    resize();
    expect(view.scrollLeft).toBe(position);
    host.querySelector<HTMLButtonElement>('[aria-label="Show previous tabs"]')!.click();
    expect(view.scrollLeft).toBe(0);
    expect(view.querySelector('[aria-selected=true]')?.textContent).toBe('Overview');
    expect(onChange).not.toHaveBeenCalled();
  });

  it('brings a panned-away selection back on keyboard entry and repeated Home', () => {
    render('Overview');
    const { view } = layout(240);
    const first = view.querySelector<HTMLButtonElement>('[role="tab"]')!;
    view.scrollLeft = 160;
    act(() => first.focus());
    expect(view.scrollLeft).toBe(0);
    view.scrollLeft = 160;
    act(() => { first.dispatchEvent(new KeyboardEvent('keydown', { key: 'Home', bubbles: true })); });
    expect(view.scrollLeft).toBe(0);
    expect(onChange).not.toHaveBeenCalled();
  });

  it('restores visibility after a resize and hides both controls when all labels fit', () => {
    render('Notes');
    const { view, setWidth } = layout(480);
    expect(view.hasAttribute('data-left')).toBe(false);
    expect(view.hasAttribute('data-right')).toBe(false);
    setWidth(200);
    expect(view.scrollLeft).toBe(200);
    setWidth(480);
    expect(view.hasAttribute('data-right')).toBe(false);
    expect(view.hasAttribute('data-left')).toBe(false);
  });
});
