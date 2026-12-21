// @vitest-environment jsdom
import { act, createRef, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QuietSearchInput } from '../quiet';

describe('toolbar search', () => {
  let host: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
  });

  afterEach(() => {
    act(() => root.unmount());
    host.remove();
    vi.unstubAllGlobals();
  });

  it('clears through the controlled value, restores the shortcut and returns focus to the input', () => {
    const ref = createRef<HTMLInputElement>();
    const onClear = vi.fn();
    const onSubmit = vi.fn();
    function Toolbar() {
      const [query, setQuery] = useState('billing');
      return (
        <form onSubmit={onSubmit}>
          <QuietSearchInput
            toolbar
            ref={ref}
            placeholder="Search improvements"
            value={query}
            onValueChange={setQuery}
            onClear={onClear}
            shortcut="S"
          />
        </form>
      );
    }
    act(() => root.render(<Toolbar />));
    expect(ref.current?.getAttribute('aria-label')).toBe('Search improvements');
    expect(ref.current?.getAttribute('aria-keyshortcuts')).toBe('S');
    expect(host.querySelector('kbd')).toBeNull();
    const clear = host.querySelector<HTMLButtonElement>('button[aria-label="Clear search"]')!;
    clear.focus();
    act(() => clear.click());
    expect(onSubmit).not.toHaveBeenCalled();
    expect(onClear).toHaveBeenCalledOnce();
    expect(ref.current?.value).toBe('');
    expect(document.activeElement).toBe(ref.current);
    expect(host.querySelector('button')).toBeNull();
    expect(host.querySelector('kbd')?.textContent).toBe('S');
  });

  it('ignores composition, clears on Escape, and blurs an already empty field', () => {
    const change = vi.fn();
    const render = (value: string) => act(() => root.render(
      <QuietSearchInput toolbar placeholder="Search this space" aria-label="Search documents in this space" value={value} onValueChange={change} />,
    ));
    render('draft');
    const input = host.querySelector('input')!;
    expect(input.getAttribute('aria-label')).toBe('Search documents in this space');
    const escape = (isComposing = false) => input.dispatchEvent(
      new KeyboardEvent('keydown', { bubbles: true, cancelable: true, key: 'Escape', isComposing }),
    );
    input.focus();
    expect(escape(true)).toBe(true);
    expect(change).not.toHaveBeenCalled();
    expect(escape()).toBe(false);
    expect(change).toHaveBeenCalledWith('');
    expect(document.activeElement).toBe(input);
    render('');
    escape();
    expect(change).toHaveBeenCalledOnce();
    expect(document.activeElement).not.toBe(input);
  });
});
