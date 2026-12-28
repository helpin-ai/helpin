// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { RowRemoveAction } from '../row-remove-action';

describe('RowRemoveAction', () => {
  let container: HTMLDivElement;
  let root: Root;
  const remove = vi.fn();
  const submit = vi.fn();

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  const render = (question: string | null, disabled = false) => act(() => root.render(
    <form onSubmit={event => { event.preventDefault(); submit(); }}>
      <TooltipProvider>
        <div data-removable-row="">
          <RowRemoveAction label="Remove option 1" question={question} onRemove={remove} disabled={disabled} />
        </div>
      </TooltipProvider>
    </form>,
  ));
  const trigger = () => container.querySelector<HTMLButtonElement>('[data-row-remove]')!;
  const prompt = () => document.querySelector<HTMLElement>('[data-slot="popover-content"]');
  const click = async (target: HTMLButtonElement) => act(async () => target.click());

  it('lets the user cancel or escape and only removes when confirmed', async () => {
    render('Remove “Backlog” from this field?');
    await click(trigger());
    expect(prompt()?.textContent).toContain('Backlog');
    expect(remove).not.toHaveBeenCalled();
    const cancel = prompt()!.querySelector('button')!;
    expect(cancel.textContent).toBe('Cancel');
    expect(document.activeElement).toBe(cancel);
    await click(cancel);
    expect(prompt()).toBeNull();

    await click(trigger());
    await act(async () => {
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(prompt()).toBeNull();
    expect(remove).not.toHaveBeenCalled();

    await click(trigger());
    await click(prompt()!.querySelector<HTMLButtonElement>('button:last-child')!);
    expect(remove).toHaveBeenCalledOnce();
    expect(submit).not.toHaveBeenCalled();
  });

  it('removes an empty draft without a prompt and respects a disabled row', async () => {
    render(null, true);
    await click(trigger());
    expect(remove).not.toHaveBeenCalled();
    render(null);
    await click(trigger());
    expect(prompt()).toBeNull();
    expect(remove).toHaveBeenCalledOnce();
    expect(submit).not.toHaveBeenCalled();
  });
});
