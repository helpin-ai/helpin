// @vitest-environment jsdom
import { act, type ComponentProps } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import type { SupportReplyDeliveryMode } from '@/lib/pmTypes';
import { ReplyPreviewDialog } from '../ReplyPreviewDialog';

const mocks = vi.hoisted(() => ({
  preview: vi.fn(),
  sendTest: vi.fn(),
  user: { id: 'u1', email: 'sam@example.com', full_name: 'Sam', email_verified_at: '2026-01-01T00:00:00Z' } as Record<string, unknown> | null,
}));

vi.mock('@/lib/services/supportService', () => ({
  supportService: { previewReplyEmail: mocks.preview, sendReplyTestEmail: mocks.sendTest },
}));
vi.mock('@/hooks/queries/useSupport', () => ({ useChatSettings: () => ({ data: { settings: { brand_color: '#123456' } } }) }));
vi.mock('@/stores/authStore', () => ({ useAuthStore: (select: (state: { user: unknown }) => unknown) => select({ user: mocks.user }) }));
vi.mock('@/components/settings/WidgetPreview', () => ({
  WidgetPreview: ({ messages }: { messages: Array<{ content: string }> }) => <div data-testid="widget">{messages.map((m) => m.content).join('|')}</div>,
}));
vi.mock('../EmailBodyRenderer', () => ({ EmailBodyRenderer: ({ html }: { html: string }) => <div data-testid="email-body">{html}</div> }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let container: HTMLDivElement;
let root: Root;

async function render(mode: SupportReplyDeliveryMode, props: Partial<ComponentProps<typeof ReplyPreviewDialog>> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <ReplyPreviewDialog
            open
            onOpenChange={() => {}}
            workspaceId="ws"
            conversationId="conv"
            markdown="Hi <u>there</u>"
            deliveryMode={mode}
            attachments={[]}
            attachmentIds={[]}
            recipients={['customer@example.com']}
            cc={[]}
            {...props}
          />
        </TooltipProvider>
      </QueryClientProvider>,
    );
  });
}

const tabs = () => [...document.querySelectorAll('[role="tab"]')].map((tab) => tab.textContent);
const button = (text: string) => [...document.querySelectorAll('button')].find((element) => element.textContent?.includes(text));

beforeEach(() => {
  mocks.preview.mockResolvedValue({ data: { subject: 'Billing', from: 'Sam - Acme <help@acme.test>', html: '<p>Hi <u>there</u></p>', text: 'Hi there', attachments: [] }, error: null });
  mocks.sendTest.mockResolvedValue({ data: { sent_to: 'sam@example.com', remaining_today: 19 }, error: null });
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.clearAllMocks();
});

describe('ReplyPreviewDialog', () => {
  it('shows both tabs for chat and email, starting with chat', async () => {
    await render('chat_and_email');
    expect(tabs()).toEqual(['Chat', 'Email']);
    expect(document.querySelector('[data-testid="widget"]')?.textContent).toBe('Hi there');
  });

  it('shows only the email tab for email-only replies and renders the server email', async () => {
    await render('email_only');
    expect(tabs()).toEqual(['Email']);
    expect(mocks.preview).toHaveBeenCalledWith('ws', 'conv', { content: 'Hi <u>there</u>', delivery_mode: 'email_only', attachment_ids: undefined });
    await vi.waitFor(() => expect(document.querySelector('[data-testid="email-body"]')?.textContent).toBe('<p>Hi <u>there</u></p>'));
    expect(document.body.textContent).toContain('Billing');
  });

  it('shows the primary recipient in To and merged recipients after explicit copies in CC', async () => {
    await render('email_only', { recipients: ['customer@example.com', 'merged@example.com'], cc: ['boss@example.com'] });
    await vi.waitFor(() => expect(document.querySelector('dl')).not.toBeNull());
    const rows = [...document.querySelectorAll('dt')].map((term) => `${term.textContent}: ${term.nextElementSibling?.textContent}`);
    expect(rows).toContain('To: customer@example.com');
    expect(rows).toContain('CC: boss@example.com, merged@example.com');
  });

  it('says when the reply is translated before sending', async () => {
    await render('chat_and_email', { translateTo: 'German' });
    expect(document.querySelector('[role="note"]')?.textContent).toBe('Your reply will be translated to German before sending.');
    await render('chat_and_email', { translateTo: 'German', markdown: '' });
    expect(document.querySelector('[role="note"]')).toBeNull();
  });

  it.each(['slack', 'telegram'] as const)('uses the %s destination for the preview and test email', async (replyTransport) => {
    await render('chat_and_email', { replyTransport });
    expect(tabs()).toEqual(['Email']);
    const request = expect.objectContaining({ reply_transport: replyTransport, delivery_mode: 'chat_and_email' });
    expect(mocks.preview).toHaveBeenCalledWith('ws', 'conv', request);
    await act(async () => { button('Send a test to sam@example.com')?.click(); });
    expect(mocks.sendTest).toHaveBeenCalledWith('ws', 'conv', request);
  });

  it('shows an empty To line when there is no recipient yet', async () => {
    await render('email_only', { recipients: [], replyTransport: 'slack' });
    await vi.waitFor(() => expect(document.querySelector('dl')?.textContent).toContain('No email address yet'));
    expect(mocks.preview.mock.calls[0][2].reply_transport).toBeUndefined();
  });

  it('sends a test only to the signed-in user', async () => {
    await render('email_only');
    const send = button('Send a test to sam@example.com');
    expect(send?.disabled).toBe(false);
    await act(async () => { send?.click(); });
    expect(mocks.sendTest).toHaveBeenCalledWith('ws', 'conv', { content: 'Hi <u>there</u>', delivery_mode: 'email_only', attachment_ids: undefined });
  });

  it('disables test emails until the account email is verified', async () => {
    mocks.user = { id: 'u1', email: 'sam@example.com', full_name: 'Sam' };
    await render('email_only');
    expect(button('Send a test to sam@example.com')?.disabled).toBe(true);
    mocks.user = { id: 'u1', email: 'sam@example.com', full_name: 'Sam', email_verified_at: '2026-01-01T00:00:00Z' };
  });
});
