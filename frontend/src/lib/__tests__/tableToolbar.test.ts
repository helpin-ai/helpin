// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { bindTableToolbar } from '../tableToolbar';

function media() {
  const query = Object.assign(new EventTarget(), { matches: true });
  return Object.assign(query, {
    update(matches: boolean) {
      query.matches = matches;
      query.dispatchEvent(new Event('change'));
    },
  });
}

function setup() {
  const mobile = media();
  const reduced = media();
  reduced.matches = false;
  vi.stubGlobal('matchMedia', (q: string) => q.includes('reduced-motion') ? reduced : mobile);
  let measure = () => {};
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { measure = () => { callback(); vi.advanceTimersByTime(20); }; }
    observe() {}
    disconnect() {}
  });

  document.body.innerHTML = `
    <button id="shortcut">Filters</button>
    <div><div id="bar"><input type="search"></div></div>
    <div id="viewport"><div></div></div>`;
  const viewport = document.querySelector<HTMLDivElement>('#viewport')!;
  const bar = document.querySelector<HTMLDivElement>('#bar')!;
  const shortcut = document.querySelector<HTMLButtonElement>('#shortcut')!;
  const height = vi.spyOn(bar, 'offsetHeight', 'get').mockReturnValue(134);
  const content = vi.spyOn(viewport, 'scrollHeight', 'get').mockReturnValue(1400);
  vi.spyOn(viewport, 'clientHeight', 'get').mockReturnValue(600);
  const margin = vi.fn();
  const unbind = bindTableToolbar(viewport, bar, shortcut, margin)!;
  const scroll = (y: number, x = viewport.scrollLeft) => {
    viewport.scrollTop = y;
    viewport.scrollLeft = x;
    viewport.dispatchEvent(new Event('scroll'));
  };
  const visible = () => parseFloat(viewport.style.getPropertyValue('--toolbar-visible'));
  const touch = (down: boolean) => viewport.dispatchEvent(new TouchEvent(down ? 'touchstart' : 'touchend'));
  return { bar, viewport, height, content, measure, shortcut, mobile, reduced, margin, unbind, scroll, visible, touch };
}

describe('mobile table toolbar', () => {
  beforeEach(() => { vi.useFakeTimers(); });
  afterEach(() => {
    document.body.replaceChildren();
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('tracks both directions while a finger is down without changing the virtual row origin', () => {
    const { scroll, visible, touch, margin, bar, shortcut, unbind } = setup();
    touch(true);
    scroll(38);
    vi.advanceTimersByTime(600);
    expect(visible()).toBe(96);
    expect(bar.style.transform).toBe('translate3d(0, -38px, 0)');
    scroll(270);
    expect(visible()).toBe(0);
    expect(bar.inert).toBe(true);
    expect(shortcut.inert).toBe(false);
    scroll(256);
    expect(visible()).toBe(14);
    scroll(263);
    expect(visible()).toBe(7);
    scroll(128);
    expect(visible()).toBe(134);
    expect(margin.mock.calls).toEqual([[134]]);
    unbind();
  });

  it('ignores sideways movement, overscroll bounce and lists shorter than a toolbar of overflow', () => {
    const { scroll, visible, content, measure, unbind } = setup();
    scroll(-35);
    scroll(0);
    expect(visible()).toBe(134);
    scroll(1000);
    scroll(800);
    scroll(798, 210);
    scroll(798, 0);
    expect(visible()).toBe(0);
    content.mockReturnValue(690);
    measure();
    scroll(85);
    expect(visible()).toBe(134);
    unbind();
  });

  it('settles only after release and lets a new gesture take over mid-animation', () => {
    const { scroll, touch, visible, viewport, unbind } = setup();
    touch(true);
    scroll(92);
    touch(false);
    vi.advanceTimersByTime(250);
    const partial = visible();
    expect(partial).toBeGreaterThan(0);
    expect(partial).toBeLessThan(42);
    touch(true);
    const y = viewport.scrollTop;
    scroll(y - 10);
    vi.advanceTimersByTime(500);
    expect(visible()).toBeCloseTo(partial + 10);
    touch(false);
    vi.advanceTimersByTime(600);
    expect(visible()).toBe(0);
    expect(viewport.scrollTop).toBe(134);
    unbind();
  });

  it('protects search and open menus, and the keyboard shortcut restores focus without moving the rows', () => {
    const { scroll, bar, visible, shortcut, viewport, unbind } = setup();
    const search = bar.querySelector('input')!;
    search.focus();
    scroll(240);
    expect(visible()).toBe(134);
    search.blur();
    const menu = document.createElement('div');
    menu.dataset.state = 'open';
    menu.dataset.dropdownContent = '';
    document.body.append(menu);
    scroll(400);
    expect(visible()).toBe(134);
    menu.remove();
    scroll(590);
    expect(visible()).toBe(0);
    shortcut.click();
    vi.advanceTimersByTime(400);
    expect(document.activeElement).toBe(search);
    expect(visible()).toBe(134);
    expect(viewport.scrollTop).toBe(590);
    unbind();
  });

  it('responds to toolbar resizing, desktop breakpoints and unmounts without a stale offset', () => {
    const { mobile, height, reduced, scroll, measure, visible, margin, viewport, bar, unbind } = setup();
    reduced.matches = true;
    scroll(75);
    vi.advanceTimersByTime(600);
    expect(visible()).toBe(59);
    height.mockReturnValue(180);
    measure();
    expect(visible()).toBe(180);
    scroll(290);
    expect(bar.inert).toBe(true);
    mobile.update(false);
    expect(bar.inert).toBe(false);
    expect(bar.style.transform).toBe('');
    expect(viewport.hasAttribute('data-quick-return')).toBe(false);
    mobile.update(true);
    scroll(320);
    unbind();
    scroll(450);
    vi.advanceTimersByTime(500);
    expect(margin.mock.calls).toEqual([[134], [180], [0], [180], [0]]);
    expect(viewport.style.getPropertyValue('--toolbar-visible')).toBe('');
  });
});
