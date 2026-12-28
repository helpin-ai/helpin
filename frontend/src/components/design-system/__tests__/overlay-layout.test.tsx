// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { SaveViewDialog } from '@/components/pm/SaveViewDialog';
import { CustomFieldDialog } from '@/components/settings/fields/CustomFieldDialog';
import { FormDialogBody } from '../overlay-layout';

describe('overlay layout', () => {
  let root: Root;
  let container: HTMLDivElement;
  let resize: () => void;
  const observe = vi.fn();
  const disconnect = vi.fn();

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    vi.stubGlobal('ResizeObserver', class {
      constructor(callback: () => void) { resize = callback; }
      observe = observe;
      unobserve() {}
      disconnect = disconnect;
    });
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

  it('updates dividers when fields grow or the available height changes', () => {
    act(() => root.render(<FormDialogBody>Fields</FormDialogBody>));
    const viewport = container.querySelector<HTMLElement>('[data-overlay-body]')!;
    expect(observe).toHaveBeenCalledWith(viewport);
    expect(observe).toHaveBeenCalledWith(viewport.firstElementChild);
    expect(viewport.hasAttribute('data-scrolling')).toBe(false);
    let height = 180;
    Object.defineProperties(viewport, { clientHeight: { get: () => height }, scrollHeight: { value: 360 } });
    act(() => resize());
    expect(viewport.dataset.scrolling).toBe('true');
    height = 360;
    act(() => resize());
    expect(viewport.hasAttribute('data-scrolling')).toBe(false);
    act(() => root.render(null));
    expect(disconnect).toHaveBeenCalled();
  });

  it('keeps blocking feedback and actions visible outside the options list', async () => {
    const save = vi.fn();
    await act(async () => root.render(
      <TooltipProvider>
        <CustomFieldDialog
          draft={{ mode: 'create', preset: {
            label: 'Review stage', key: 'review_stage', field_type: 'select',
            options: [{ value: 'ready', label: 'Ready' }, { value: 'READY', label: 'Also ready' }],
          } }}
          saving={false}
          onOpenChange={vi.fn()}
          onSave={save}
        />
      </TooltipProvider>,
    ));
    const dialog = document.querySelector('[data-overlay-size="wide"]')!;
    const body = dialog.querySelector('[data-overlay-body]')!;
    const footer = dialog.querySelector('[data-slot="dialog-footer"]')!;
    expect(body.contains(footer)).toBe(false);
    expect(body.querySelectorAll('[data-removable-row]')).toHaveLength(2);
    expect(footer.querySelector('[role="alert"]')?.textContent).toContain('different value');
    const submit = footer.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    expect(submit.disabled).toBe(true);
    submit.click();
    expect(save).not.toHaveBeenCalled();
  });

  it('labels the name and submits the selected visibility exactly once', async () => {
    const save = vi.fn();
    await act(async () => root.render(
      <SaveViewDialog open initialName=" My work " title="Save view" onOpenChange={vi.fn()} onSave={save} />,
    ));
    const dialog = document.querySelector('[data-overlay-size="compact"]')!;
    const name = dialog.querySelector<HTMLInputElement>('#view-name')!;
    expect(name.labels?.[0]?.textContent).toBe('View name');
    const shared = dialog.querySelectorAll<HTMLButtonElement>('button[aria-pressed]')[1];
    act(() => shared.click());
    expect(shared.getAttribute('aria-pressed')).toBe('true');
    expect(save).not.toHaveBeenCalled();
    act(() => name.form!.requestSubmit());
    expect(save).toHaveBeenCalledExactlyOnceWith('My work', true);
  });
});
