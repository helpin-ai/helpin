// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it, vi } from 'vitest';

import { EmailDeliveryTab } from '../EmailDeliveryTab';
import { EmailPauseBanner } from '@/components/support/EmailPauseBanner';

const mock = vi.hoisted(() => ({ query: vi.fn(), open: vi.fn(), show: vi.fn() }));
vi.mock('@/components/support/emailHealth', () => ({ useEmailHealth: mock.query }));
vi.mock('@helpin-ai/react', () => ({ useHelpin: () => mock }));
vi.mock('@/lib/helpin', () => ({ helpinClient: mock }));
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

it('shows scoped details, the current rate and the conversation link, and handles empty and error states', () => {
  const host = document.createElement('div');
  const root = createRoot(host);
  const render = (response: unknown) => {
    mock.query.mockReturnValue(response);
    act(() => root.render(<EmailDeliveryTab workspaceId="ws" slug="acme" />));
  };
  const metrics = { sent: 250, bounced: 8, since: '2026-12-17T10:00:00Z' };
  try {
    render({ isPending: true });
    expect(host.textContent).toContain('Loading');
    render({ isError: true });
    expect(host.textContent).toContain('Try again');
    render({ data: { status: 'healthy', metrics: { ...metrics, sent: 0, bounced: 0 } } });
    expect(host.textContent).toContain('No outgoing emails');
    render({
      data: {
        status: 'warning',
        metrics,
        organization: true,
        bounces: [
          {
            id: '1',
            conversation_id: 'ticket',
            address: 'billing@example.org',
            reason: 'hard_bounce',
            occurred_at: metrics.since,
          },
        ],
      },
    });
    expect(host.textContent).toContain('3.2%');
    expect(host.textContent).toContain('Across your organization');
    expect(host.textContent).toContain('Hard bounce');
    expect(host.querySelector('a')?.getAttribute('href')).toBe('/w/acme/support/ticket');
    render({ data: { status: 'paused', paused: true, metrics } });
    expect(host.textContent).toContain('Outgoing email temporarily paused');
    act(() => host.querySelector('button')?.click());
    expect(mock.open).toHaveBeenCalledOnce();
  } finally {
    act(() => root.unmount());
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
      '/w/acme/settings/inboxes-routing?tab=delivery',
    );
  } finally {
    act(() => root.unmount());
  }
});
