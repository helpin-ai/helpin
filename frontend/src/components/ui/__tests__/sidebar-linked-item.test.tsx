// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ConfirmProvider } from '../confirm-dialog';
import { SidebarLinkedItem } from '../sidebar-linked-item';

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

describe('SidebarLinkedItem', () => {
  let container: HTMLDivElement;
  let root: ReturnType<typeof createRoot>;
  const onOpen = vi.fn();
  const onUnlink = vi.fn();

  beforeEach(() => {
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  });

  afterEach(async () => {
    await act(async () => root.unmount());
    container.remove();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  async function renderAndOpenMenu(removable = true) {
    await act(async () => root.render(
      <ConfirmProvider>
        <SidebarLinkedItem name="#1042 Checkout" kind="conversation" parent="task" onOpen={onOpen} onUnlink={removable ? onUnlink : undefined}>
          #1042 Checkout
        </SidebarLinkedItem>
      </ConfirmProvider>,
    ));
    const trigger = container.querySelector<HTMLButtonElement>('[aria-label="Open actions for #1042 Checkout"]')!;
    await act(async () => trigger.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, key: 'Enter' })));
  }

  const item = (name: string) => Array.from(document.querySelectorAll<HTMLElement>('[role="menuitem"]'))
    .find((entry) => entry.textContent?.trim() === name);
  const dialogButton = (name: string) => Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button'))
    .find((entry) => entry.textContent === name)!;

  it('opens the destination independently and omits unlink when unavailable', async () => {
    await renderAndOpenMenu(false);
    expect(item('Unlink conversation')).toBeUndefined();
    await act(async () => item('Open conversation')!.click());
    expect(onOpen).toHaveBeenCalledOnce();
    expect(onUnlink).not.toHaveBeenCalled();
  });

  it.each(['Cancel', 'Unlink conversation'])('waits for the named confirmation action %s', async (action) => {
    await renderAndOpenMenu();
    await act(async () => item('Unlink conversation')!.click());
    expect(document.querySelector('[role="alertdialog"]')?.textContent).toContain('#1042 Checkout');
    expect(onOpen).not.toHaveBeenCalled();
    expect(onUnlink).not.toHaveBeenCalled();
    await act(async () => dialogButton(action).click());
    expect(onUnlink).toHaveBeenCalledTimes(action === 'Cancel' ? 0 : 1);
  });
});
