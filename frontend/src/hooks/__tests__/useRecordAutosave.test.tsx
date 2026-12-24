// @vitest-environment jsdom
import { act, createRef, useImperativeHandle } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SaveIndicator } from '@/components/pm/SaveIndicator';
import { useRecordAutosave } from '../useRecordAutosave';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

type Patch = { name?: string; amount?: number };
const editor = createRef<ReturnType<typeof useRecordAutosave<Patch>>>();
let save: ReturnType<typeof vi.fn<(patch: Patch) => Promise<void>>>;
let root: Root;
let container: HTMLDivElement;

function Editor() {
  const state = useRecordAutosave(save);
  useImperativeHandle(editor, () => state);
  return <SaveIndicator saving={state.saving} saved={state.saved} error={state.saveError} onRetry={state.retry} presentation="quiet" />;
}

async function tick(ms = 650) {
  await act(async () => { await vi.advanceTimersByTimeAsync(ms); });
}

beforeEach(() => {
  vi.useFakeTimers();
  save = vi.fn<(patch: Patch) => Promise<void>>().mockResolvedValue(undefined);
  container = document.createElement('div');
  root = createRoot(container);
  act(() => root.render(<Editor key="one" />));
});
afterEach(() => {
  act(() => root.unmount());
  vi.useRealTimers();
});

describe('record header saves', () => {
  it('keeps failure visible, retries automatically with backoff and clears success', async () => {
    expect(container.textContent).toBe('');
    save.mockRejectedValueOnce(new Error('offline')).mockRejectedValueOnce(new Error('offline'));
    act(() => editor.current!.queuePatch({ name: 'Updated' }));
    await tick();
    expect(container.querySelector('[role=alert]')?.textContent).toContain('Changes couldn’t be saved.');
    expect(editor.current!.isDirty()).toBe(true);
    await tick();
    expect(save).toHaveBeenCalledTimes(2);
    await tick(1299);
    expect(save).toHaveBeenCalledTimes(2);
    expect(container.querySelector('button')?.textContent).toBe('Retry');
    await tick(1);
    expect(save).toHaveBeenCalledTimes(3);
    expect(save).toHaveBeenLastCalledWith({ name: 'Updated' });
    expect(editor.current!.isDirty()).toBe(false);
    expect(container.textContent).toBe('Saved');
    await tick(2500);
    expect(container.textContent).toBe('');
  });

  it('lets Retry run immediately and cancels the queued automatic retry', async () => {
    save.mockRejectedValueOnce(new Error('offline'));
    act(() => editor.current!.queuePatch({ name: 'New' }));
    await tick();
    await act(async () => container.querySelector('button')!.click());
    expect(save).toHaveBeenCalledTimes(2);
    expect(container.textContent).toBe('Saved');
    await tick(30000);
    expect(save).toHaveBeenCalledTimes(2);
  });

  it('merges newer edits into a failed patch and blocks a panel close on failure', async () => {
    let reject!: (reason: Error) => void;
    save.mockReturnValueOnce(new Promise<void>((_, fail) => { reject = fail; }));
    act(() => editor.current!.queuePatch({ name: 'First', amount: 20 }));
    await tick();
    expect(container.textContent).toBe('Saving…');
    act(() => editor.current!.queuePatch({ name: 'Latest' }));
    const close = editor.current!.flush();
    await tick();
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => {
      reject(new Error('offline'));
      await expect(close).rejects.toThrow('offline');
    });
    await tick();
    expect(save).toHaveBeenLastCalledWith({ name: 'Latest', amount: 20 });
    expect(save).toHaveBeenCalledTimes(2);
  });

  it('ignores a failed response that arrives after changing records', async () => {
    let reject!: (reason: Error) => void;
    save.mockReturnValueOnce(new Promise<void>((_, fail) => { reject = fail; }));
    act(() => editor.current!.queuePatch({ name: 'Previous' }));
    await tick();
    act(() => root.render(<Editor key="next" />));
    await act(async () => reject(new Error('offline')));
    await tick(30000);
    expect(save).toHaveBeenCalledTimes(1);
    expect(editor.current!.isDirty()).toBe(false);
    expect(container.textContent).toBe('');
  });

  it('never retries after switching records or discarding a draft', async () => {
    save.mockRejectedValue(new Error('offline'));
    act(() => editor.current!.queuePatch({ name: 'First' }));
    await tick();
    act(() => root.render(<Editor key="two" />));
    await tick();
    expect(save).toHaveBeenCalledTimes(1);
    expect(container.textContent).toBe('');
    act(() => editor.current!.queuePatch({ name: 'Second' }));
    await tick();
    act(() => editor.current!.discard());
    await tick(30000);
    expect(save).toHaveBeenCalledTimes(2);
    expect(editor.current!.isDirty()).toBe(false);
  });
});
