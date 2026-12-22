// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';

import { EmailDeliveryTab } from '../EmailDeliveryTab';
import { EmailPauseBanner } from '@/components/support/EmailPauseBanner';
import { TooltipProvider } from '@/components/ui/tooltip';
import { EmailBlockReview } from '../EmailBlockReview';

const mock = vi.hoisted(() => ({
  query: vi.fn(),
  open: vi.fn(),
  show: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
}));
vi.mock('@/hooks/queries/useWorkspaceEmailDelivery', () => ({ useWorkspaceEmailDelivery: mock.query }));
vi.mock('@helpin-ai/react', () => ({ useHelpin: () => mock }));
vi.mock('@/lib/helpin', () => ({ helpinClient: mock }));
vi.mock('@/lib/api', () => ({ api: { get: mock.get, post: mock.post } }));
vi.mock('@/stores/authStore', () => ({ useAuthStore: () => 'user' }));
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const metrics = { sent: 250, bounced: 8, since: '2026-12-17T10:00:00Z' };
const row = {
  version: 'v1',
  source: 'support',
  conversation_id: 'ticket',
  address: 'user@recipient.test',
  reason: 'hard_bounce',
  at: metrics.since,
} as const;
const optout = { source: 'crm', reason: 'unsubscribed', address: row.address, at: metrics.since } as const;
const page = { active: 2, recent: 5, total: 2, offset: 0, rows: [row, optout] };

it('shows actionable alerts only, counts both types, and keeps bounce history separate', () => {
  const host = document.createElement('div');
  const root = createRoot(host);
  const render = (response: unknown, support = true) => {
    mock.query.mockReturnValue(response);
    act(() =>
      root.render(
        <TooltipProvider>
          <EmailDeliveryTab key={String(support)} workspaceId="ws" slug="acme" crm support={support} />
        </TooltipProvider>,
      ),
    );
  };
  try {
    render({ isPending: true });
    expect(host.textContent).toContain('Loading');
    render({ isError: true });
    expect(host.textContent).toContain('Try again');
    render({ data: { ...page, active: 0, rows: [], total: 0, health: { status: 'healthy', metrics } } });
    expect(host.textContent).toContain('No active blocks');
    expect(host.textContent).not.toMatch(/Sending normally|This workspace/);
    render({ data: { ...page, health: { status: 'warning', metrics, organization: true } } });
    expect(host.textContent).toContain('3.2%');
    expect(host.textContent).toContain('across your organization');
    expect(host.textContent).toContain('Hard bounce');
    expect(host.textContent).toContain('Unsubscribed');
    expect(host.querySelector('a')?.getAttribute('href')).toBe('/w/acme/support/ticket');
    const review = Array.from(host.querySelectorAll('button')).find(
      (b) => b.textContent === 'Review bounces',
    );
    act(() => review!.click());
    expect(mock.query).toHaveBeenLastCalledWith(
      'ws',
      expect.objectContaining({ tab: 'recent', period: 'day' }),
    );
    expect(host.textContent).not.toMatch(/hard bounces ·|temporary failures/);
    render({ data: { ...page, health: { status: 'paused', paused: true, metrics } } });
    expect(host.textContent).toContain('Outgoing email temporarily paused');
    act(() => host.querySelector<HTMLButtonElement>('[role=alert] button')!.click());
    expect(mock.open).toHaveBeenCalledOnce();
    render({ data: { ...page, rows: [optout], active: 1, total: 1, recent: 0 } }, false);
    expect(host.textContent).not.toContain('Recent bounces');
    expect(host.textContent).toContain('CRM sequences');
    expect(host.querySelector('[aria-label^="Email type"]')).toBeNull();
  } finally {
    act(() => root.unmount());
  }
});

it('defaults to seven days and pages using the filtered total', () => {
  const host = document.createElement('div');
  const root = createRoot(host);
  mock.query.mockReturnValue({ data: { ...page, total: 51, active: 51 } });
  try {
    act(() =>
      root.render(
        <TooltipProvider>
          <EmailDeliveryTab workspaceId="ws" slug="acme" support crm initialSource="support" />
        </TooltipProvider>,
      ),
    );
    expect(mock.query).toHaveBeenLastCalledWith(
      'ws',
      expect.objectContaining({ source: 'support', period: 'week', tab: 'blocks', offset: 0 }),
    );
    act(() =>
      Array.from(host.querySelectorAll('button'))
        .find((b) => b.textContent === 'Next')!
        .click(),
    );
    expect(mock.query).toHaveBeenLastCalledWith('ws', expect.objectContaining({ offset: 50 }));
    act(() =>
      host
        .querySelectorAll('[role=tab]')[1]
        .dispatchEvent(new MouseEvent('mousedown', { button: 0, bubbles: true })),
    );
    expect(mock.query).toHaveBeenLastCalledWith(
      'ws',
      expect.objectContaining({ tab: 'recent', offset: 0, period: 'week' }),
    );
    expect(host.querySelector('[aria-label="Period: Last 7 days"]')).not.toBeNull();
    expect(host.querySelector('[aria-label^="Review block"]')).toBeNull();
    expect(host.textContent).not.toMatch(/hard bounces ·|temporary failures/);
  } finally {
    act(() => root.unmount());
  }
});

it('never offers an unblock for a CRM opt-out or a different block version', async () => {
  const root = createRoot(document.createElement('div'));
  const client = new QueryClient();
  mock.get.mockResolvedValue({
    data: { addresses: { [row.address]: { ...row, blocked: true, can_unblock: true, version: 'v2' } } },
    error: null,
  });
  const review = (item: typeof row | typeof optout) => (
    <QueryClientProvider client={client}>
      <EmailBlockReview
        key={item.source}
        row={item}
        workspaceId="ws"
        slug="acme"
        close={vi.fn()}
        onUnblock={vi.fn()}
      />
    </QueryClientProvider>
  );
  try {
    act(() => root.render(review(optout)));
    expect(mock.get).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain('opted out');
    expect(document.body.querySelector('[role=checkbox]')).toBeNull();
    act(() => root.render(review(row)));
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    expect(document.body.textContent).toContain('block has changed');
    expect(document.body.querySelector('[role=checkbox]')).toBeNull();
    expect(mock.post).not.toHaveBeenCalled();
  } finally {
    act(() => root.unmount());
    client.clear();
  }
});

it('limits review actions to administrators', () => {
  const host = document.createElement('div');
  const root = createRoot(host);
  try {
    act(() => root.render(<EmailPauseBanner slug="acme" canReview={false} />));
    expect(host.querySelector('a,button')).toBeNull();
    expect(host.textContent).toContain('workspace admin');
    act(() => root.render(<EmailPauseBanner slug="acme" canReview />));
    expect(host.querySelector('a')?.getAttribute('href')).toBe(
      '/w/acme/settings/email-delivery?type=support',
    );
  } finally {
    act(() => root.unmount());
  }
});
