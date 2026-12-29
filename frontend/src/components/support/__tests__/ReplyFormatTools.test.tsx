// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { Editor } from '@tiptap/core';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { createSupportComposerExtensions } from '../supportComposerExtensions';
import { ReplyClearFormattingButton, ReplyDividerButton, ReplyExpandButton, ReplyMoreFormatMenu, ReplyTableMenu } from '../ReplyFormatTools';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let editor: Editor;
let container: HTMLDivElement;
let root: Root;

const markdownOf = () => (editor.storage as unknown as { markdown: { getMarkdown(): string } }).markdown.getMarkdown();

function render(node: React.ReactNode) {
  act(() => { root.render(<TooltipProvider>{node}</TooltipProvider>); });
}

function byLabel(label: string) {
  const found = document.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
  if (!found) throw new Error(`Missing ${label}`);
  return found;
}

beforeEach(() => {
  editor = new Editor({ extensions: createSupportComposerExtensions(), content: 'Hello' });
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  editor.destroy();
});

describe('ReplyTableMenu', () => {
  it('inserts a table of the picked size with a header row', () => {
    render(<ReplyTableMenu editor={editor} />);
    act(() => { byLabel('Insert table').click(); });
    act(() => { byLabel('Insert table with 2 rows and 3 columns').click(); });
    const table = editor.view.dom.querySelector('table');
    expect(table?.querySelectorAll('tr')).toHaveLength(2);
    expect(table?.querySelectorAll('th')).toHaveLength(3);
  });

  it('offers row and column actions inside a table', () => {
    editor.commands.insertTable({ rows: 2, cols: 2, withHeaderRow: true });
    render(<ReplyTableMenu editor={editor} />);
    act(() => { byLabel('Edit table').click(); });
    const addRow = [...document.querySelectorAll('button')].find((button) => button.textContent === 'Add row below');
    act(() => { addRow?.click(); });
    expect(editor.view.dom.querySelectorAll('table tr')).toHaveLength(3);
  });

  it('switches to the table actions when the cursor moves into a table', () => {
    render(<ReplyTableMenu editor={editor} />);
    act(() => { byLabel('Insert table').click(); });
    act(() => { byLabel('Insert table with 2 rows and 2 columns').click(); });
    expect(byLabel('Edit table').getAttribute('aria-pressed')).toBe('true');
    let helloAt = 0;
    editor.state.doc.descendants((node, pos) => { if (node.text === 'Hello') helloAt = pos; });
    act(() => { editor.commands.setTextSelection(helloAt + 1); });
    expect(byLabel('Insert table').getAttribute('aria-pressed')).toBe('false');
  });
});

describe('formatting buttons', () => {
  it('adds a divider line', () => {
    editor.commands.focus('end');
    render(<ReplyDividerButton editor={editor} />);
    act(() => { byLabel('Divider line').click(); });
    expect(markdownOf()).toContain('---');
  });

  it('clears marks and blocks', () => {
    editor.commands.setContent('> **bold** and <u>under</u>');
    editor.commands.selectAll();
    render(<ReplyClearFormattingButton editor={editor} />);
    act(() => { byLabel('Clear formatting').click(); });
    expect(markdownOf()).toBe('bold and under');
  });
});

describe('ReplyExpandButton', () => {
  it('names the action for screen readers and reports the state', () => {
    let expanded = false;
    const toggle = () => { expanded = !expanded; render(<ReplyExpandButton expanded={expanded} onToggle={toggle} />); };
    render(<ReplyExpandButton expanded={expanded} onToggle={toggle} />);
    act(() => { byLabel('Expand reply box').click(); });
    expect(byLabel('Shrink reply box').getAttribute('aria-expanded')).toBe('true');
  });
});

describe('ReplyMoreFormatMenu', () => {
  it('marks the formatting under the cursor as active', () => {
    editor.commands.setContent('~~Old~~ price');
    editor.commands.setTextSelection(2);
    render(<ReplyMoreFormatMenu editor={editor} />);
    expect(byLabel('More formatting').className).toContain('bg-accent');
    act(() => { editor.commands.setTextSelection(editor.state.doc.content.size - 1); });
    expect(byLabel('More formatting').className).not.toContain('bg-accent');
  });

  it('tracks lists only when they live in the menu', () => {
    editor.commands.setContent('- one');
    editor.commands.setTextSelection(3);
    render(<ReplyMoreFormatMenu editor={editor} />);
    expect(byLabel('More formatting').className).not.toContain('bg-accent');
    render(<ReplyMoreFormatMenu editor={editor} onInsertLink={() => {}} />);
    expect(byLabel('More formatting').className).toContain('bg-accent');
  });
});
