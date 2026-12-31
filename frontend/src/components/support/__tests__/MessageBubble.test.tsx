// @vitest-environment jsdom
import { act, type ComponentProps } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useAuthStore } from '@/stores/authStore'
import { useTaskPanelStore } from '@/stores/taskPanelStore'
import { api } from '@/lib/api'
import { supportService } from '@/lib/services/supportService'
import type { SupportMessage } from '@/lib/pmTypes'
import { TooltipProvider } from '@/components/ui/tooltip'
import { MessageBubble, sanitizeSupportShortcutSeed } from '../MessageBubble'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const LONG_PADDLE_URL = 'https://customer-portal.paddle.com/cpl_01jmc9m8bb4r0aqj6pwsfm3e28?action=update_subscription_payment_method&subscription_id=sub_01kjeeddmwt0qjg6snxcavej39&token=pga_eyJhbGciOiJFZERTQSIsImtpZCI6Imp3a18wMWhkazBtZDNzcHRtY3ZoYzR0dG0zZ2JoOSIsInR5cCI6IkpXVCJ9.eyJpZCI6InBnYV8wMWtwMnJtY2dnOHFtbmUyeHg4MWM5c3RldiIsInNlbGxlci1pZCI6IjIxNzkxNyIsInR5cGUiOiJzdGFuZGFyZCIsInZlcnNpb24iOiIxIiwidXNhZ2UiOiJjdXN0b21lci1wb3J0YWwtdXJsIiwic2NvcGUiOiJjdXN0b21lci5hZGp1c3RtZW50LnJlYWQgY3VzdG9tZXIuY2hlY2tvdXQuY3JlYXRlIGN1c3RvbWVyLmNoZWNrb3V0LnJlYWQgY3VzdG9tZXIuY3VzdG9tZXIucmVhZCBjdXN0b21lci5jdXN0b21lci51cGRhdGUgY3VzdG9tZXIuY3VzdG9tZXItYWRkcmVzcy5yZWFkIGN1c3RvbWVyLmN1c3RvbWVyLWFkZHJlc3MudXBkYXRlIGN1c3RvbWVyLmN1c3RvbWVyLWJ1c2luZXNzLnJlYWQgY3VzdG9tZXIuY3VzdG9tZXItYnVzaW5lc3MuY3JlYXRlIGN1c3RvbWVyLmN1c3RvbWVyLWJ1c2luZXNzLnVwZGF0ZSBjdXN0b21lci5jdXN0b21lci1wYXltZW50LW1ldGhvZC5yZWFkIGN1c3RvbWVyLmN1c3RvbWVyLXBheW1lbnQtbWV0aG9kLmRlbGV0ZSBjdXN0b21lci5pbnZvaWNlLnJlYWQgY3VzdG9tZXIuc3Vic2NyaXB0aW9uLWNhbmNlbC5jcmVhdGUgY3VzdG9tZXIuc3Vic2NyaXB0aW9uLWNvbnNlbnQtcmVxdWlyZW1lbnQtZ3JhbnQuY3JlYXRlIGN1c3RvbWVyLnN1YnNjcmlwdGlvbi1jb25zZW50LXJlcXVpcmVtZW50LnJlYWQgY3VzdG9tZXIuc3Vic2NyaXB0aW9uLnJlYWQgY3VzdG9tZXIuc3Vic2NyaXB0aW9uLnVwZGF0ZSBjdXN0b21lci50cmFuc2FjdGlvbi5jcmVhdGUgY3VzdG9tZXIudHJhbnNhY3Rpb24ucmVhZCBjdXN0b21lci50cmFuc2FjdGlvbi51cGRhdGUgY3VzdG9tZXIudHJhbnNhY3Rpb24ub3JpZ2luLnJlYWQiLCJpc3MiOiJndWVzdGFjY2Vzcy1zZXJ2aWNlIiwic3ViIjoiY3RtXzAxa2plZTRxdGpkeTBuMTZ4cmZ4cXllY2NtIiwiZXhwIjoxNzc2MTQ4MzE5LCJpYXQiOjE3NzYwNjE5MTl9.u1Lm-pF347MaDE92MtneXBR6a4KxXiobrEBXjXjVm5Jk49qqGHKSYpUswzVyZy9BU0kl26tvkonj3gjMVquzAA'

function findButtonByText(container: HTMLElement, text: string) {
  return Array.from(container.querySelectorAll('button')).find((button) => button.textContent?.includes(text)) ?? null
}

function deliveryButton(container: HTMLElement) {
  return container.querySelector<HTMLButtonElement>('button[data-slot="message-delivery-status"]')
}

function deliveryLabel(container: HTMLElement) {
  return deliveryButton(container)?.getAttribute('aria-label')
}

function renderBubble(
  message: SupportMessage,
  receiptStatus?: 'sent' | 'sending_email' | 'delivered' | 'sent_email' | 'delivered_email' | 'read' | 'read_email' | 'sent_outside_helpin' | null,
  extraProps: Partial<ComponentProps<typeof MessageBubble>> = {},
) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  const queryClient = new QueryClient()

  act(() => {
    root.render(
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <MessageBubble message={message} receiptStatus={receiptStatus} {...extraProps} />
        </TooltipProvider>
      </QueryClientProvider>,
    )
  })

  return {
    container,
    queryClient,
    cleanup: () => {
      act(() => {
        root.unmount()
      })
      container.remove()
      queryClient.clear()
    },
  }
}

describe('MessageBubble', () => {
  it.each([
    ['email_verification_requested', 'Ben requested email verification'],
    ['email_verified', 'Avery verified their email'],
    ['email_verification_skipped', 'Avery chose to continue in chat'],
  ] as const)('shows who acted and when for %s', (event, text) => {
    const rendered = renderBubble({
      id: 'm', workspace_id: 'ws', conversation_id: 'c', sender_type: 'system',
      sender_display_name: event === 'email_verification_requested' ? 'Ben Morgan' : undefined,
      message_type: 'system', system_event_type: event, is_internal: true, content: 'Verification event',
      created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    }, undefined, { customerDisplayName: 'Avery Lane' })
    try {
      const eventRow = rendered.container.querySelector('[data-support-system-callout]')
      expect(eventRow?.textContent).toContain(text)
      expect(eventRow?.querySelector('time')?.dateTime).toBe('2026-09-24T10:00:00Z')
    } finally { rendered.cleanup() }
  })

  it.each(['reply', 'note', 'system'] as const)('shows the calling app on a teammate %s', (messageType) => {
    const rendered = renderBubble({
      id: 'm', workspace_id: 'ws', conversation_id: 'c', sender_type: 'user', sender_display_name: 'Ada',
      message_type: messageType, system_event_type: messageType === 'system' ? 'resolved' : undefined,
      is_internal: messageType === 'note', content: 'Updated', metadata: JSON.stringify({ mcp_client_name: 'ChatGPT' }),
      created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    });
    try {
      expect(rendered.container.textContent).toContain('via ChatGPT');
    } finally { rendered.cleanup(); }
  });

  it.each([['user', true], ['customer', false]] as const)('formats composer tags for a %s message: %s', (senderType, formatted) => {
    const rendered = renderBubble({
      id: 'm', workspace_id: 'ws', conversation_id: 'c', sender_type: senderType, message_type: 'reply', is_internal: false,
      content: 'Use <u>this</u> and<br>that', created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    });
    try {
      const body = rendered.container.querySelector('.prose-chat');
      expect(!!body?.querySelector('u') && !!body?.querySelector('br')).toBe(formatted);
      if (!formatted) expect(body?.textContent).toContain('Use <u>this</u> and<br>that');
    } finally { rendered.cleanup(); }
  });

  it('attributes a private Telegram message to its own channel after a merge', () => {
    const rendered = renderBubble({
      id: 'telegram-dm', workspace_id: 'ws', conversation_id: 'merged', via_channel: 'telegram',
      sender_type: 'customer', message_type: 'reply', is_internal: false, content: 'Hello',
      created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    }, undefined, { source: 'email' });
    try {
      expect(rendered.container.textContent).toContain('Received from Telegram');
      expect(rendered.container.querySelector('a[href]')).toBeNull();
    } finally { rendered.cleanup(); }
  });

  it.each([
    ['https://northstar.slack.com/archives/C123/p1700000123456789?thread_ts=1700000000.000001', true],
    ['', false],
  ])('renders incoming Slack attribution with the available source (%s)', async (permalink, linked) => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: { permalink }, error: null });
    const rendered = renderBubble({
      id: 'slack-reply', workspace_id: 'ws', conversation_id: 'merged-conversation', via_channel: 'slack',
      sender_type: 'customer', message_type: 'reply', is_internal: false, content: 'Another example',
      created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    });
    try {
      expect(rendered.container.textContent).toContain('Received from Slack');
      await act(async () => {
        await vi.waitFor(() => expect(rendered.queryClient.isFetching()).toBe(0));
      });
      expect(get).toHaveBeenCalledWith('/support/inbox/messages/slack-reply/slack-source?workspace_id=ws');
      const link = rendered.container.querySelector<HTMLAnchorElement>('a[href]');
      if (linked) {
        expect(link?.href).toBe(permalink);
        expect(link?.target).toBe('_blank');
      } else {
        expect(link).toBeNull();
      }
    } finally {
      rendered.cleanup();
      get.mockRestore();
    }
  });

  it.each([
    ['**Billing update**\\\nPlease review @teammate.', true],
    ['**Billing update**\\\nContact person@example.com.', false],
  ])('preserves note markdown with mentions and email addresses: %s', (content, hasMention) => {
    const rendered = renderBubble({
      id: 'formatted-note', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user',
      sender_user_id: 'viewer', message_type: 'note', is_internal: true, content,
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    });
    try {
      const note = rendered.container.querySelector('[data-support-internal-note]');
      expect(note?.querySelector('strong')?.textContent).toBe('Billing update');
      expect(note?.querySelector('br')).not.toBeNull();
      expect(note?.textContent).not.toContain('**');
      expect(note?.textContent).not.toContain('\\');
      expect(Boolean(note?.querySelector('.mention-highlight'))).toBe(hasMention);
    } finally { rendered.cleanup(); }
  });

  it('opens the mentioned Slack profile in older internal notes and keeps code literal', () => {
    const rendered = renderBubble({
      id: 'slack-note', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user',
      message_type: 'reply', is_internal: true, content: '<@U123> ask <@W456|Maya> about `<@U999>`',
      metadata: JSON.stringify({ via: 'slack', slack_permalink: 'https://northstar.slack.com/archives/C123/p123' }),
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    });
    try {
      const note = rendered.container.querySelector('[data-support-internal-note]');
      expect(note?.querySelector('a[href="https://northstar.slack.com/team/U123"]')?.textContent).toBe('@Slack member');
      expect(note?.querySelector('a[href="https://northstar.slack.com/team/W456"]')?.textContent).toBe('@Maya');
      expect(note?.querySelector('code')?.textContent).toBe('<@U999>');
    } finally { rendered.cleanup(); }
  });

  it('highlights mentions inside formatted notes while preserving links and code', () => {
    const rendered = renderBubble({
      id: 'mention-note', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user',
      sender_user_id: 'viewer', message_type: 'note', is_internal: true,
      content: '- **@teammate**\n- `@code C:\\temp`\n- [@linked](https://example.com/@linked)',
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    });
    try {
      const note = rendered.container.querySelector('[data-support-internal-note]');
      expect(note?.querySelectorAll('li')).toHaveLength(3);
      expect(note?.querySelector('strong .mention-highlight')?.textContent).toBe('@teammate');
      expect(note?.querySelectorAll('.mention-highlight')).toHaveLength(1);
      expect(note?.querySelector('code')?.textContent).toBe('@code C:\\temp');
      expect(note?.querySelector('a')?.getAttribute('href')).toBe('https://example.com/@linked');
    } finally { rendered.cleanup(); }
  });

  it.each(['@teammate', '\\*literal\\* @teammate'])('highlights a standalone mention and respects escaped Markdown: %s', (content) => {
    const rendered = renderBubble({
      id: 'literal-note', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user',
      sender_user_id: 'viewer', message_type: 'note', is_internal: true, content,
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    });
    try {
      const note = rendered.container.querySelector('[data-support-internal-note]');
      expect(note?.querySelector('.mention-highlight')?.textContent).toBe('@teammate');
      expect(note?.querySelector('em')).toBeNull();
      if (content.startsWith('\\')) expect(note?.textContent).toContain('*literal*');
    } finally { rendered.cleanup(); }
  });

  it.each(['ai', 'agent'] as const)('uses the Helpin avatar for %s replies and internal notes', (senderType) => {
    for (const internal of [false, true]) {
      const rendered = renderBubble({
        id: 'ai-avatar', workspace_id: 'ws', conversation_id: 'conv', sender_type: senderType,
        message_type: internal ? 'note' : 'reply', is_internal: internal, content: 'A useful update.',
        sender_display_name: 'Helpin AI', sender_avatar_url: '/old-ai.png',
        created_at: '2026-09-28T10:00:00Z', updated_at: '2026-09-28T10:00:00Z',
      });
      try {
        expect(rendered.container.querySelector('.ask-agent-avatar')).not.toBeNull();
        expect(rendered.container.querySelector('img[src="/old-ai.png"]')).toBeNull();
        if (internal) expect(rendered.container.textContent).toContain('Internal note');
      } finally { rendered.cleanup(); }
    }
  });

  it('does not show confidence for an AI follow-up without a score', () => {
    const rendered = renderBubble({
      id: 'follow-up', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'ai',
      message_type: 'reply', is_internal: false, content: 'Do you still need help?',
      metadata: JSON.stringify({ ai_auto_reply: true, ai_reply_kind: 'inactivity_follow_up', ai_model: 'agent-runtime' }),
      created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    });
    try {
      expect(rendered.container.textContent).toContain('Do you still need help?');
      expect(rendered.container.textContent).not.toContain('NaN% confident');
      expect(rendered.container.textContent).not.toContain('% confident');
    } finally { rendered.cleanup(); }
  });

  it('still shows a recorded AI confidence score', () => {
    const rendered = renderBubble({
      id: 'scored', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'ai',
      message_type: 'reply', is_internal: false, content: 'Here is the answer.',
      metadata: JSON.stringify({ ai_auto_reply: true, ai_confidence: 0.87, ai_sources: [] }),
      created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    });
    try {
      expect(rendered.container.textContent).toContain('87% confident');
    } finally { rendered.cleanup(); }
  });

  it('closes the AI sources list on an outside click', async () => {
    const rendered = renderBubble({
      id: 'sourced', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'ai',
      message_type: 'reply', is_internal: false, content: 'Here is the answer.',
      metadata: JSON.stringify({ ai_auto_reply: true, ai_sources: [{ docId: 'doc-1', title: 'Refund policy', url: 'https://help.example.com/refunds' }] }),
      created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z',
    });
    try {
      const trigger = [...rendered.container.querySelectorAll('button')].find((button) => button.textContent === '1 source')!;
      await act(async () => { trigger.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
      expect(document.body.textContent).toContain('Refund policy');
      expect(trigger.getAttribute('aria-expanded')).toBe('true');

      await act(async () => { document.body.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true })); });
      expect(document.body.textContent).not.toContain('Refund policy');
      expect(trigger.getAttribute('aria-expanded')).toBe('false');
    } finally { rendered.cleanup(); }
  });

  it.each(['queued', 'preparing', 'sending', 'translating'] as const)('keeps %s delivery status below the bubble', (pending) => {
    const rendered = renderBubble({ id: 'sending', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user', message_type: 'reply', is_internal: false, content: 'Hello', pending_send: pending, created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z' });
    try {
      const expected = pending === 'translating' ? 'Translating…' : pending === 'queued' ? 'Queued' : 'Sending…';
      expect(rendered.container.querySelector('[role="status"]')?.getAttribute('aria-label')).toBe(expected);
      expect(rendered.container.querySelector('[data-slot="support-message-bubble-frame"]')?.textContent).not.toContain(expected);
      expect(rendered.container.textContent).not.toContain('Preparing…');
    } finally { rendered.cleanup(); }
  });

  it('keeps translation controls and timestamp together inside the bubble', () => {
    const rendered = renderBubble({ id: 'translated', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'customer', message_type: 'reply', is_internal: false, content: 'Hello', created_at: '2026-09-24T10:00:00Z', updated_at: '2026-09-24T10:00:00Z' }, undefined, { translationFooter: <button>Show original</button> });
    try {
      const footer = rendered.container.querySelector('[data-slot="support-message-footer"]');
      expect(footer?.querySelector('button')?.textContent).toBe('Show original');
      expect(footer?.querySelector('time')?.dateTime).toBe('2026-09-24T10:00:00Z');
      expect(footer?.closest('[data-slot="support-message-bubble-frame"]')).not.toBeNull();
    } finally { rendered.cleanup(); }
  });

  it.each(['ai_paused', 'ai_returned'] as const)('renders %s with the recorded actor', (event) => {
    const rendered = renderBubble({
      id: 'activity', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user',
      sender_user_id: 'arooj', sender_display_name: 'Arooj Bukhari', message_type: 'system', system_event_type: event, is_internal: true,
      sender_avatar_url: 'https://example.com/arooj.png',
      content: event === 'ai_returned' ? 'Returned to AI. AI will respond to the next customer message.' : 'AI paused.',
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    })
    try {
      expect(rendered.container.textContent).toContain(event === 'ai_paused' ? 'Arooj Paused AI.' : 'Arooj returned the conversation to AI.')
      expect(rendered.container.querySelector('[data-support-ai-activity]')).not.toBeNull()
      const callout = rendered.container.querySelector('[data-support-system-callout]')
      expect(callout?.firstElementChild?.getAttribute('src')).toBe('https://example.com/arooj.png')
      expect(rendered.container.querySelector('time')).toBeNull()
      if (event === 'ai_paused') expect(callout?.querySelector('strong')?.textContent).toBe('Paused AI')
      expect(rendered.container.textContent).not.toContain('left a private note')
    } finally { rendered.cleanup() }
  })

  it('keeps a legacy pause note accessible without displaying another handoff card', () => {
    const rendered = renderBubble({
      id: 'pause', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'agent',
      sender_user_id: 'former-member', sender_display_name: 'AI control', message_type: 'note', is_internal: true,
      content: 'AI handoff with historical context',
      metadata: JSON.stringify({ ai_handoff_brief: true, agent_authored: false, reason: 'paused_by_teammate' }),
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    })
    try {
      expect(rendered.container.textContent).toContain('A teammate Paused AI.')
      expect(rendered.container.querySelector('[data-support-ai-handoff]')).toBeNull()
      const details = rendered.container.querySelector('details')
      expect(details?.open).toBe(false)
      expect(details?.querySelector('summary')?.textContent).toBe('View original note')
      expect(details?.textContent).toContain('historical context')
      act(() => { details!.open = true })
      expect(details?.open).toBe(true)
    } finally { rendered.cleanup() }
  })

  it('does not mistake ordinary private notes for AI activity', () => {
    const rendered = renderBubble({
      id: 'ordinary', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user',
      sender_display_name: 'Arooj Bukhari', message_type: 'note', is_internal: true,
      content: 'Returned to AI. AI will respond to the next customer message.', metadata: '{invalid',
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    })
    try {
      expect(rendered.container.textContent).toContain('Internal note')
      expect(rendered.container.textContent).not.toContain('left a private note')
      expect(rendered.container.querySelector('[data-support-ai-activity]')).toBeNull()
    } finally { rendered.cleanup() }
  })

  it.each([true, false])('uses the author avatar and reply grouping for internal notes (last: %s)', (isLastInGroup) => {
    const rendered = renderBubble({
      id: 'note-avatar', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'user',
      sender_user_id: 'arooj', sender_display_name: 'Arooj Bukhari', sender_avatar_url: 'https://example.com/arooj.png',
      message_type: 'note', is_internal: true, content: 'Please review the account.',
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    }, undefined, { isLastInGroup });
    try {
      const note = rendered.container.querySelector('[data-support-internal-note]');
      expect(note?.textContent).toContain('Internal note');
      expect(note?.textContent).not.toContain('Arooj Bukhari');
      expect(note?.className).not.toContain('border-r-');
      expect(note?.querySelector('time')?.dateTime).toBe('2026-09-18T10:38:14Z');
      const avatar = rendered.container.querySelector('img[alt="Arooj Bukhari"]');
      if (isLastInGroup) expect(avatar?.getAttribute('src')).toBe('https://example.com/arooj.png');
      else expect(avatar).toBeNull();
    } finally { rendered.cleanup(); }
  });

  it('renders a legacy return note as an attributed activity', () => {
    const rendered = renderBubble({
      id: 'return', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'agent',
      sender_user_id: 'arooj', sender_display_name: 'AI control', message_type: 'note', is_internal: true,
      content: 'Returned to AI. AI will respond to the next customer message.', metadata: '{}',
      created_at: '2026-09-18T10:38:14Z', updated_at: '2026-09-18T10:38:14Z',
    }, null, { teammateDisplayName: 'Arooj Bukhari' })
    try {
      expect(rendered.container.textContent).toContain('Arooj returned the conversation to AI')
      expect(rendered.container.textContent).not.toContain('left a private note')
    } finally { rendered.cleanup() }
  })

  it('shows an AI handoff with expandable investigation details', () => {
    const rendered = renderBubble({
      id: 'handoff', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'agent',
      sender_display_name: 'AI control', message_type: 'note', is_internal: true,
      content: 'AI handoff\n\nIssue\nWorkspace switch fails\n\nAlready tried / suggested\n- Checked related tickets\n\nStill unresolved\n- Verify call sites\n\nReason for handoff\ncannot answer',
      metadata: JSON.stringify({ ai_handoff_brief: true, agent_authored: true }),
      created_at: '2026-09-18T10:32:14Z', updated_at: '2026-09-18T10:32:14Z',
    })
    try {
      expect(rendered.container.textContent).not.toContain('left a private note')
      expect(rendered.container.textContent).toContain('Workspace switch fails')
      const details = rendered.container.querySelector('details')
      expect(details).not.toBeNull()
      expect(details?.open).toBe(false)
      expect(details?.querySelector('summary')?.textContent).toBe('View details')
      expect(details?.textContent).toContain('Checked related tickets')
      expect(details?.textContent).not.toContain('Workspace switch fails')
      expect(rendered.container.textContent?.match(/Checked related tickets/g)).toHaveLength(1)
    } finally { rendered.cleanup() }
  })

  function handoffCardMessage(card: Record<string, unknown>): SupportMessage {
    return {
      id: 'handoff-card', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'agent',
      sender_display_name: 'AI control', message_type: 'note', is_internal: true,
      content: 'AI handoff\n\nReason\nplain-text copy',
      metadata: JSON.stringify({ ai_handoff_brief: true, agent_authored: true, handoff: card }),
      created_at: '2026-10-25T10:32:14Z', updated_at: '2026-10-25T10:32:14Z',
    }
  }

  it('shows a new workspace topic and next step before the supporting evidence', () => {
    const rendered = renderBubble(handoffCardMessage({
      overview: { headline: 'Orchard pickup moved', next_step: 'Confirm the delivery window.' },
      issue: 'The producer requested Friday.',
      checked: [{ source: 'Dispatch', finding: 'Thursday is on the manifest.' }],
      reason: 'Scheduling needs approval.',
    }))
    try {
      const card = rendered.container.querySelector('[data-support-ai-handoff]')!
      expect(card.querySelector('strong')?.textContent).toBe('Orchard pickup moved')
      expect(card.textContent).toContain('The producer requested Friday.')
      expect(card.textContent).toContain('Confirm the delivery window.')
      expect(card.textContent).not.toContain('Team only')
      const details = card.querySelector('details')!
      expect(details.open).toBe(false)
      expect(details.textContent).toContain('Dispatch: Thursday is on the manifest.')
      expect(details.textContent).not.toContain('Confirm the delivery window.')
      expect(card.textContent).not.toContain('plain-text copy')
    } finally { rendered.cleanup() }
  })

  it('gives a no-reply warning a plain headline without making the evidence clickable', () => {
    const rendered = renderBubble({
      ...handoffCardMessage({}), sender_display_name: 'Helpin AI',
      metadata: JSON.stringify({
        ai_no_reply: true, reason: 'needs_review',
        overview: { headline: 'Possible cargo diversion', warning: true },
        summary: 'The [destination](https://example.test/) changed.',
      }),
    })
    try {
      const note = rendered.container.querySelector('[data-support-ai-note] section')!
      expect(note.querySelector('strong')?.textContent).toContain('Warning')
      expect(note.textContent).toContain('Possible cargo diversion')
      expect(note.textContent).toContain('destination')
      expect(note.querySelector('a')).toBeNull()
      expect(note.textContent).not.toContain('Next step')
      expect(note.textContent).not.toContain('plain-text copy')
      expect(note.querySelector('button[aria-label="Message actions"]')).not.toBeNull()
      expect(rendered.container.querySelectorAll('.ask-agent-avatar')).toHaveLength(1)
      expect(rendered.container.querySelector('[data-support-ai-handoff]')).toBeNull()
    } finally { rendered.cleanup() }
  })

  it('keeps the recommended step, supporting evidence and draft separate in a folded handoff', () => {
    const rendered = renderBubble(handoffCardMessage({
      overview: { headline: 'Address change needs approval', next_step: 'Confirm the new address.' },
      issue: 'A new contact requested a change.',
      reason: 'Only the owner can approve it.',
      held_reply: 'Please ask the owner to confirm.',
    }), undefined, { folded: true })
    try {
      const card = rendered.container.querySelector<HTMLDetailsElement>('[data-support-ai-handoff] details')!
      expect(card.open).toBe(false)
      expect(card.querySelector('summary strong')?.textContent).toBe('Address change needs approval')
      act(() => { card.open = true })
      expect(card.textContent?.match(/Next step/g)).toHaveLength(1)
      expect(card.textContent).toContain('Draft reply')
      expect(card.querySelector('details')?.textContent).toContain('Only the owner can approve it.')
      expect(card.querySelector('details')?.textContent).not.toContain('Please ask the owner')
      expect(findButtonByText(card, 'Use this reply')).not.toBeNull()
    } finally { rendered.cleanup() }
  })

  it('shares the thread clock and AI card layout without labeling a teammate note as AI', () => {
    const content = 'Please check the delivery date.'
    const base = { ...handoffCardMessage({}), content, metadata: '{}', sender_display_name: 'Dispatch assistant' }
    const agent = renderBubble({ ...base, sender_agent_id: 'dispatch' })
    const teammate = renderBubble({ ...base, sender_type: 'user', sender_user_id: 'lee' })
    const handoff = renderBubble(handoffCardMessage({ reason: 'Please review.' }))
    const code = renderBubble({ ...codeCheckMessage({ status: 'done', found: 'Confirmed.' }), updated_at: base.created_at })
    try {
      expect(teammate.container.querySelector('[data-support-ai-note]')).toBeNull()
      expect(teammate.container.textContent).toContain('Internal note')
      expect(agent.container.querySelector('strong')?.textContent).toBe('Dispatch assistant')
      expect(agent.container.textContent).toContain(content)
      for (const { container } of [agent, handoff, code]) {
        expect(container.querySelectorAll('section .ask-agent-avatar')).toHaveLength(1)
        expect(container.querySelector('section time')?.textContent).toBe(teammate.container.querySelector('time')?.textContent)
        expect(container.textContent).not.toContain('Team only')
      }
    } finally { agent.cleanup(); teammate.cleanup(); handoff.cleanup(); code.cleanup() }
  })

  it.each([
    { sender_type: 'agent' as const, metadata: { ai_no_reply: true, reason: 'automated_message' } },
    { sender_type: 'agent' as const, metadata: { ai_no_reply: true, overview: { headline: 12 }, summary: 'Untrusted' } },
    { sender_type: 'user' as const, metadata: { ai_no_reply: true, overview: { headline: 'Untrusted' }, summary: 'Untrusted' } },
  ])('keeps ordinary and older note text intact %#', ({ sender_type, metadata }) => {
    const rendered = renderBubble({
      ...handoffCardMessage({}), sender_type, sender_display_name: 'Author', content: 'Original note', metadata: JSON.stringify(metadata),
    })
    try {
      const note = rendered.container.querySelector('[data-support-internal-note]')!
      expect(note.textContent).toContain('Original note')
      expect(note.textContent).not.toContain('Untrusted')
    } finally { rendered.cleanup() }
  })

  it('shows the structured AI handoff open, each fact once', () => {
    const rendered = renderBubble(handoffCardMessage({
      issue: 'Wants a refund after paying yearly.',
      reason: "Refunds need a teammate's decision.",
      checked: [{ source: 'Help articles', finding: 'Full refund within 14 days.' }, { source: 'Billing' }],
      unavailable_data: ['Payment history'],
    }))
    try {
      const card = rendered.container.querySelector('[data-support-ai-handoff]')
      expect(card?.querySelector('details')).toBeNull()
      expect(card?.textContent).toContain('Wants a refund after paying yearly.')
      expect(card?.textContent).toContain("Refunds need a teammate's decision.")
      expect(card?.textContent).toContain('Help articles: Full refund within 14 days.')
      expect(card?.textContent).toContain("Couldn't checkPayment history")
      expect(card?.textContent).not.toContain('plain-text copy')
      expect(card?.textContent).not.toContain('Next steps')
    } finally { rendered.cleanup() }
  })

  it('says AI checked nothing only when the server confirmed it', () => {
    const confirmed = renderBubble(handoffCardMessage({ reason: 'The customer asked to talk to a person.', nothing_checked: true }))
    const unknown = renderBubble(handoffCardMessage({ reason: 'The AI service was unavailable, so AI didn\'t reply.' }))
    try {
      expect(confirmed.container.textContent).toContain('AI checkedNothing.')
      expect(unknown.container.textContent).not.toContain('AI checked')
    } finally {
      confirmed.cleanup()
      unknown.cleanup()
    }
  })

  it('puts the held reply in the composer and asks Ask Agent to update docs', async () => {
    const { useSupportInboxStore } = await import('@/stores/supportInboxStore')
    const restored = vi.fn()
    const listener = (event: Event) => restored((event as CustomEvent).detail)
    window.addEventListener('support:restore-draft', listener)
    const rendered = renderBubble(handoffCardMessage({
      reason: "AI's answer didn't pass its source check, so it wasn't sent.",
      held_reply: 'Hi Sam,\n\nStarter does not include API access.',
      help_article_gap: 'Whether Starter includes API access',
    }))
    try {
      act(() => { findButtonByText(rendered.container, 'Use this reply')?.click() })
      expect(restored).toHaveBeenCalledWith({ conversationId: 'conv', markdown: 'Hi Sam,\n\nStarter does not include API access.' })
      act(() => { findButtonByText(rendered.container, 'Ask Agent to update docs')?.click() })
      const state = useSupportInboxStore.getState()
      expect(state.detailSidebarMode).toBe('agents')
      expect(state.agentDraft?.conversationId).toBe('conv')
      expect(state.agentDraft?.text).toContain('Whether Starter includes API access')
    } finally {
      window.removeEventListener('support:restore-draft', listener)
      useSupportInboxStore.setState({ detailSidebarMode: 'details', agentDraft: null })
      rendered.cleanup()
    }
  })

  function codeCheckMessage(check: Record<string, unknown>): SupportMessage {
    return {
      id: 'code-check', workspace_id: 'ws', conversation_id: 'conv', sender_type: 'agent',
      sender_display_name: 'Code check', message_type: 'note', is_internal: true,
      content: 'Code check\n\nplain-text copy',
      metadata: JSON.stringify({ investigation_id: 'code-check', code_check: check }),
      created_at: '2026-10-25T10:33:00Z', updated_at: '2026-10-25T10:43:00Z',
    }
  }

  const draft = 'Hi there,\n\nWe checked **both** orders.\n\nYour updated receipt is attached.'
  it.each([
    ['handoff', handoffCardMessage({ reason: 'Confirm the amount.', held_reply: draft })],
    ['code check', codeCheckMessage({ status: 'done', found: 'Private findings.', reply: draft })],
    ['saved reply', {
      ...handoffCardMessage({}), sender_type: 'user' as const, message_type: 'reply' as const,
      metadata: JSON.stringify({ reply_draft: true, suggested_reply: draft }),
    }],
    ['legacy investigation', {
      ...handoffCardMessage({}), metadata: JSON.stringify({ report_format: 'support_v1', suggested_reply: draft }),
    }],
  ] as const)('copies only the full %s draft without restoring it into the composer', async (_, message) => {
    const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
    const writeText = vi.fn().mockResolvedValue(undefined)
    const restore = vi.fn()
    const rendered = renderBubble(message)
    try {
      Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
      window.addEventListener('support:restore-draft', restore)
      const button = rendered.container.querySelector<HTMLButtonElement>('button[aria-label="Copy draft reply"]')!
      await act(async () => button.click())
      expect(writeText).toHaveBeenCalledExactlyOnceWith(draft)
      expect(restore).not.toHaveBeenCalled()
      expect(button.getAttribute('aria-label')).toBe('Draft reply copied')
    } finally {
      window.removeEventListener('support:restore-draft', restore)
      if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
      else Reflect.deleteProperty(navigator, 'clipboard')
      rendered.cleanup()
    }
  })

  it('omits draft actions for a blank reply', () => {
    const rendered = renderBubble(codeCheckMessage({ status: 'done', found: 'Checked.', reply: '   ' }))
    try {
      expect(rendered.container.querySelector('[aria-label="Copy draft reply"]')).toBeNull()
      expect(rendered.container.textContent).not.toContain('Draft reply')
    } finally { rendered.cleanup() }
  })

  it.each([
    ['handoff', handoffCardMessage({
      issue: '**Payment failed**', reason: 'Missing `receipt`',
      open_questions: ['Verify **billing**'], held_reply: 'Try **again**',
    })],
    ['code check', codeCheckMessage({
      status: 'done', found: '**Payment failed**', investigate: 'Missing `receipt`',
      unavailable_data: ['Verify **billing**'], reply: 'Try **again**',
    })],
  ] as const)('renders Markdown in the %s card and its folded preview', (_, message) => {
    const rendered = renderBubble(message, undefined, { folded: true })
    try {
      const card = rendered.container.querySelector('details')!
      expect(card.querySelector('code')?.textContent).toBe('receipt')
      expect(card.textContent).not.toMatch(/\*\*|`receipt`/)
      expect(card.querySelector('summary')?.textContent).toContain('Payment failed')
      expect([...card.querySelectorAll('strong')].map(node => node.textContent)).toEqual(expect.arrayContaining(['Payment failed', 'billing', 'again']))
    } finally { rendered.cleanup() }
  })

  it('shows a running code check card with what it is checking', () => {
    const rendered = renderBubble(codeCheckMessage({ status: 'running', focus: 'How approving a post sets its publishing time' }))
    try {
      const card = rendered.container.querySelector('[data-support-code-check]')
      expect(card?.textContent).toContain('Checking the code: How approving a post sets its publishing time')
      expect(card?.textContent).toContain('Details will appear here when done.')
      expect(card?.querySelector('button')).toBeNull()
      expect(card?.textContent).not.toContain('plain-text copy')
    } finally { rendered.cleanup() }
  })

  it('shows only the reason when a code check fails', () => {
    const rendered = renderBubble(codeCheckMessage({ status: 'failed', message: "The code check didn't finish, so it has no findings." }))
    try {
      const card = rendered.container.querySelector('[data-support-code-check]')
      expect(card?.textContent).toContain("The code check didn't finish, so it has no findings.")
      expect(card?.textContent).not.toContain('Next steps')
    } finally { rendered.cleanup() }
  })

  it('turns code check findings into next steps', async () => {
    const { useSupportInboxStore } = await import('@/stores/supportInboxStore')
    const link = vi.spyOn(supportService, 'linkConversationTask').mockResolvedValue({ data: {}, error: null, status: 200 } as never)
    const created = vi.fn()
    const restored = vi.fn()
    const onCreate = (event: Event) => created((event as CustomEvent).detail)
    const onRestore = (event: Event) => restored((event as CustomEvent).detail)
    window.addEventListener('support:create-task', onCreate)
    window.addEventListener('support:restore-draft', onRestore)
    const existing = renderBubble(codeCheckMessage({
      status: 'done',
      found: 'Most likely: drafts are not scheduled on approval.',
      reply: 'Hi Jonas,\n\nOpen the post and click Schedule.',
      task: { kind: 'existing', key: 'APP-4240', id: 'task-4240', text: 'keep the chosen time' },
      investigate: "Whether last week's release changed approvals.",
      unavailable_data: ['Server error logs'],
      engineering: '`ApprovalBuilder.php:233` skips drafts.',
    }))
    const proposed = renderBubble(codeCheckMessage({ status: 'done', found: 'No cause found.', task: { kind: 'new', text: 'CSV import stops after 1,000 rows' } }))
    try {
      const card = existing.container.querySelector('[data-support-code-check]')
      expect(card?.textContent).toContain('What AI found')
      expect(card?.textContent).toContain("Couldn't checkServer error logs")
      expect(card?.textContent).toContain('Already covered by APP-4240: keep the chosen time')
      expect(card?.querySelector('details summary')?.textContent).toBe('Engineering details')
      act(() => { findButtonByText(existing.container, 'Use this reply')?.click() })
      expect(restored).toHaveBeenCalledWith({ conversationId: 'conv', markdown: 'Hi Jonas,\n\nOpen the post and click Schedule.' })
      await act(async () => { findButtonByText(existing.container, 'Link APP-4240')?.click() })
      expect(link).toHaveBeenCalledWith('ws', 'conv', { task_id: 'task-4240' })
      act(() => { findButtonByText(existing.container, 'Ask Agent')?.click() })
      expect(useSupportInboxStore.getState().agentDraft?.text).toContain("Whether last week's release changed approvals.")
      act(() => { findButtonByText(proposed.container, 'Create task')?.click() })
      expect(created).toHaveBeenCalledWith({ conversationId: 'conv' })
    } finally {
      link.mockRestore()
      window.removeEventListener('support:create-task', onCreate)
      window.removeEventListener('support:restore-draft', onRestore)
      useSupportInboxStore.setState({ detailSidebarMode: 'details', agentDraft: null })
      existing.cleanup()
      proposed.cleanup()
    }
  })

  it('shows a linked task instead of the link action', () => {
    const rendered = renderBubble(codeCheckMessage({ status: 'done', found: 'x', task: { kind: 'existing', key: 'APP-4240', id: 'task-4240', text: 'y' } }), undefined, { linkedTaskId: 'task-4240' })
    try {
      expect(rendered.container.textContent).toContain('Linked to this conversation')
      expect(findButtonByText(rendered.container, 'Link APP-4240')).toBeNull()
    } finally { rendered.cleanup() }
  })

  it('folds an older AI card to one line', () => {
    const rendered = renderBubble(handoffCardMessage({ issue: 'Wants a refund.', reason: 'Refunds need a teammate.' }), undefined, { folded: true })
    try {
      const details = rendered.container.querySelector('[data-support-ai-handoff] details')
      expect(details).not.toBeNull()
      expect(details?.open).toBe(false)
      expect(details?.querySelector('summary')?.textContent).toContain('Wants a refund.')
    } finally { rendered.cleanup() }
  })

  it('keeps copying available while hiding composer and docs actions in read-only views', () => {
    const rendered = renderBubble(handoffCardMessage({ reason: 'x', held_reply: 'Hi', help_article_gap: 'Exports' }), undefined, { readOnly: true })
    try {
      expect(rendered.container.textContent).toContain('Next steps')
      expect(rendered.container.querySelector('button[aria-label="Copy draft reply"]')).not.toBeNull()
      expect(findButtonByText(rendered.container, 'Use this reply')).toBeNull()
      expect(findButtonByText(rendered.container, 'Ask Agent to update docs')).toBeNull()
    } finally { rendered.cleanup() }
  })

  it.each([true, false])('shows saved visitor feedback below the AI bubble (%s)', async (helpful) => {
    const message: SupportMessage = {
      id: 'feedback-answer', workspace_id: 'ws-1', conversation_id: 'conv-1',
      sender_type: 'ai', content: 'A useful answer', message_type: 'reply', is_internal: false,
      metadata: JSON.stringify({ visitor_feedback: { helpful, submitted_at: '2026-09-13T12:00:00Z' } }),
      created_at: '2026-09-13T11:59:00Z', updated_at: '2026-09-13T12:00:00Z',
    }
    const rendered = renderBubble(message)
    try {
      const row = rendered.container.querySelector('[data-slot="support-answer-feedback"]')
      const frame = rendered.container.querySelector('[data-slot="support-message-bubble-frame"]')
      const label = helpful ? 'Visitor marked helpful' : 'Visitor marked unhelpful'
      const badge = row?.querySelector('[role="img"]')
      expect(badge?.getAttribute('aria-label')).toBe(label)
      expect(frame?.contains(row)).toBe(false)
      expect(rendered.container.querySelector('[data-slot="support-message-bubble"]')?.contains(row)).toBe(true)
      expect(row?.className).toContain('justify-start')
      await act(async () => { badge!.dispatchEvent(new FocusEvent('focusin', { bubbles: true })) })
      expect(document.querySelector('[role="tooltip"]')?.textContent).toBe(label)
    } finally { rendered.cleanup() }
  })

  it.each([
    { sender: 'customer', via: 'email', source: 'widget', expected: 'via Email' },
    { sender: 'customer', via: 'widget', source: 'email', expected: 'via Chat' },
    { sender: 'customer', via: 'portal', source: 'portal', expected: 'via Portal' },
    { sender: 'user', via: 'email', source: 'widget', expected: 'via Email' },
    { sender: 'user', via: 'email', source: 'widget', mode: 'chat_and_email', expected: 'via Chat + email' },
    { sender: 'user', via: 'email', source: 'email', internal: true, expected: null },
  ] as const)('uses the message channel in the time tooltip: $sender/$via/$source/$expected', async ({ sender, via, source, expected, ...options }) => {
    const message: SupportMessage = {
      id: 'channel-message', workspace_id: 'ws-1', conversation_id: 'conv-1',
      sender_type: sender, content: 'Message channel', message_type: 'reply',
      is_internal: 'internal' in options && options.internal,
      via_channel: via,
      metadata: 'mode' in options ? JSON.stringify({ delivery_mode: options.mode }) : undefined,
      created_at: '2026-09-13T09:04:00Z', updated_at: '2026-09-13T09:04:00Z',
    }
    const rendered = renderBubble(message, undefined, { source })
    try {
      const trigger = rendered.container.querySelector('time')?.closest('[data-slot="tooltip-trigger"]')
      expect(trigger).toBeTruthy()
      await act(async () => { trigger!.dispatchEvent(new FocusEvent('focusin', { bubbles: true })) })
      const tooltip = document.querySelector('[role="tooltip"]')
      expect(tooltip).toBeTruthy()
      if (expected) expect(tooltip?.textContent).toContain(expected)
      else expect(tooltip?.textContent).not.toContain('via ')
    } finally { rendered.cleanup() }
  })

  it.each([
    ['customer', false],
    ['user', false],
    ['ai', false],
    ['agent', false],
    ['user', true],
  ] as const)('shows a clock time on grouped %s messages (note: %s)', (senderType, isInternal) => {
    const createdAt = '2026-09-13T09:04:00.000Z'
    const message: SupportMessage = {
      id: 'timed-message', workspace_id: 'ws-1', conversation_id: 'conv-1',
      sender_type: senderType, content: 'Yes', message_type: 'reply',
      is_internal: isInternal, created_at: createdAt, updated_at: createdAt,
    }
    const rendered = renderBubble(message, null, { isConsecutive: true, isLastInGroup: false })
    const time = rendered.container.querySelector('time')
    expect(time?.getAttribute('datetime')).toBe(createdAt)
    expect(time?.textContent).toBe(new Date(createdAt).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }))
    expect(time?.getAttribute('title')).toBeTruthy()
    rendered.cleanup()
  })

  it('shows one timestamp for an image-only message', () => {
    const message: SupportMessage = {
      id: 'timed-image', workspace_id: 'ws-1', conversation_id: 'conv-1',
      sender_type: 'customer', content: '', message_type: 'reply', is_internal: false,
      created_at: '2026-09-13T09:04:00.000Z', updated_at: '2026-09-13T09:04:00.000Z',
      attachments: [{ id: 'image-1', file_name: 'photo.png', file_type: 'image/png', file_size: 100, file_key: 'photo.png' }],
    }
    const rendered = renderBubble(message)
    expect(rendered.container.querySelectorAll('time')).toHaveLength(1)
    rendered.cleanup()
  })

  beforeEach(() => {
    if (!globalThis.ResizeObserver) {
      globalThis.ResizeObserver = class ResizeObserver {
        observe() {}
        unobserve() {}
        disconnect() {}
      }
    }
    useAuthStore.setState({
      user: {
        id: 'viewer-1',
        email: 'viewer@example.com',
        full_name: 'Viewer',
        organization_id: 'org-1',
        created_at: '2026-04-01T00:00:00Z',
        updated_at: '2026-04-01T00:00:00Z',
      },
      loading: false,
      serverUnreachable: false,
    })
  })

  it.each([
    { senderID: 'teammate-2', expectedName: 'Teammate' },
    { senderID: undefined, expectedName: 'Teammate' },
    { senderID: 'viewer-1', expectedName: 'Viewer' },
  ])('only falls back to the viewer name for their own message ($senderID)', ({ senderID, expectedName }) => {
    const rendered = renderBubble({
      id: 'reply', workspace_id: 'ws-1', conversation_id: 'conv-1',
      sender_type: 'user', sender_user_id: senderID,
      sender_avatar_url: '/sender.png', content: 'Hello', is_internal: false,
      created_at: '2026-09-15T09:00:00Z', updated_at: '2026-09-15T09:00:00Z',
    })
    try {
      expect(rendered.container.querySelector('img[src="/sender.png"]')?.getAttribute('alt')).toBe(expectedName)
    } finally { rendered.cleanup() }
  })

  it('removes markdown hard-break escapes when seeding shortcut content', () => {
    expect(sanitizeSupportShortcutSeed('Hi Caleb,\\\n\\\nThank you for reaching out.')).toBe(
      'Hi Caleb,\n\nThank you for reaching out.',
    )
  })

  afterEach(() => {
    document.body.innerHTML = ''
    useAuthStore.setState({ user: null, loading: false, serverUnreachable: false })
  })

  it('uses source-specific icon avatars for automated routing events', () => {
    const ruleMessage: SupportMessage = {
      id: 'msg-rule-route',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'ai',
      sender_display_name: 'Routing',
      content: "Routing rule moved to inbox 'Billing'.",
      message_type: 'system',
      system_event_type: 'triage_routed',
      is_internal: true,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    }
    const aiMessage: SupportMessage = {
      ...ruleMessage,
      id: 'msg-ai-route',
      sender_display_name: 'Helpin AI',
      content: "AI routing moved to inbox 'Billing'.",
    }

    const renderedRule = renderBubble(ruleMessage)
    expect(renderedRule.container.querySelector('[aria-label="Routing rule"]')).toBeTruthy()
    expect(renderedRule.container.textContent).not.toContain('RRouting rule')
    renderedRule.cleanup()

    const renderedAI = renderBubble(aiMessage)
    expect(renderedAI.container.querySelector('[aria-label="AI routing"]')).toBeTruthy()
    expect(renderedAI.container.textContent).not.toContain('HAI routing')
    renderedAI.cleanup()
  })

  it('renders resolved system messages with a green check treatment', () => {
    const message: SupportMessage = {
      id: 'msg-resolved',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'agent-1',
      sender_display_name: 'Sarah Khan',
      content: 'Sarah resolved this conversation.',
      message_type: 'system',
      system_event_type: 'resolved',
      is_internal: true,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    }

    const rendered = renderBubble(message)
    const resolvedIcon = rendered.container.querySelector('[aria-label="Resolved"]')
    expect(resolvedIcon).toBeTruthy()
    expect(resolvedIcon?.className).toContain('text-emerald-600')
    const actorAvatar = rendered.container.querySelector('img[alt="Sarah Khan"], [aria-label="Sarah Khan"]')
    expect(actorAvatar).toBeTruthy()
    expect(resolvedIcon?.compareDocumentPosition(actorAvatar as Node) ?? 0).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
    expect(rendered.container.querySelector('.px-3.py-1.text-xs')).toBeTruthy()
    expect(rendered.container.querySelector('.text-sm')?.textContent).not.toBe('Sarah resolved this conversation.')
    expect(rendered.container.textContent).toContain('Sarah resolved this conversation.')
    rendered.cleanup()
  })

  it('renders reopened system messages like neutral routing timeline events', () => {
    const message: SupportMessage = {
      id: 'msg-reopened',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'agent-1',
      sender_display_name: 'Sarah Khan',
      content: 'Sarah reopened this conversation.',
      message_type: 'system',
      system_event_type: 'reopened',
      is_internal: true,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.querySelector('.px-3.py-1.text-xs')).toBeTruthy()
    expect(rendered.container.querySelector('[aria-label="Reopened"]')).toBeNull()
    expect(rendered.container.textContent).toContain('Sarah reopened this conversation.')
    rendered.cleanup()
  })

  it('preserves the assignee in assignment system event content', () => {
    const message: SupportMessage = {
      id: 'msg-assigned-legacy',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_display_name: 'Sarah Khan',
      content: 'Sarah assigned this conversation to Adeel.',
      message_type: 'system',
      system_event_type: 'assigned',
      is_internal: true,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.textContent).toContain('Sarah assigned this conversation to Adeel.')
    expect(rendered.container.querySelector('strong')?.textContent).toBe('Adeel')
    rendered.cleanup()
  })

  it('bolds important values in support audit system events', () => {
    const messages: SupportMessage[] = [
      {
        id: 'msg-recipient-updated',
        workspace_id: 'ws-1',
        conversation_id: 'conv-1',
        sender_type: 'user',
        sender_display_name: 'Sarah Khan',
        content: 'Sarah made jane@example.com the primary recipient. Sarah added teammate@example.com to Cc.',
        message_type: 'system',
        system_event_type: 'email_recipients_updated',
        is_internal: true,
        created_at: '2026-06-12T09:00:00.000Z',
        updated_at: '2026-06-12T09:00:00.000Z',
      },
      {
        id: 'msg-tag-added',
        workspace_id: 'ws-1',
        conversation_id: 'conv-1',
        sender_type: 'user',
        sender_display_name: 'Sarah Khan',
        content: 'Sarah added tag Billing.',
        message_type: 'system',
        system_event_type: 'tag_added',
        is_internal: true,
        created_at: '2026-06-12T09:00:00.000Z',
        updated_at: '2026-06-12T09:00:00.000Z',
      },
      {
        id: 'msg-task-created',
        workspace_id: 'ws-1',
        conversation_id: 'conv-1',
        sender_type: 'user',
        sender_display_name: 'Sarah Khan',
        content: 'Sarah created task #ENG-123: Fix billing webhook.',
        message_type: 'system',
        system_event_type: 'task_created',
        is_internal: true,
        created_at: '2026-06-12T09:00:00.000Z',
        updated_at: '2026-06-12T09:00:00.000Z',
      },
    ]

    const rendered = messages.map((message) => renderBubble(message, undefined, {
      workspaceSlug: 'acme',
      linkedTaskId: 'task-123',
    }))
    expect(rendered[0].container.querySelectorAll('strong')[0]?.textContent).toBe('jane@example.com')
    expect(rendered[0].container.querySelectorAll('strong')[1]?.textContent).toBe('teammate@example.com')
    expect(rendered[1].container.querySelector('strong')?.textContent).toBe('Billing')
    expect(rendered[2].container.querySelectorAll('strong')[0]?.textContent).toBe('#ENG-123')
    expect(rendered[2].container.querySelectorAll('strong')[1]?.textContent).toBe('Fix billing webhook')
    expect(rendered[2].container.querySelector('a')?.getAttribute('href')).toBe('/w/acme/pm/tasks/task-123')
    expect(rendered[2].container.querySelector('[data-support-system-callout]')?.className).toContain('max-w-[70%]')
    expect(rendered[2].container.querySelector('[data-task-created-event]')?.className).not.toContain('mx-auto')
    expect(rendered[2].container.querySelector('[data-task-created-prefix]')?.className).toContain('mr-1')
    expect(rendered[2].container.querySelector('[data-task-created-link]')?.className).toContain('hover:bg-muted')
    expect(rendered[2].container.querySelector('[data-task-created-title]')?.className).toContain('truncate')
    rendered.forEach((entry) => entry.cleanup())
  })

  it('strikes through removed tags and Cc addresses but not added ones', () => {
    const base = {
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_display_name: 'Sarah Khan',
      message_type: 'system',
      is_internal: true,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    } as const
    const tagAdded = renderBubble({ ...base, id: 'msg-tag-added', content: 'Sarah added tag Billing.', system_event_type: 'tag_added' })
    const tagRemoved = renderBubble({ ...base, id: 'msg-tag-removed', content: 'Sarah removed tag Billing.', system_event_type: 'tag_removed' })
    const recipients = renderBubble({
      ...base,
      id: 'msg-cc',
      content: 'Sarah added new@example.com to Cc. Sarah removed old@example.com from Cc.',
      system_event_type: 'email_recipients_updated',
    })

    expect(tagAdded.container.querySelector('strong')?.className).not.toContain('line-through')
    const removedTag = tagRemoved.container.querySelector('strong')
    expect(removedTag?.textContent).toBe('Billing')
    expect(removedTag?.className).toContain('line-through')
    const [added, removed] = recipients.container.querySelectorAll('strong')
    expect(added?.textContent).toBe('new@example.com')
    expect(added?.className).not.toContain('line-through')
    expect(removed?.textContent).toBe('old@example.com')
    expect(removed?.className).toContain('line-through')
    ;[tagAdded, tagRemoved, recipients].forEach((entry) => entry.cleanup())
  })

  it('links linked and unlinked task events to their own task and names the agent', () => {
    const base = {
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_display_name: 'Sarah Khan',
      message_type: 'system',
      is_internal: true,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    } as const
    const linked = renderBubble({
      ...base,
      id: 'msg-task-linked',
      content: 'Sarah linked task #ENG-124: Retry failed webhooks.',
      system_event_type: 'task_linked',
      metadata: JSON.stringify({ task_id: 'task-124', via_agent: 'Ask Agent' }),
    }, undefined, { workspaceSlug: 'acme', linkedTaskId: 'task-123' })
    const unlinked = renderBubble({
      ...base,
      id: 'msg-task-unlinked',
      content: 'Sarah unlinked task #ENG-125: Old billing bug.',
      system_event_type: 'task_unlinked',
      metadata: JSON.stringify({ task_id: 'task-125' }),
    }, undefined, { workspaceSlug: 'acme', linkedTaskId: 'task-123' })

    expect(linked.container.querySelector('a')?.getAttribute('href')).toBe('/w/acme/pm/tasks/task-124')
    expect(linked.container.querySelector('[data-task-created-title]')?.textContent).toBe('Retry failed webhooks')
    expect(linked.container.querySelector('[data-task-via-agent]')?.textContent).toBe('via Ask Agent')
    expect(unlinked.container.querySelector('a')?.getAttribute('href')).toBe('/w/acme/pm/tasks/task-125')
    expect(unlinked.container.querySelector('[data-task-via-agent]')).toBeNull()
    linked.cleanup()
    unlinked.cleanup()
  })

  it.each([
    ['Sarah woke this conversation.', 'Sarah ended the snooze.'],
    ['Snooze ended.', 'Snooze ended.'],
  ])('renders snooze history for "%s"', (content, expected) => {
    const rendered = renderBubble({
      id: 'msg-unsnoozed',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      message_type: 'system',
      system_event_type: 'unsnoozed',
      is_internal: true,
      content,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    })
    expect(rendered.container.textContent).toContain(expected)
    rendered.cleanup()
  })

  it('uses canonical copy for historical AI escalation system events', () => {
    const message: SupportMessage = {
      id: 'msg-ai-escalated-legacy',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'agent',
      sender_display_name: 'Helpin AI',
      content: 'Let me connect you with a team member who can help.',
      message_type: 'system',
      system_event_type: 'ai_escalated',
      is_internal: true,
      created_at: '2026-06-12T09:00:00.000Z',
      updated_at: '2026-06-12T09:00:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.textContent).toContain('AI escalated to a human')
    expect(rendered.container.textContent).not.toContain('Let me connect you with a team member who can help.')
    rendered.cleanup()
  })

  it('renders a long billing link message with wrapping-safe anchors and link previews', () => {
    const message: SupportMessage = {
      id: 'msg-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'agent-1',
      sender_display_name: 'Daniyal Ali Sajid',
      content: `Hi Patrick,\n\nUse the secure link below:\n\n${LONG_PADDLE_URL}\n\nLet us know if you run into any issues!`,
      message_type: 'reply',
      is_internal: false,
      via_channel: 'widget',
      metadata: JSON.stringify({
        link_previews: [
          {
            url: LONG_PADDLE_URL,
            host: 'customer-portal.paddle.com',
            title: 'Customer Portal',
            description: 'Manage billing details and subscription settings.',
            image_url: 'https://customer-portal.paddle.com/preview.png',
          },
        ],
      }),
      created_at: '2026-04-13T06:40:07.886147Z',
      updated_at: '2026-04-13T06:42:09.73606Z',
    }

    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = new QueryClient()

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <TooltipProvider>
            <MessageBubble message={message} />
          </TooltipProvider>
        </QueryClientProvider>,
      )
    })

    expect(container.textContent).toContain('Customer Portal')
    expect(container.textContent).not.toContain('Manage billing details and subscription settings.')
    expect(container.querySelector('img[src="https://customer-portal.paddle.com/preview.png"]')).toBeNull()

    const bubble = container.querySelector('[data-slot="support-message-bubble"]')
    expect(bubble?.className).toContain('min-w-0')

    const rawLink = Array.from(container.querySelectorAll('a')).find((anchor) => anchor.getAttribute('href') === LONG_PADDLE_URL)
    expect(rawLink).toBeTruthy()
    expect(rawLink?.className).toContain('[overflow-wrap:anywhere]')

    act(() => {
      root.unmount()
    })
    container.remove()
    queryClient.clear()
  })

  it('preserves HTTP destinations without showing a warning for the protocol alone', () => {
    const message: SupportMessage = {
      id: 'msg-http', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'customer',
      content: 'Open [the page](http://example.com/path)', message_type: 'reply', is_internal: false,
      metadata: JSON.stringify({ link_previews: [{ url: 'http://example.com/path', host: 'example.com', title: 'Example' }] }),
      created_at: '2026-08-18T12:00:00Z', updated_at: '2026-08-18T12:00:00Z',
    }
    const rendered = renderBubble(message)

    try {
      expect(rendered.container.querySelector('[aria-label="HTTP link"]')).toBeNull()
      expect(rendered.container.textContent).not.toContain('HTTP link')
      expect(rendered.container.querySelector('[aria-label="Potentially harmful"]')).toBeNull()
      const links = rendered.container.querySelectorAll('a[href="http://example.com/path"]')
      expect(links).toHaveLength(2)
      for (const link of links) {
        expect(link.getAttribute('title')).toBe('http://example.com/path')
        expect(link.getAttribute('rel')).toBe('noopener noreferrer')
      }
    } finally {
      rendered.cleanup()
    }
  })

  it.each(['http', 'https'])('intercepts confirmed malicious %s links until risk is acknowledged', (protocol) => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null)
    const href = `${protocol}://bad.example/invoice`
    const message: SupportMessage = {
      id: 'msg-malicious', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'customer',
      content: `Open [the invoice](${href})`, message_type: 'reply', is_internal: false,
      metadata: JSON.stringify({
        link_previews: [{ url: href, host: 'bad.example', title: 'Invoice' }],
        link_security: [{
          url: href, status: 'malicious', threat_types: ['SOCIAL_ENGINEERING'],
          checked_at: '2026-08-18T12:00:00Z', expires_at: '2099-08-18T12:30:00Z',
        }],
      }),
      created_at: '2026-08-18T12:00:00Z', updated_at: '2026-08-18T12:00:00Z',
    }
    const rendered = renderBubble(message)
    const link = rendered.container.querySelector(`a[href="${href}"]`) as HTMLAnchorElement
    expect(link.querySelector('[aria-label="Potentially harmful"]')).not.toBeNull()
    expect(rendered.container.querySelectorAll(`a[href="${href}"]`)[1].textContent).toContain('Potentially harmful')

    act(() => link.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })))
    expect(document.body.textContent).toContain('Potentially harmful link')
    expect(document.body.textContent).toContain('Phishing or deceptive site')
    const continueButton = findButtonByText(document.body, 'Open link') as HTMLButtonElement
    expect(continueButton.disabled).toBe(true)

    const checkbox = document.body.querySelector('[data-slot="checkbox"]') as HTMLElement
    act(() => checkbox.click())
    expect(continueButton.disabled).toBe(false)
    act(() => continueButton.click())
    expect(open).toHaveBeenCalledWith(href, '_blank', 'noopener,noreferrer')

    open.mockRestore()
    rendered.cleanup()
  })

  it('constrains email iframe content to the message bubble width', () => {
    const message: SupportMessage = {
      id: 'msg-email-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Customer',
      content: 'Email body',
      html_body: '<div style="white-space: nowrap">Hello from a long email body that should not push into the details sidebar.</div>',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:18:09.000Z',
    }

    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = new QueryClient()

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <TooltipProvider>
            <MessageBubble message={message} />
          </TooltipProvider>
        </QueryClientProvider>,
      )
    })

    const bubble = container.querySelector('[data-slot="support-message-bubble"]')
    expect(bubble?.className).toContain('w-[min(92%,64rem)]')
    expect(bubble?.className).toContain('max-w-[calc(100%-4.5rem)]')

    const iframe = container.querySelector('iframe[title="Email body"]') as HTMLIFrameElement | null
    expect(iframe).toBeTruthy()
    expect(iframe?.style.maxWidth).toBe('100%')
    expect(iframe?.style.minWidth).toBe('0px')
    expect(iframe?.style.minWidth).not.toBe('602px')
    expect(iframe?.getAttribute('srcdoc')).toContain('overflow-wrap: anywhere !important')

    act(() => {
      root.unmount()
    })
    container.remove()
    queryClient.clear()
  })

  it('uses the backend visible email projection instead of full fallback content', () => {
    const message: SupportMessage = {
      id: 'msg-email-projection-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Customer',
      content: 'Fresh reply\n\nOn Tuesday someone wrote:\nOld quoted body',
      email_visible_text: 'Fresh reply',
      email_quoted_text: 'On Tuesday someone wrote:\nOld quoted body',
      email_has_quoted_content: true,
      email_projection_confidence: 'high',
      email_projection_version: 1,
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:18:09.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.textContent).toContain('Fresh reply')
    expect(rendered.container.textContent).not.toContain('Old quoted body')
    rendered.cleanup()
  })

  it('defaults rich quoted email HTML to collapsed even with attribution metadata', () => {
    const message: SupportMessage = {
      id: 'msg-email-projection-2',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Jane Customer',
      content: 'Fresh reply',
      html_body: '<p>Fresh reply</p><div data-helpin-quote="true">Old quoted body</div>',
      email_visible_text: 'Fresh reply',
      email_quoted_text: 'Old quoted body',
      email_has_quoted_content: true,
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      metadata: JSON.stringify({
        forwarded_by_email: 'founder@company.com',
        original_sender_email: 'jane@customer.example',
      }),
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:18:09.000Z',
    }

    const rendered = renderBubble(message)
    const iframe = rendered.container.querySelector('iframe[title="Email body"]')
    expect(iframe?.getAttribute('data-collapsed-by-default')).toBe('true')
    rendered.cleanup()
  })

  it('renders compact forwarded attribution in the email badge', () => {
    const message: SupportMessage = {
      id: 'msg-forwarded-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Jane Customer',
      content: 'I need help with my invoice.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      metadata: JSON.stringify({
        forwarded_by_email: 'founder@company.com',
        forwarded_by_name: 'Founder',
        original_sender_email: 'jane@customer.example',
        original_sender_name: 'Jane Customer',
        sender_attribution_confidence_level: 'high',
      }),
      created_at: '2026-06-02T10:14:00.000Z',
      updated_at: '2026-06-02T10:14:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.textContent).toContain('Forwarded by Founder')
    expect(rendered.container.textContent).not.toContain('View details')
    expect(rendered.container.textContent).not.toContain('Received via email')
    expect(rendered.container.textContent).not.toContain('originally from')
    expect(rendered.container.textContent).not.toContain('jane@customer.example')
    expect(findButtonByText(rendered.container, 'Forwarded by Founder')).toBeTruthy()
    rendered.cleanup()
  })

  it('shows from email in the inbound email badge when present', () => {
    const message: SupportMessage = {
      id: 'msg-reply-to-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Taylor Visitor',
      content: 'Can someone contact me?',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      email_from: 'Acme Contact Form <website@acme.com>',
      email_reply_to: 'Taylor Visitor <taylor.visitor@example.com>',
      created_at: '2026-06-02T10:14:00.000Z',
      updated_at: '2026-06-02T10:14:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.textContent).toContain('Received by email from website@acme.com')
    expect(rendered.container.textContent).not.toContain('Received by email from taylor.visitor@example.com')
    expect(rendered.container.textContent).not.toContain('Received via email')
    expect(findButtonByText(rendered.container, 'Received by email from website@acme.com')).toBeTruthy()
    rendered.cleanup()
  })

  it('shows a generic inbound email badge when from and reply-to match', () => {
    const message: SupportMessage = {
      id: 'msg-reply-to-same-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Taylor Visitor',
      content: 'Following up here.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      email_from: 'Taylor Visitor <taylor.visitor@example.com>',
      email_reply_to: 'taylor.visitor@example.com',
      created_at: '2026-06-02T10:14:00.000Z',
      updated_at: '2026-06-02T10:14:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.textContent).toContain('Received by email')
    expect(rendered.container.textContent).not.toContain('Received by email from taylor.visitor@example.com')
    expect(findButtonByText(rendered.container, 'Received by email')).toBeTruthy()
    rendered.cleanup()
  })

  it('shows a generic inbound email badge when from matches the conversation customer email', () => {
    const message: SupportMessage = {
      id: 'msg-customer-email-same-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Taylor Visitor',
      content: 'Following up here.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      email_from: 'Taylor Visitor <taylor.visitor@example.com>',
      email_reply_to: 'support-thread+123@example.com',
      created_at: '2026-06-02T10:14:00.000Z',
      updated_at: '2026-06-02T10:14:00.000Z',
    }

    const rendered = renderBubble(message, undefined, { customerEmail: 'taylor.visitor@example.com' })
    expect(rendered.container.textContent).toContain('Received by email')
    expect(rendered.container.textContent).not.toContain('Received by email from taylor.visitor@example.com')
    expect(findButtonByText(rendered.container, 'Received by email')).toBeTruthy()
    rendered.cleanup()
  })

  it('shows the forwarded customer body when the email has no note above the forwarded header', () => {
    const message: SupportMessage = {
      id: 'msg-forwarded-empty-note-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Jason Smith',
      content: `---------- Forwarded message ---------
From: Jason Smith <jason@the-web-dev.com>
Date: Sun, May 31, 2026 at 2:38 PM
Subject: Data Export
To: Waqar from Usermaven <waqar@usermaven.com>

Can I export my data?`,
      html_body: '<div data-helpin-quote="true">Can I export my data?</div>',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      metadata: JSON.stringify({
        forwarded_by_email: 'waqar@usermaven.com',
        forwarded_by_name: 'Waqar Azeem',
        original_sender_email: 'jason@the-web-dev.com',
        original_sender_name: 'Jason Smith',
        sender_attribution_confidence_level: 'high',
      }),
      created_at: '2026-06-02T14:40:00.000Z',
      updated_at: '2026-06-02T14:40:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(rendered.container.textContent).toContain('Can I export my data?')
    expect(rendered.container.textContent).not.toContain('Forwarded message')
    expect(rendered.container.textContent).not.toContain('From: Jason Smith')
    expect(rendered.container.textContent).toContain('Forwarded by Waqar Azeem')
    rendered.cleanup()
  })

  it('renders outbound fallback email delivery receipt states', () => {
    const message: SupportMessage = {
      id: 'msg-email-status-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'agent-1',
      sender_display_name: 'Agent',
      content: 'Following up here.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'email',
      email_notified_at: '2026-04-24T12:20:00.000Z',
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:20:00.000Z',
    }

    const sent = renderBubble(message, 'sent_email')
    expect(deliveryLabel(sent.container)).toContain('Email sent')
    expect(sent.container.textContent).not.toContain('View details')
    expect(sent.container.querySelectorAll('[data-slot="message-delivery-status"]')).toHaveLength(1)
    expect(sent.container.textContent).not.toContain('Sent via email')
    expect(deliveryButton(sent.container)?.getAttribute('data-delivery-state')).toBe('sent')
    sent.cleanup()

    const sending = renderBubble({ ...message, id: 'msg-email-status-sending', email_notified_at: undefined }, 'sending_email')
    expect(deliveryLabel(sending.container)).toContain('Email sending')
    expect(sending.container.textContent).not.toContain('Delivered')
    sending.cleanup()

    const delivered = renderBubble({ ...message, id: 'msg-email-status-delivered', email_delivery_status: 'delivered' }, 'delivered_email')
    expect(deliveryLabel(delivered.container)).toContain('Email delivered')
    delivered.cleanup()

    const read = renderBubble({ ...message, id: 'msg-email-status-2', email_read_at: '2026-04-24T12:22:00.000Z' }, 'read_email')
    expect(deliveryLabel(read.container)).toContain('Email opened')
    read.cleanup()
  })

  it('opens the original email from message info for an emailed chat reply', () => {
    const message: SupportMessage = {
      id: 'msg-email-info-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'agent-1',
      sender_display_name: 'Agent',
      content: 'Following up here.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'widget',
      email_delivery_status: 'delivered',
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:20:00.000Z',
    }

    const rendered = renderBubble(message, 'delivered_email')
    rendered.queryClient.setQueryData(['support', 'ws-1', 'conversations', 'conv-1', 'messages', message.id, 'info'], {
      id: message.id, sent_at: message.created_at, sender: { name: 'Agent', type: 'user' },
      from: 'support@example.com', origin: 'email', type: 'text', email_direction: 'outbound',
      email_delivery_status_label: 'Delivered via email',
    })
    rendered.queryClient.setQueryData(['support', 'ws-1', 'messages', message.id, 'email'], {
      id: 'email-log', message_id: message.id, direction: 'outbound', subject: 'Original email subject',
      from_email: 'support@example.com', to_email: 'customer@example.com', stripped_text: message.content,
      created_at: message.created_at,
    })
    const marker = deliveryButton(rendered.container)
    expect(marker).toBeTruthy()

    act(() => {
      marker?.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    })

    expect(document.body.textContent).toContain('Message info')
    const viewEmail = findButtonByText(document.body, 'View original email')
    expect(viewEmail).toBeTruthy()
    act(() => viewEmail!.click())
    expect(document.body.textContent).toContain('Original email subject')
    expect(document.body.textContent).toContain('customer@example.com')
    expect(document.body.textContent).not.toContain('Message info')
    rendered.cleanup()
  })

  it('labels copied teammate email replies as sent outside Helpin', () => {
    const message: SupportMessage = {
      id: 'msg-external-email-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'agent-1',
      sender_display_name: 'Agent',
      content: 'Sent directly from Gmail.',
      message_type: 'reply',
      is_internal: false,
      metadata: '{"external_email_reply":true,"external_email_capture":"support_email_copy"}',
      via_channel: 'email',
      created_at: '2026-09-03T07:35:00.000Z',
      updated_at: '2026-09-03T07:35:00.000Z',
    }

    const rendered = renderBubble(message)
    expect(deliveryLabel(rendered.container)).toContain('Email sent outside Helpin')
    expect(deliveryButton(rendered.container)?.getAttribute('data-delivery-state')).toBe('external')
    expect(rendered.container.textContent).not.toContain('Sent via email')
    expect(rendered.container.textContent).not.toContain('Delivered')
    expect(rendered.container.textContent).not.toContain('Read via email')
    rendered.cleanup()
  })

  it('does not keep showing delivered email from an expired undo window', () => {
    const message: SupportMessage = {
      id: 'msg-expired-cancellable-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'viewer-1',
      sender_display_name: 'Viewer',
      content: 'Earlier email reply.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'widget',
      cancellable_until: '2026-04-24T12:20:00.000Z',
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:20:00.000Z',
    }

    const expired = renderBubble(message)
    expect(expired.container.textContent).not.toContain('Delivered to email')
    expect(expired.container.textContent).not.toContain('Undo')
    expired.cleanup()

    const active = renderBubble({ ...message, id: 'msg-active-cancellable-1', cancellable_until: '2099-04-24T12:20:00.000Z' })
    expect(deliveryLabel(active.container)).toContain('Email queued')
    expect(active.container.textContent).toContain('Undo')
    expect(active.container.textContent).not.toContain('Delivered to email')
    active.cleanup()
  })

  const explicitReply: SupportMessage = {
    id: 'explicit-reply', workspace_id: 'ws-1', conversation_id: 'conv-1',
    sender_type: 'user', sender_user_id: 'another-teammate', content: 'Your update.',
    message_type: 'reply', is_internal: false, via_channel: 'email',
    metadata: JSON.stringify({ delivery_mode: 'email_only' }),
    created_at: '2026-09-03T07:35:00.000Z', updated_at: '2026-09-03T07:35:00.000Z',
  }

  it('keeps email-only queued status available to another teammate on older replies', () => {
    const rendered = renderBubble({ ...explicitReply, email_delivery_status: 'queued', cancellable_until: '2099-04-24T12:20:00.000Z' })
    expect(deliveryLabel(rendered.container)).toContain('Email queued')
    expect(rendered.container.textContent).not.toContain('Sent via email')
    expect(rendered.container.textContent).not.toContain('Undo')
    rendered.cleanup()
  })

  it.each([
    [{}, 'Status unavailable'],
    [{ email_notified_at: '2026-09-03T07:36:00.000Z' }, 'Sent'],
    [{ email_delivery_status: 'delivered' }, 'Delivered'],
    [{ email_delivery_status: 'opened' }, 'Opened'],
    [{ email_delivery_status: 'failed', email_delivery_error: 'Provider unavailable' }, 'Failed'],
  ])('shows truthful email-only delivery state and ignores chat receipts (%j)', (fields, label) => {
    const rendered = renderBubble({ ...explicitReply, ...fields }, 'read', { source: 'widget' })
    expect(deliveryLabel(rendered.container)).toContain(`Email ${label.toLowerCase()}`)
    expect(rendered.container.textContent).not.toContain('Read in chat')
    expect(rendered.container.textContent).not.toContain('Sent via email')
    rendered.cleanup()
  })

  it('shows chat delivery alongside email failure instead of hiding the successful channel', () => {
    const rendered = renderBubble({
      ...explicitReply, metadata: JSON.stringify({ delivery_mode: 'chat_and_email' }),
      email_delivery_status: 'bounced', email_delivery_error: 'Mailbox unavailable',
    }, 'read', { source: 'widget' })
    expect(deliveryLabel(rendered.container)).toContain('Chat seen')
    expect(deliveryLabel(rendered.container)).toContain('Email failed')
    expect(deliveryButton(rendered.container)?.getAttribute('data-delivery-state')).toBe('read')
    expect(rendered.container.querySelector('[data-channel="email"][data-failed="true"]')).not.toBeNull()
    expect(deliveryLabel(rendered.container)).toContain('Mailbox unavailable')
    expect(rendered.container.textContent).not.toContain('Mailbox unavailable')
    rendered.cleanup()
  })

  it('keeps chat-only status on replies without a latest-message receipt', () => {
    const rendered = renderBubble({ ...explicitReply, via_channel: 'widget', metadata: JSON.stringify({ delivery_mode: 'chat_only' }) })
    expect(deliveryLabel(rendered.container)).toContain('Chat sent')
    expect(rendered.container.textContent).not.toContain('Email only')
    rendered.cleanup()
  })

  it('retains per-channel details with one seen indicator on older replies', () => {
    const rendered = renderBubble({
      ...explicitReply, metadata: JSON.stringify({ delivery_mode: 'chat_and_email' }),
      email_delivery_status: 'sent',
    }, undefined, { source: 'widget', contactLastSeenAt: '2026-09-03T07:36:00.000Z' })
    expect(deliveryLabel(rendered.container)).toContain('Chat seen')
    expect(deliveryLabel(rendered.container)).toContain('Email sent')
    expect(deliveryButton(rendered.container)?.getAttribute('data-delivery-state')).toBe('read')
    rendered.cleanup()
  })

  it.each([
    ['queued', 'Queued'], ['failed', 'Failed'], ['blocked', 'Not sent'],
  ])('shows persisted email %s outcomes to teammates after the Undo deadline', (status, label) => {
    const rendered = renderBubble({
      ...explicitReply,
      cancellable_until: '2026-04-24T12:20:00.000Z',
      metadata: JSON.stringify({ delivery_mode: 'email_only', email_delivery_status: status, email_delivery_error: status === 'blocked' ? 'Customer unsubscribed' : undefined }),
    })
    expect(deliveryLabel(rendered.container)).toContain(`Email ${label.toLowerCase()}`)
    if (status === 'blocked') expect(deliveryLabel(rendered.container)).toContain('Customer unsubscribed')
    expect(rendered.container.textContent).not.toContain('Undo')
    rendered.cleanup()
  })

  it('uses provider delivery tracking over earlier queued metadata', () => {
    const rendered = renderBubble({
      ...explicitReply, email_delivery_status: 'delivered',
      metadata: JSON.stringify({ delivery_mode: 'email_only', email_delivery_status: 'queued' }),
    })
    expect(deliveryLabel(rendered.container)).toContain('Email delivered')
    expect(rendered.container.textContent).not.toContain('Queued')
    rendered.cleanup()
  })

  it.each([
    ['sent', undefined, 'sent'],
    ['delivered', undefined, 'delivered'],
    ['opened', undefined, 'read'],
    ['queued', '2026-09-03T07:36:00Z', 'read'],
    ['delivered', '2026-09-03T07:36:00Z', 'read'],
  ] as const)('shows independent email and chat receipts, email first (%s, %s)', (emailStatus, seen, expected) => {
    const rendered = renderBubble({
      ...explicitReply, metadata: JSON.stringify({ delivery_mode: 'chat_and_email' }),
      email_delivery_status: emailStatus,
    }, undefined, { source: 'widget', contactLastSeenAt: seen })
    try {
      const button = deliveryButton(rendered.container)
      expect(button?.getAttribute('data-delivery-state')).toBe(expected)
      expect(button?.querySelectorAll('[data-channel]')).toHaveLength(2)
      expect(button?.textContent).toBe('')
      expect(button?.querySelectorAll('[data-slot="delivery-receipt"]')).toHaveLength(2)
      expect(button?.querySelector('[data-channel]')?.getAttribute('data-channel')).toBe('email')
    } finally { rendered.cleanup() }
  })

  it('does not claim chat delivery without confirmation', () => {
    const rendered = renderBubble({ ...explicitReply, via_channel: 'widget', metadata: undefined }, 'sent', { source: 'widget' })
    try {
      expect(deliveryButton(rendered.container)?.getAttribute('data-delivery-state')).toBe('sent')
      expect(deliveryLabel(rendered.container)).not.toContain('delivered')
    } finally { rendered.cleanup() }
  })

  it('does not add an email channel to an unconfirmed chat send', () => {
    const rendered = renderBubble({ ...explicitReply, id: 'optimistic-chat', via_channel: 'widget', metadata: undefined }, undefined, { source: 'widget' })
    try {
      expect(deliveryButton(rendered.container)?.getAttribute('data-delivery-state')).toBe('sending')
      expect(deliveryButton(rendered.container)?.querySelector('[data-channel="email"]')).toBeNull()
    } finally { rendered.cleanup() }
  })

  it('does not mark an optimistic reply as seen', () => {
    const rendered = renderBubble({ ...explicitReply, id: 'optimistic-reply', metadata: JSON.stringify({ delivery_mode: 'chat_and_email' }) }, 'read', { source: 'widget', contactLastSeenAt: '2099-01-01T00:00:00Z' })
    try { expect(deliveryButton(rendered.container)?.getAttribute('data-delivery-state')).toBe('sending') }
    finally { rendered.cleanup() }
  })

  it.each(['customer', 'note'] as const)('does not show outgoing receipts for %s messages', (kind) => {
    const rendered = renderBubble({ ...explicitReply, sender_type: kind === 'customer' ? 'customer' : 'user', is_internal: kind === 'note', message_type: kind === 'note' ? 'note' : 'reply', email_delivery_status: 'opened' }, 'read_email')
    try { expect(deliveryButton(rendered.container)).toBeNull() }
    finally { rendered.cleanup() }
  })

  it('keeps AI confidence and sources alongside explicit delivery status', () => {
    const rendered = renderBubble({ ...explicitReply, sender_type: 'ai', email_delivery_status: 'sent', metadata: JSON.stringify({ delivery_mode: 'email_only', ai_auto_reply: true, ai_confidence: 0.87, ai_sources: [{ docId: 'doc', title: 'Help article' }] }) })
    try {
      expect(deliveryLabel(rendered.container)).toContain('Email sent')
      expect(rendered.container.textContent).toContain('87% confident')
      act(() => findButtonByText(rendered.container, '1 source')?.click())
      expect(document.body.textContent).toContain('Help article')
    } finally { rendered.cleanup() }
  })

  it('exposes per-channel details on keyboard focus', () => {
    const rendered = renderBubble({ ...explicitReply, email_delivery_status: 'failed', email_delivery_error: 'Mailbox unavailable' })
    try {
      act(() => deliveryButton(rendered.container)?.focus())
      expect(document.querySelector('[role="tooltip"]')?.textContent).toContain('Email failed · Mailbox unavailable')
    } finally { rendered.cleanup() }
  })

  it('keeps Retry and Send original actionable after translation failure', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {}, error: null })
    const rendered = renderBubble({ ...explicitReply, pending_send: 'failed', pending_send_id: 'send', pending_failure: 'translation' })
    try {
      expect(deliveryButton(rendered.container)).toBeNull()
      expect(rendered.container.textContent).toContain('Not sent')
      await act(async () => findButtonByText(rendered.container, 'Retry')?.click())
      expect(post).toHaveBeenCalledWith(expect.stringContaining('/translation/sends/send'), { action: 'retry' })
      await act(async () => findButtonByText(rendered.container, 'Send original')?.click())
      expect(post).toHaveBeenCalledWith(expect.stringContaining('/translation/sends/send'), { action: 'original' })
    } finally { rendered.cleanup(); post.mockRestore() }
  })

  it('shows a code check note for support with engineering detail folded away', async () => {
    const restored = vi.fn()
    window.addEventListener('support:restore-draft', restored)
    const rendered = renderBubble({
      id: 'code-check', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'agent',
      sender_display_name: 'Code check', message_type: 'note', is_internal: true,
      content: "## What's happening\n\nThe post was saved as a draft.\n\n## Suggested reply\n\nOpen the post and click Schedule.\n\n## For engineering\n\nApprovalBuilder skips drafts.",
      metadata: JSON.stringify({ investigation_id: 'job', report_format: 'support_v1', suggested_reply: 'Open the post and click Schedule.' }),
      created_at: '2026-10-23T22:43:30Z', updated_at: '2026-10-23T22:43:30Z',
    })
    try {
      const details = rendered.container.querySelector('[data-support-code-check-actions] details')
      expect(details?.open).toBe(false)
      expect(details?.querySelector('summary')?.textContent).toBe('Engineering details')
      expect(details?.textContent).toContain('ApprovalBuilder skips drafts.')
      expect(rendered.container.textContent?.match(/ApprovalBuilder skips drafts/g)).toHaveLength(1)
      expect(rendered.container.textContent).toContain('The post was saved as a draft.')
      await act(async () => findButtonByText(rendered.container, 'Use suggested reply')?.click())
      expect(restored.mock.calls[0][0].detail).toMatchObject({ conversationId: 'conv-1', markdown: 'Open the post and click Schedule.' })
    } finally {
      rendered.cleanup(); window.removeEventListener('support:restore-draft', restored)
    }
  })

  it('hides the suggested reply action in read-only views', () => {
    const rendered = renderBubble({
      id: 'code-check', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'agent',
      sender_display_name: 'Code check', message_type: 'note', is_internal: true, content: "## What's happening\n\nSummary.",
      metadata: JSON.stringify({ report_format: 'support_v1', suggested_reply: 'Reply' }),
      created_at: '2026-10-23T22:43:30Z', updated_at: '2026-10-23T22:43:30Z',
    }, undefined, { readOnly: true })
    try {
      expect(findButtonByText(rendered.container, 'Use suggested reply')).toBeNull()
    } finally { rendered.cleanup() }
  })

  it('renders a Reply draft badge and one-click composer action for saved MCP reply drafts', async () => {
    const restored = vi.fn()
    window.addEventListener('support:restore-draft', restored)
    const rendered = renderBubble({
      id: 'reply-draft', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'user',
      sender_display_name: 'Alex', message_type: 'reply', is_internal: true,
      content: 'Checked billing logs.\n\n---\n\n**Suggested reply draft:**\n\nWe refunded the duplicate charge.',
      metadata: JSON.stringify({ reply_draft: true, suggested_reply: 'We refunded the duplicate charge.' }),
      created_at: '2026-10-23T22:43:30Z', updated_at: '2026-10-23T22:43:30Z',
    })
    try {
      expect(rendered.container.textContent).toContain('Reply draft')
      await act(async () => findButtonByText(rendered.container, 'Use suggested reply')?.click())
      expect(restored.mock.calls[0][0].detail).toMatchObject({ conversationId: 'conv-1', markdown: 'We refunded the duplicate charge.' })
    } finally {
      rendered.cleanup(); window.removeEventListener('support:restore-draft', restored)
    }
  })

  it('keeps Undo restoring the draft with delivery mode and subject', async () => {
    const remove = vi.spyOn(supportService, 'deleteConversationMessage').mockResolvedValue({ data: { markdown: 'Restored reply' }, error: null } as Awaited<ReturnType<typeof supportService.deleteConversationMessage>>)
    const restored = vi.fn()
    window.addEventListener('support:restore-draft', restored)
    const rendered = renderBubble({ ...explicitReply, sender_user_id: 'viewer-1', cancellable_until: '2099-01-01T00:00:00Z', metadata: JSON.stringify({ delivery_mode: 'email_only', email_subject: 'A follow-up' }) })
    try {
      await act(async () => findButtonByText(rendered.container, 'Undo')?.click())
      expect(remove).toHaveBeenCalledWith('ws-1', 'conv-1', 'explicit-reply', true)
      expect(restored.mock.calls[0][0].detail).toMatchObject({ markdown: 'Restored reply', deliveryMode: 'email_only', emailSubject: 'A follow-up' })
    } finally {
      rendered.cleanup(); remove.mockRestore(); window.removeEventListener('support:restore-draft', restored)
    }
  })

  it('keeps text and image attachments together in the bubble with message actions', () => {
    const message: SupportMessage = {
      id: 'msg-with-image-attachment',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      sender_display_name: 'Customer',
      content: 'Please check this screenshot.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'widget',
      attachments: [
        {
          id: 'att-image-1',
          file_key: 'support/att-image-1',
          file_name: 'screenshot.png',
          file_type: 'image/png',
          file_size: 2048,
          url: 'https://cdn.example.com/screenshot.png',
        },
      ],
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:18:09.000Z',
    }

    const { container, cleanup } = renderBubble(message)
    const bubbleFrame = container.querySelector('[data-slot="support-message-bubble-frame"]')
    const actions = container.querySelector('[aria-label="Message actions"]')
    const attachment = container.querySelector('img[alt="screenshot.png"]')

    expect(bubbleFrame).toBeTruthy()
    expect(bubbleFrame?.className).toContain('relative')
    expect(actions).toBeTruthy()
    expect(attachment).toBeTruthy()
    expect(bubbleFrame?.contains(actions)).toBe(true)
    expect(bubbleFrame?.contains(attachment)).toBe(true)

    cleanup()
  })

  it('defers support image downloads until the thumbnail is near the viewport', () => {
    let intersect: IntersectionObserverCallback | undefined
    const originalIntersectionObserver = globalThis.IntersectionObserver
    globalThis.IntersectionObserver = class IntersectionObserver {
      readonly root = null
      readonly rootMargin = '240px'
      readonly thresholds = [0]
      constructor(callback: IntersectionObserverCallback) {
        intersect = callback
      }
      disconnect() {}
      observe() {}
      takeRecords() { return [] }
      unobserve() {}
    }

    const message: SupportMessage = {
      id: 'msg-deferred-image',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'customer',
      content: '',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'widget',
      attachments: [{
        id: 'att-deferred-image',
        file_key: 'support/att-deferred-image',
        file_name: 'large-photo.png',
        file_type: 'image/png',
        file_size: 8_000_000,
        url: 'https://cdn.example.com/large-photo.png',
      }],
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:18:09.000Z',
    }

    const rendered = renderBubble(message)
    const image = rendered.container.querySelector('img[alt="large-photo.png"]') as HTMLImageElement
    expect(image.getAttribute('src')).toBeNull()
    expect(image.getAttribute('decoding')).toBe('async')
    expect(image.getAttribute('fetchpriority')).toBe('low')

    act(() => {
      intersect?.([{ isIntersecting: true, target: image } as IntersectionObserverEntry], {} as IntersectionObserver)
    })
    expect(image.getAttribute('src')).toBe('https://cdn.example.com/large-photo.png')

    rendered.cleanup()
    globalThis.IntersectionObserver = originalIntersectionObserver
  })

  it('renders internal note images as thumbnails with hover preview and image navigation', () => {
    const message: SupportMessage = {
      id: 'msg-note-attachments-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'viewer-1',
      sender_display_name: 'Viewer',
      content: '',
      message_type: 'note',
      is_internal: true,
      via_channel: 'widget',
      attachments: [
        {
          id: 'att-image-1',
          file_key: 'support/att-image-1',
          file_name: 'screenshot.png',
          file_type: 'image/png',
          file_size: 2048,
          url: 'https://cdn.example.com/screenshot.png',
        },
        {
          id: 'att-image-2',
          file_key: 'support/att-image-2',
          file_name: 'receipt.png',
          file_type: 'image/png',
          file_size: 3072,
          url: 'https://cdn.example.com/receipt.png',
        },
        {
          id: 'att-file-1',
          file_key: 'support/att-file-1',
          file_name: 'diagnostics.pdf',
          file_type: 'application/pdf',
          file_size: 4096,
          url: 'https://cdn.example.com/diagnostics.pdf',
        },
      ],
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:18:09.000Z',
    }

    const { container, cleanup } = renderBubble(message)

    const noteCard = container.querySelector('[data-support-internal-note]')
    expect(noteCard).toBeTruthy()

    const fileLink = container.querySelector('a[href="https://cdn.example.com/diagnostics.pdf"]')
    expect(fileLink?.textContent).toContain('diagnostics.pdf')
    expect(fileLink?.className).toContain('border-amber-200')

    const image = container.querySelector('img[alt="screenshot.png"]') as HTMLImageElement | null
    expect(image).toBeTruthy()
    expect(image?.getAttribute('src')).toBe('https://cdn.example.com/screenshot.png')
    expect(image?.className).toContain('h-full')
    expect(image?.className).toContain('w-full')
    expect(image?.closest('button')?.className).toContain('h-16')

    act(() => {
      image?.closest('button')?.dispatchEvent(new MouseEvent('mouseover', { bubbles: true }))
    })

    const hoverPreview = container.querySelector('[data-testid="support-attachment-hover-preview"] img') as HTMLImageElement | null
    expect(hoverPreview?.getAttribute('src')).toBe('https://cdn.example.com/screenshot.png')
    expect(container.textContent).toContain('1 / 2')

    const hoverPreviewBridge = container.querySelector('[data-testid="support-attachment-hover-preview"]')
    expect(hoverPreviewBridge?.className).toContain('pb-2')
    expect(hoverPreviewBridge?.className).not.toContain('mb-2')

    const hoverNext = container.querySelector('button[aria-label="Next image attachment"]')
    act(() => {
      hoverNext?.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    })
    const nextHoverPreview = container.querySelector('[data-testid="support-attachment-hover-preview"] img') as HTMLImageElement | null
    expect(nextHoverPreview?.getAttribute('src')).toBe('https://cdn.example.com/receipt.png')

    act(() => {
      image?.closest('button')?.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    })

    const preview = document.body.querySelector('[data-testid="support-attachment-lightbox"] img') as HTMLImageElement | null
    expect(preview).toBeTruthy()
    expect(preview?.getAttribute('src')).toBe('https://cdn.example.com/screenshot.png')
    expect(document.body.textContent).toContain('screenshot.png')

    const lightboxNext = document.body.querySelector('[data-testid="support-attachment-lightbox"] button[aria-label="Next attachment"]')
    act(() => {
      lightboxNext?.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    })
    const nextPreview = document.body.querySelector('[data-testid="support-attachment-lightbox"] img') as HTMLImageElement | null
    expect(nextPreview?.getAttribute('src')).toBe('https://cdn.example.com/receipt.png')

    cleanup()
  })

  it('constrains markdown images in internal notes', () => {
    const message: SupportMessage = {
      id: 'msg-note-markdown-image-1',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'viewer-1',
      sender_display_name: 'Viewer',
      content: 'Here is the screenshot:\n\n![Inline screenshot](https://cdn.example.com/inline.png)',
      message_type: 'note',
      is_internal: true,
      via_channel: 'widget',
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:18:09.000Z',
    }

    const { container, cleanup } = renderBubble(message)

    const image = container.querySelector('img[alt="Inline screenshot"]') as HTMLImageElement | null
    expect(image).toBeTruthy()
    expect(image?.getAttribute('loading')).toBe('lazy')
    expect(image?.className).toContain('max-h-60')
    expect(image?.className).toContain('max-w-full')

    cleanup()
  })

  it('renders outbound fallback email failure states ahead of read receipts', () => {
    const message: SupportMessage = {
      id: 'msg-email-status-3',
      workspace_id: 'ws-1',
      conversation_id: 'conv-1',
      sender_type: 'user',
      sender_user_id: 'agent-1',
      sender_display_name: 'Agent',
      content: 'Following up here.',
      message_type: 'reply',
      is_internal: false,
      via_channel: 'widget',
      email_notified_at: '2026-04-24T12:20:00.000Z',
      created_at: '2026-04-24T12:18:09.000Z',
      updated_at: '2026-04-24T12:20:00.000Z',
    }

    const bounced = renderBubble({
      ...message,
      email_delivery_status: 'bounced',
      email_delivery_error: 'Mailbox unavailable',
    }, 'read_email')
    expect(deliveryLabel(bounced.container)).toContain('Email failed · Mailbox unavailable')
    expect(deliveryButton(bounced.container)?.getAttribute('data-delivery-state')).not.toBe('read')
    expect(bounced.container.textContent).not.toContain('Read via email')
    bounced.cleanup()

    const spam = renderBubble({
      ...message,
      id: 'msg-email-status-4',
      email_delivery_status: 'spam_complaint',
      email_delivery_error: 'Marked by recipient',
    }, 'delivered_email')
    expect(deliveryLabel(spam.container)).toContain('Email marked as spam · Marked by recipient')
    expect(spam.container.textContent).not.toContain('Delivered via email')
    spam.cleanup()
  })
})

it.each([false, true])('attributes participant mail and preserves team-only privacy (%s)', (unknown) => {
  const message: SupportMessage = {
    id: 'participant-email', workspace_id: 'ws-1', conversation_id: 'conv-1',
    sender_type: 'customer', sender_display_name: 'Colleague', content: 'My reply',
    message_type: 'reply', is_internal: unknown, via_channel: 'email',
    email_from: 'colleague@example.com', email_to: 'support@example.com', email_cc: ['customer@example.com'],
    metadata: JSON.stringify({ email_sender: 'colleague@example.com', email_participant_sender: true, email_unknown_sender: unknown }),
    created_at: '2026-09-21T09:00:00Z', updated_at: '2026-09-21T09:00:00Z',
  }
  const rendered = renderBubble(message, undefined, { customerEmail: 'customer@example.com', fallbackAvatarUrl: 'https://example.com/customer-avatar.png' })
  try {
    expect(rendered.container.querySelector('img[src="https://example.com/customer-avatar.png"]')).toBeNull()
    if (unknown) expect(rendered.container.textContent).toContain('Team only')
    expect(rendered.container.querySelector('details')).toBeNull()
    expect(rendered.container.textContent).not.toContain('To: support@example.com')
    if (!unknown) expect(rendered.container.textContent).not.toContain('Colleague')
  } finally { rendered.cleanup() }
})

it.each(['tag_added', 'tag_removed', 'ai_escalated', 'resolved'] as const)('uses the Ask Agent avatar for AI %s activity', (system_event_type) => {
 const rendered = renderBubble({
  id: 'ai-event', workspace_id: 'ws-1', conversation_id: 'conv-1',
  sender_type: 'ai', sender_display_name: 'Helpin AI', message_type: 'system',
  system_event_type, content: 'Helpin AI added tag waiting on customer.', is_internal: true,
  created_at: '2026-09-29T10:00:00Z', updated_at: '2026-09-29T10:00:00Z',
 });
 try { expect(rendered.container.querySelector('[data-support-system-callout] .ask-agent-avatar')).not.toBeNull(); }
 finally { rendered.cleanup(); }
});

it.each(['waiting_marked', 'waiting_stopped'] as const)('emphasizes only the reason for %s', (system_event_type) => {
  const stopped = system_event_type === 'waiting_stopped'
  const content = `Alex Morgan ${stopped ? 'stopped' : 'marked'} ‘Waiting on team’.`
  const rendered = renderBubble({
    id: 'wait', workspace_id: 'ws-1', conversation_id: 'conv-1',
    sender_type: 'user', sender_display_name: 'Alex Morgan', message_type: 'system',
    system_event_type, content, is_internal: true,
    created_at: '2026-12-18T10:00:00Z', updated_at: '2026-12-18T10:00:00Z',
  })
  try {
    const callout = rendered.container.querySelector('[data-support-system-callout]')
    expect(callout?.textContent).toContain(content)
    const reason = callout?.querySelector('strong')
    expect(reason?.textContent).toBe('Waiting on team')
    expect(reason?.classList.contains('line-through')).toBe(stopped)
  } finally { rendered.cleanup() }
})

it('shows a priority raised by Helpin AI with the Ask Agent avatar', () => {
 const rendered = renderBubble({
  id: 'ai-priority', workspace_id: 'ws-1', conversation_id: 'conv-1',
  sender_type: 'ai', sender_display_name: 'Helpin AI', message_type: 'system',
  system_event_type: 'priority_changed', content: 'Helpin AI changed the priority from Medium to Urgent.', is_internal: true,
  created_at: '2026-10-27T10:00:00Z', updated_at: '2026-10-27T10:00:00Z',
 });
 try {
  const callout = rendered.container.querySelector('[data-support-system-callout]');
  expect(callout?.textContent).toContain('Helpin AI changed the priority from Medium to Urgent.');
  expect(callout?.querySelector('.ask-agent-avatar')).not.toBeNull();
 } finally { rendered.cleanup(); }
});

it('bolds both priority levels in a priority change', () => {
 const rendered = renderBubble({
  id: 'priority-change', workspace_id: 'ws-1', conversation_id: 'conv-1',
  sender_type: 'user', sender_display_name: 'Alex Morgan', message_type: 'system',
  system_event_type: 'priority_changed', content: 'Alex changed the priority from Low to High.', is_internal: true,
  created_at: '2026-10-27T10:00:00Z', updated_at: '2026-10-27T10:00:00Z',
 });
 try {
  const callout = rendered.container.querySelector('[data-support-system-callout]');
  expect(Array.from(callout?.querySelectorAll('strong') ?? []).map((node) => node.textContent)).toEqual(['Low', 'High']);
  expect(callout?.textContent).toContain('Alex changed the priority from Low to High.');
 } finally { rendered.cleanup(); }
});

it('opens a task from the thread in the task drawer and keeps the link for new tabs', () => {
 useTaskPanelStore.setState({ taskId: null, lastClosedTaskId: null, lastClosedAt: 0 });
 const rendered = renderBubble({
  id: 'task-created', workspace_id: 'ws-1', conversation_id: 'conv-1',
  sender_type: 'user', sender_display_name: 'Alex Morgan', message_type: 'system',
  system_event_type: 'task_created', content: 'Alex created task #ENG-123: Fix billing webhook.', is_internal: true,
  created_at: '2026-10-27T10:00:00Z', updated_at: '2026-10-27T10:00:00Z',
 }, undefined, { workspaceSlug: 'acme', linkedTaskId: 'task-123' });
 try {
  const link = rendered.container.querySelector<HTMLAnchorElement>('[data-task-created-link]')!;
  const newTabClick = new MouseEvent('click', { bubbles: true, cancelable: true, metaKey: true });
  act(() => { link.dispatchEvent(newTabClick); });
  expect(newTabClick.defaultPrevented).toBe(false);
  expect(useTaskPanelStore.getState().taskId).toBeNull();

  const click = new MouseEvent('click', { bubbles: true, cancelable: true });
  act(() => { link.dispatchEvent(click); });
  expect(click.defaultPrevented).toBe(true);
  expect(useTaskPanelStore.getState().taskId).toBe('task-123');
  expect(link.getAttribute('href')).toBe('/w/acme/pm/tasks/task-123');
 } finally {
  rendered.cleanup();
  useTaskPanelStore.setState({ taskId: null });
 }
});
