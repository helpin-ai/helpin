// @vitest-environment jsdom
import { act, useRef } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useShrinkOnEscape } from '../useShrinkOnEscape';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let container: HTMLDivElement;
let root: Root;
// Stands in for a dialog or sheet: they listen for Esc on the document during capture.
const dialogEscape = vi.fn();

function Harness({ active, onShrink, busy = false }: { active: boolean; onShrink: () => void; busy?: boolean }) {
  const editorRef = useRef<HTMLDivElement>(null);
  useShrinkOnEscape(active, { getRoot: () => editorRef.current, onShrink, isBusy: () => busy });
  return (
    <div>
      <div ref={editorRef} data-testid="editor" contentEditable suppressContentEditableWarning tabIndex={0}>Draft</div>
      <button type="button" data-testid="outside">Outside</button>
    </div>
  );
}

function pressEscape(target: Element) {
  act(() => { target.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })); });
}

const byTestId = (id: string) => document.querySelector(`[data-testid="${id}"]`)!;

beforeEach(() => {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
  document.addEventListener('keydown', dialogEscape, true);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  document.removeEventListener('keydown', dialogEscape, true);
  vi.clearAllMocks();
});

describe('useShrinkOnEscape', () => {
  it('shrinks the editor before a dialog hears Esc', () => {
    const onShrink = vi.fn();
    act(() => root.render(<Harness active onShrink={onShrink} />));
    pressEscape(byTestId('editor'));
    expect(onShrink).toHaveBeenCalledTimes(1);
    expect(dialogEscape).not.toHaveBeenCalled();
  });

  it('leaves Esc alone while the editor is not expanded', () => {
    const onShrink = vi.fn();
    act(() => root.render(<Harness active={false} onShrink={onShrink} />));
    pressEscape(byTestId('editor'));
    expect(onShrink).not.toHaveBeenCalled();
    expect(dialogEscape).toHaveBeenCalledTimes(1);
  });

  it('leaves Esc to menus and popovers outside the editor', () => {
    const onShrink = vi.fn();
    act(() => root.render(<Harness active onShrink={onShrink} />));
    pressEscape(byTestId('outside'));
    expect(onShrink).not.toHaveBeenCalled();
    expect(dialogEscape).toHaveBeenCalledTimes(1);
  });

  it('lets an open suggestion list close first', () => {
    const onShrink = vi.fn();
    act(() => root.render(<Harness active busy onShrink={onShrink} />));
    pressEscape(byTestId('editor'));
    expect(onShrink).not.toHaveBeenCalled();
  });
});
