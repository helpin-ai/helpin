// @vitest-environment jsdom
import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { WidgetSigningSecret } from '../WidgetSigningSecret';

const mocks = vi.hoisted(() => ({ reset: vi.fn(), rotate: vi.fn() }));
vi.mock('@/hooks/queries/useSupport', () => ({
  useRotateWidgetSigningSecret: () => ({ mutateAsync: mocks.rotate, reset: mocks.reset, isPending: false }),
}));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
});
afterEach(async () => {
  await act(async () => root.unmount());
  container.remove();
  vi.clearAllMocks();
});

async function render(props: Partial<React.ComponentProps<typeof WidgetSigningSecret>> = {}) {
  await act(async () => root.render(
    <TooltipProvider>
      <WidgetSigningSecret workspaceId="ws" configured canManage enforced {...props} />
    </TooltipProvider>,
  ));
}

const button = (label: string) =>
  Array.from(document.body.querySelectorAll('button')).find(candidate =>
    candidate.getAttribute('aria-label') === label || candidate.textContent === label);

describe('widget credentials', () => {
  it('omits all credential controls for non-admins', async () => {
    await render({ canManage: false });
    expect(container.textContent).toContain('Only workspace admins');
    expect(container.querySelector('button')).toBeNull();
    expect(mocks.rotate).not.toHaveBeenCalled();
  });

  it('never offers an existing secret and requires explicit confirmation', async () => {
    await render({ shared: true });
    expect(button('Reveal signing secret')).toBeUndefined();
    expect(container.textContent).toContain('legacy signing secret');
    await act(async () => button('Rotate signing secret')!.click());
    expect(document.body.textContent).toContain('24 hours');
    await act(async () => button('Cancel')!.click());
    expect(mocks.rotate).not.toHaveBeenCalled();
  });

  it.each([
    ['Rotate signing secret', 'Rotate', 'signing', true],
    ['Replace signing secret immediately', 'Replace immediately', 'signing', false],
    ['Generate server event key', 'Generate', 'events', false],
  ] as const)('shows a key once for %s and clears it on close', async (label, confirm, kind, overlap) => {
    mocks.rotate.mockResolvedValue({ secret_key: 'issued-test-only' });
    await render();
    await act(async () => button(label)!.click());
    if (confirm === 'Replace immediately') expect(document.body.textContent).toContain('must reconnect');
    await act(async () => button(confirm)!.click());
    expect(mocks.rotate).toHaveBeenCalledWith({ kind, overlap });
    expect(mocks.reset).toHaveBeenCalled();
    expect(document.querySelector('input')?.value).toBe('issued-test-only');
    await act(async () => button('Done')!.click());
    expect(document.querySelector('input')).toBeNull();
  });

  it('automatically closes the one-time view after two minutes', async () => {
    vi.useFakeTimers();
    try {
      mocks.rotate.mockResolvedValue({ secret_key: 'issued-test-only' });
      await render();
      await act(async () => button('Generate server event key')!.click());
      await act(async () => button('Generate')!.click());
      expect(document.querySelector('input')).not.toBeNull();
      await act(async () => { vi.advanceTimersByTime(120_000); });
      expect(document.querySelector('input')).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it.each([{ workspaceId: 'other' }, { canManage: false }])('clears the issued secret on %o', async props => {
    mocks.rotate.mockResolvedValue({ secret_key: 'issued-test-only' });
    await render();
    await act(async () => button('Rotate signing secret')!.click());
    await act(async () => button('Rotate')!.click());
    await render(props);
    expect(document.querySelector('input')).toBeNull();
  });
});
