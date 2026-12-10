vi.mock('../SupportAIControl', () => ({ useSupportAIControl: () => ({ item: <div role="menuitem" data-testid="ai-control">AI control</div>, confirmation: null }) }));
// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useWorkspaceStore } from '@/stores/workspaceStore'
import { appendMessageToNewestPage, replaceMessageInPages, seedSupportMessagePages } from '@/lib/supportMessagePages'
import { MessageThread } from '../MessageThread'
import { SupportConversationLoadError } from '@/lib/supportConversationError'

const supportHooks = vi.hoisted(() => ({
  useConversation: vi.fn(),
  useConversationMessages: vi.fn(),
  markConversationRead: vi.fn(),
  deleteMessage: vi.fn(),
  currentUser: null as { id: string; full_name?: string; email?: string; avatar_url?: string } | null,
  access: null as { permissions: string[] } | null,
}))

function createTestQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } })
}

// Translation polling is covered separately; keep transcript timer tests deterministic.
vi.mock('@/hooks/queries/useSupportTranslation', () => ({ useSupportTranslationOptions: () => ({ data: undefined }), useCachedSupportTranslations: () => ({data: []}), setLiveTranslate: vi.fn(), translationOptionsKey: () => [] }))
vi.mock('@/hooks/queries/usePendingSupportSends', () => ({ usePendingSupportSends: (_ws: string, _id: string, messages: unknown[]) => messages }))

// This transcript fixture must not start the live widget's pageview timer.
vi.mock('@/lib/helpin', () => ({ resetHelpinIdentity: vi.fn() }))
vi.mock('@/stores/authStore', () => ({ useAuthStore: (selector: (state: { user: { id: string } | null }) => unknown) => selector({ user: supportHooks.currentUser }) }))

vi.mock('@tanstack/react-router', () => ({
  useLocation: () => ({ pathname: '/w/acme/support/conv-1' }),
  useNavigate: () => vi.fn(),
}))

vi.mock('@/hooks/queries/useSupportOperations', () => {
  const mutation = () => ({ mutate: vi.fn(), mutateAsync: vi.fn(), isPending: false });
  return {
    useUpdateConversationPriority: mutation,
    useSnoozeConversation: mutation,
    useUnsnoozeConversation: mutation,
  };
});

vi.mock('@/hooks/queries/useSupport', () => ({
  useConversation: (...args: unknown[]) => supportHooks.useConversation(...args),
  useConversationMessages: (...args: unknown[]) => supportHooks.useConversationMessages(...args),
  useChatSettings: () => ({ data: null }),
  useInboxScopes: () => ({ data: { shared_inbox: { id: 'shared', name: 'Shared Inbox' }, mailboxes: [] } }),
  useSupportTeammatePresence: () => undefined,
  useUpdateConversationStatus: () => ({ mutate: vi.fn(), isPending: false }),
  useAssignConversationUser: () => ({ mutate: vi.fn(), isPending: false }),
  useCreateTaskFromConversation: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useMoveConversation: () => ({ mutate: vi.fn(), isPending: false }),
  useSendConversationTranscript: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useDismissConversationTriage: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteSupportMessage: () => ({ mutateAsync: supportHooks.deleteMessage, isPending: false }),
  useMarkConversationRead: () => ({ mutate: supportHooks.markConversationRead, isPending: false }),
  useMarkConversationUnread: () => ({ mutate: vi.fn(), isPending: false }),
  useUpdateConversationSubject: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteConversation: () => ({ mutate: vi.fn(), isPending: false }),
}))

vi.mock('@/hooks/queries/useSession', () => ({
  useWorkspaceAccess: () => ({ data: supportHooks.access }),
  useUpdateSupportTaskPreferences: () => ({ mutateAsync: vi.fn(), isPending: false }),
}))

vi.mock('@/hooks/queries/useSettings', () => ({
  useWorkspaceSettings: () => ({ data: null }),
}))

vi.mock('@/hooks/queries/useWorkspaces', () => ({
  useWorkspaceMembers: () => ({ data: [] }),
}))

vi.mock('@/lib/services/agentService', () => ({
  agentService: {
    listRuns: vi.fn().mockResolvedValue({ data: { data: [] }, error: null }),
    approveRun: vi.fn().mockResolvedValue({ data: null, error: null }),
  },
}))

vi.mock('@edition', () => ({
  UpgradeRequiredDialog: () => null,
}))

vi.mock('../ReplyComposer', () => ({
  ReplyComposer: ({ conversationId, editingNote }: { conversationId: string; editingNote?: { id: string } | null }) => <div data-testid="reply-composer" data-conversation-id={conversationId} data-editing-note={editingNote?.id ?? ''} />,
}))

vi.mock('../MessageBubble', () => ({
  MessageBubble: ({ message, isConsecutive, fallbackAvatarUrl, onEditNote }: { message: { content: string }; isConsecutive: boolean; fallbackAvatarUrl?: string; onEditNote?: (message: unknown) => void }) => <div data-testid="message-bubble" data-consecutive={String(isConsecutive)} data-avatar={fallbackAvatarUrl}>{message.content}{onEditNote && <button type="button" data-testid="edit-note" onClick={() => onEditNote(message)} />}</div>,
}))

vi.mock('../AIRunApprovalCard', () => ({
  AIRunApprovalCard: ({ enabled }: { enabled: boolean }) => <div data-testid="ai-run-approvals" data-enabled={String(enabled)} />,
}))

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

describe('MessageThread', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    supportHooks.useConversation.mockReturnValue({ data: undefined, isFetched: false })
    supportHooks.useConversationMessages.mockReturnValue({
      data: seedSupportMessagePages([]),
      isLoading: true,
      hasNextPage: false,
      fetchNextPage: vi.fn(),
      isFetchingNextPage: false,
      isFetchNextPageError: false,
    })
    supportHooks.markConversationRead.mockReset()
    supportHooks.access = null
    useWorkspaceStore.setState({ currentWorkspace: { id: 'ws-1', name: 'Acme', slug: 'acme' } })
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.clearAllMocks()
    document.body.innerHTML = ''
  })

  it('loads earlier pages for a linked report and scrolls to it', async () => {
    const client = createTestQueryClient()
    const host = document.createElement('div')
    const root = createRoot(host)
    const fetchNextPage = vi.fn()
    const reportId = 'ed1267e8-70ae-44ea-a557-412d8bd5d926'
    const reply = { id: 'latest', conversation_id: 'conv-1', sender_type: 'customer', content: 'Later', created_at: '2026-09-11T12:00:00Z' }
    const report = { ...reply, id: reportId, sender_type: 'agent', is_internal: true, message_type: 'note', content: 'Code check', created_at: '2026-09-10T12:00:00Z' }
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: { id: 'conv-1', workspace_id: 'ws-1', status: 'open' } })
    const render = async (loaded: boolean) => {
      supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages((loaded ? [report, reply] : [reply]) as never), hasNextPage: !loaded, fetchNextPage })
      await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" linkedMessageId={reportId} /></QueryClientProvider>))
    }
    const offset = vi.spyOn(HTMLElement.prototype, 'offsetTop', 'get').mockImplementation(function (this: HTMLElement) {
      return this.dataset.supportMessageId === reportId ? 120 : 0
    })
    try {
      await render(false)
      expect(fetchNextPage).toHaveBeenCalledOnce()
      await render(true)
      expect(host.querySelector('[data-slot="scroll-area-viewport"]')?.scrollTop).toBe(96)
    } finally { act(() => root.unmount()); client.clear(); offset.mockRestore() }
  })

  it('shows a temporary date while scrolling up and yields to the inline day separator', async () => {
    const messages = [
      { id: 'older', conversation_id: 'conv-1', sender_type: 'customer', content: 'Earlier', is_internal: false, created_at: '2026-09-10T12:00:00Z' },
      { id: 'newer', conversation_id: 'conv-1', sender_type: 'customer', content: 'Later', is_internal: false, created_at: '2026-09-11T12:00:00Z' },
    ]
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget' } })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages(messages as never), hasNextPage: false })
    const container = document.createElement('div')
    const root = createRoot(container)
    const client = createTestQueryClient()
    try {
      await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
      const viewport = container.querySelector<HTMLElement>('[data-slot="scroll-area-viewport"]')!
      const separators = [...container.querySelectorAll<HTMLElement>('[data-support-day-separator]')]
      const pill = container.querySelector<HTMLElement>('[data-support-floating-date]')!
      expect(separators).toHaveLength(2)
      expect(separators[1].classList.contains('sticky')).toBe(false)
      const inlineLabels = separators.map((separator) => separator.querySelector('span')!)
      inlineLabels.forEach((label, index) => {
        vi.spyOn(label, 'getBoundingClientRect').mockImplementation(() => ({ top: (index ? 500 : 100) - viewport.scrollTop } as DOMRect))
      })
      vi.spyOn(pill.parentElement!, 'getBoundingClientRect').mockImplementation(() => ({ top: 8 } as DOMRect))
      vi.spyOn(pill.querySelector('span')!, 'getBoundingClientRect').mockImplementation(() => ({ top: 0 } as DOMRect))

      await act(async () => { viewport.scrollTop = 700; viewport.dispatchEvent(new Event('scroll')) })
      await act(async () => { viewport.scrollTop = 650; viewport.dispatchEvent(new Event('scroll')) })
      expect(pill.textContent).toBe(separators[1].textContent)
      expect(pill.className).toContain('opacity-100')

      await act(async () => { viewport.scrollTop = 515; viewport.dispatchEvent(new Event('scroll')) })
      expect(pill.className).toContain('opacity-100')
      await act(async () => { viewport.scrollTop = 492; viewport.dispatchEvent(new Event('scroll')) })
      expect(pill.className).toContain('opacity-0')
      expect(pill.className).toContain('translate-y-0')
      expect(pill.classList.contains('transition-none')).toBe(true)
      await act(async () => { viewport.scrollTop = 480; viewport.dispatchEvent(new Event('scroll')) })
      expect(pill.textContent).toBe(separators[0].textContent)
      expect(pill.className).toContain('opacity-100')
      act(() => { vi.advanceTimersByTime(1000) })
      expect(pill.className).toContain('opacity-0')
    } finally {
      act(() => root.unmount())
      client.clear()
    }
  })

  it('preserves messages and comments but hides the composer after customer deletion', async () => {
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: { id: 'conv-1', workspace_id: 'ws-1', status: 'resolved', anonymized_at: '2026-09-16T00:00:00Z' } })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([
      { id: 'message', conversation_id: 'conv-1', sender_type: 'customer', content: 'I am Alice', is_internal: false, created_at: '2026-09-15T00:00:00Z' },
      { id: 'comment', conversation_id: 'conv-1', sender_type: 'user', content: 'Comment about Alice', is_internal: true, created_at: '2026-09-15T00:01:00Z' },
    ] as never) })
    const container = document.createElement('div')
    const root = createRoot(container)
    const client = createTestQueryClient()
    try {
      await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
      expect(container.textContent).toContain('I am Alice')
      expect(container.textContent).toContain('Comment about Alice')
      expect(container.textContent).toContain('this conversation is read-only')
      expect(container.querySelector('[data-testid="reply-composer"]')).toBeNull()
    } finally {
      act(() => root.unmount())
      client.clear()
    }
  })

  it.each(['Viewer', undefined])('does not use the viewer photo based on a matching or missing sender name (%s)', async (senderName) => {
    supportHooks.currentUser = { id: 'viewer', full_name: senderName, email: 'viewer@example.com', avatar_url: '/viewer.png' }
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', created_at: '2026-09-15T09:00:00Z' } })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([{
      id: 'reply', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'user',
      sender_user_id: 'teammate', sender_display_name: senderName, content: 'Hello', is_internal: false,
      created_at: '2026-09-15T09:00:00Z', updated_at: '2026-09-15T09:00:00Z',
    }]) })
    const container = document.createElement('div')
    const root = createRoot(container)
    const client = createTestQueryClient()
    try {
      await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
      const bubble = container.querySelector('[data-testid="message-bubble"]')
      expect(bubble).not.toBeNull()
      expect(bubble?.getAttribute('data-avatar')).toBeNull()
    } finally {
      act(() => root.unmount())
      client.clear()
      supportHooks.currentUser = null
    }
  })

  it('handles keyboard Undo once with two mounted threads and restores original email details', async () => {
    const attachment = { id: 'attachment-1', file_name: 'receipt.pdf' };
    const message = { id: 'reply-undo', conversation_id: 'conv-1', sender_type: 'user', sender_user_id: 'user-1', is_internal: false,
      content: 'Original email', created_at: new Date().toISOString(), cancellable_until: new Date(Date.now() + 60000).toISOString(),
      metadata: JSON.stringify({ delivery_mode: 'email_only', email_subject: 'Original subject' }), attachments: [attachment] };
    supportHooks.currentUser = { id: 'user-1' };
    supportHooks.useConversation.mockReturnValue({ data: { id: 'conv-1', workspace_id: 'ws-1', subject: 'Thread', status: 'open' }, isFetched: true });
    supportHooks.useConversationMessages.mockReturnValue({ data: seedSupportMessagePages([message] as never), isLoading: false, hasNextPage: false, fetchNextPage: vi.fn() });
    supportHooks.deleteMessage.mockResolvedValue({ markdown: 'Original email' });
    const restored = vi.fn();
    window.addEventListener('support:restore-draft', restored);
    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);
    const client = createTestQueryClient();
    await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>));
    await act(async () => document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true, bubbles: true, cancelable: true })));
    expect(supportHooks.deleteMessage).toHaveBeenCalledTimes(1);
    expect(restored).toHaveBeenCalledTimes(1);
    expect(restored.mock.calls[0][0].detail).toMatchObject({ deliveryMode: 'email_only', emailSubject: 'Original subject', attachments: [attachment], markdown: 'Original email' });
    window.removeEventListener('support:restore-draft', restored);
    act(() => root.unmount());
    client.clear();
    supportHooks.currentUser = null;
  });

  it.each([
    { label: 'AI handling without legacy state', flow_state: 'ai_handling', ai_state: null, human_takeover: false, enabled: true },
    { label: 'legacy AI handling', flow_state: null, ai_state: 'pending', human_takeover: false, enabled: true },
    { label: 'human takeover', flow_state: 'ai_handling', ai_state: 'pending', human_takeover: true, enabled: false },
    { label: 'resolved by AI', flow_state: 'resolved_by_ai', ai_state: 'resolved', human_takeover: false, enabled: false },
    { label: 'human queue', flow_state: 'waiting_for_human', ai_state: 'escalated', human_takeover: false, enabled: false },
  ])('enables run approval discovery according to $label', async ({ enabled, flow_state, ai_state, human_takeover }) => {
    supportHooks.useConversation.mockReturnValue({
      isFetched: true,
      data: { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', created_at: '2026-09-07T10:00:00Z', flow_state, ai_state, human_takeover },
    })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([]) })
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const client = createTestQueryClient()
    try {
      await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
      expect(container.querySelector('[data-testid="ai-run-approvals"]')?.getAttribute('data-enabled')).toBe(String(enabled))
      expect(container.querySelector('[data-testid="ai-control"]')).toBeNull()
      expect(container.querySelector('[aria-label="Open conversation actions"]')).toBeTruthy()
    } finally {
      act(() => root.unmount())
      client.clear()
    }
  })

  it('offers Shared Inbox from the thread actions while AI handles the current shared inbox', async () => {
    supportHooks.useConversation.mockReturnValue({
      isFetched: true,
      data: { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', mailbox_id: null, flow_state: 'ai_handling', ai_state: 'pending' },
    })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([]) })
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const client = createTestQueryClient()
    try {
      await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
      const actions = container.querySelector<HTMLElement>('[aria-label="Open conversation actions"]')!
      await act(async () => actions.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })))
      const move = Array.from(document.body.querySelectorAll('[role="menuitem"]'))
        .find((item) => item.textContent?.includes('Move to inbox')) as HTMLElement
      expect(move).toBeTruthy()
      await act(async () => move.click())
      expect(Array.from(document.body.querySelectorAll('[role="menuitem"]')).some((item) => item.textContent === 'Shared Inbox')).toBe(true)
    } finally {
      act(() => root.unmount())
      client.clear()
    }
  })

  it('shows a full thread loading shell and hides the composer while switching conversations', () => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = createTestQueryClient()

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <MessageThread workspaceId="ws-1" conversationId="conv-1" />
        </QueryClientProvider>,
      )
    })
    act(() => {
      vi.runAllTimers()
    })

    expect(container.querySelector('[data-testid="support-thread-header-skeleton"]')).toBeTruthy()
    expect(container.querySelector('[data-testid="support-thread-message-skeleton"]')).toBeTruthy()
    expect(container.querySelector('[data-testid="reply-composer"]')).toBeNull()
    expect(container.querySelector('[data-support-reply-composer][aria-busy="true"]')).toBeTruthy()
    expect(container.querySelector<HTMLButtonElement>('[data-support-reply-composer] button')?.disabled).toBe(true)

    act(() => root.unmount())
  })

  it('shows the ready composer without waiting for another frame and hides stale conversation data', async () => {
    const container = document.createElement('div')
    const root = createRoot(container)
    const queryClient = createTestQueryClient()
    const conversation = { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', created_at: '2026-09-07T10:00:00Z' }
    supportHooks.useConversation.mockReturnValue({ data: conversation, isFetched: true })
    supportHooks.useConversationMessages.mockReturnValue({ data: seedSupportMessagePages([]), isLoading: false })
    const render = async (id: string) => act(async () => root.render(<QueryClientProvider client={queryClient}><MessageThread workspaceId="ws-1" conversationId={id} /></QueryClientProvider>))
    try {
      await render('conv-1')
      // Leave animation frames and timers pending: a warm editor is ready now.
      expect(container.querySelector('[data-testid="reply-composer"]')?.getAttribute('data-conversation-id')).toBe('conv-1')
      await render('conv-2')
      expect(container.querySelector('[data-testid="reply-composer"]')).toBeNull()
      expect(container.querySelector('[data-support-reply-composer][aria-busy="true"]')).toBeTruthy()
      supportHooks.useConversation.mockReturnValue({ data: { ...conversation, id: 'conv-2' }, isFetched: true })
      await render('conv-2')
      expect(container.querySelector('[data-testid="reply-composer"]')?.getAttribute('data-conversation-id')).toBe('conv-2')
    } finally {
      act(() => root.unmount())
      queryClient.clear()
    }
  })

  it('marks the thread as transitioning briefly when the selected conversation changes', () => {
    supportHooks.useConversation.mockReturnValue({
      isFetched: true,
      data: {
        id: 'conv-1',
        workspace_id: 'ws-1',
        display_id: 1,
        subject: 'Question',
        status: 'open',
        priority: 'medium',
        source: 'widget',
        unread_count: 0,
        created_at: '2026-06-03T09:00:00.000Z',
        updated_at: '2026-06-03T10:01:00.000Z',
      },
    })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([]) })
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = createTestQueryClient()

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <MessageThread workspaceId="ws-1" conversationId="conv-1" />
        </QueryClientProvider>,
      )
    })
    act(() => {
      vi.runAllTimers()
    })

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <MessageThread workspaceId="ws-1" conversationId="conv-2" />
        </QueryClientProvider>,
      )
    })

    expect(container.querySelector('[data-support-message-thread]')?.getAttribute('data-transitioning')).toBe('true')

    act(() => {
      vi.advanceTimersByTime(180)
    })

    expect(container.querySelector('[data-support-message-thread]')?.getAttribute('data-transitioning')).toBeNull()

    act(() => root.unmount())
  })

  it('does not fade the thread on first open and fades until the last of several quick switches settles', () => {
    const conversation = (id: string) => ({ isFetched: true, data: { id, workspace_id: 'ws-1', display_id: 1, subject: 'Question', status: 'open', priority: 'medium', source: 'widget', unread_count: 0, created_at: '2026-06-03T09:00:00.000Z', updated_at: '2026-06-03T10:01:00.000Z' } })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([]) })
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = createTestQueryClient()
    const show = (id: string) => {
      supportHooks.useConversation.mockReturnValue(conversation(id))
      act(() => {
        root.render(<QueryClientProvider client={queryClient}><MessageThread workspaceId="ws-1" conversationId={id} /></QueryClientProvider>)
      })
    }
    const fading = () => container.querySelector('[data-support-message-thread]')?.getAttribute('data-transitioning')

    show('conv-1')
    expect(fading()).toBeNull()
    show('conv-2')
    act(() => { vi.advanceTimersByTime(100) })
    show('conv-3')
    act(() => { vi.advanceTimersByTime(100) })
    expect(fading()).toBe('true')
    act(() => { vi.advanceTimersByTime(80) })
    expect(fading()).toBeNull()

    act(() => root.unmount())
  })

  it('drops the note being edited when another conversation opens', () => {
    supportHooks.access = { permissions: ['support.edit'] }
    const note = { id: 'note-1', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'user', message_type: 'note', is_internal: true, content: 'Internal note', created_at: '2026-06-03T10:00:00.000Z', updated_at: '2026-06-03T10:00:00.000Z' }
    const open = (id: string) => {
      supportHooks.useConversation.mockReturnValue({ isFetched: true, data: { id, workspace_id: 'ws-1', display_id: 1, subject: 'Question', status: 'open', priority: 'medium', source: 'widget', unread_count: 0, created_at: '2026-06-03T09:00:00.000Z', updated_at: '2026-06-03T10:01:00.000Z' } })
      supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages(id === 'conv-1' ? [note] : []) })
      act(() => {
        root.render(<QueryClientProvider client={queryClient}><MessageThread workspaceId="ws-1" conversationId={id} /></QueryClientProvider>)
      })
      act(() => { vi.runAllTimers() })
    }
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = createTestQueryClient()
    const editing = () => container.querySelector('[data-testid="reply-composer"]')?.getAttribute('data-editing-note')

    open('conv-1')
    act(() => { container.querySelector<HTMLButtonElement>('[data-testid="edit-note"]')!.click() })
    expect(editing()).toBe('note-1')
    open('conv-2')
    expect(editing()).toBe('')
    open('conv-1')
    expect(editing()).toBe('')

    act(() => root.unmount())
  })

  it('contains an open unread thread with intrinsically wide message content', () => {
    supportHooks.useConversation.mockReturnValue({
      isFetched: true,
      data: {
        id: 'conv-1',
        workspace_id: 'ws-1',
        display_id: 1,
        subject: 'Question',
        status: 'open',
        priority: 'medium',
        source: 'widget',
        unread_count: 1,
        team_last_seen_at: '2026-06-03T10:00:00.000Z',
        created_at: '2026-06-03T09:00:00.000Z',
        updated_at: '2026-06-03T10:01:00.000Z',
      },
    })
    supportHooks.useConversationMessages.mockReturnValue({
      isLoading: false,
      data: seedSupportMessagePages([
        {
          id: 'msg-1',
          workspace_id: 'ws-1',
          conversation_id: 'conv-1',
          sender_type: 'customer',
          content: `See https://example.com/${'unbroken-path-segment-'.repeat(30)}`,
          message_type: 'reply',
          is_internal: false,
          created_at: '2026-06-03T10:01:00.000Z',
          updated_at: '2026-06-03T10:01:00.000Z',
        },
      ]),
    })
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = createTestQueryClient()

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <MessageThread workspaceId="ws-1" conversationId="conv-1" />
        </QueryClientProvider>,
      )
    })
    act(() => {
      vi.runAllTimers()
    })

    expect(supportHooks.markConversationRead).toHaveBeenCalledWith({
      conversationId: 'conv-1',
      throughMessageId: 'msg-1',
    })
    const thread = container.querySelector('[data-support-message-thread]')
    expect(thread?.className).toContain('dark:bg-background')
    const scrollArea = container.querySelector('[data-slot="scroll-area"]')
    expect(scrollArea?.className).toContain('min-w-0')
    expect(scrollArea?.className).toContain('dark:bg-background')
    expect(scrollArea?.className).toContain('[&>[data-slot=scroll-area-viewport]>div]:!block')
    expect(scrollArea?.className).toContain('[&>[data-slot=scroll-area-viewport]>div]:!w-full')
    expect(scrollArea?.className).toContain('[&>[data-slot=scroll-area-viewport]>div]:!min-w-0')
    expect(scrollArea?.className).toContain('[&>[data-slot=scroll-area-viewport]>div]:!max-w-full')
    const messageList = container.querySelector('[data-support-message-list]')
    expect(messageList?.className).toContain('w-full')
    expect(messageList?.className).toContain('max-w-full')
    expect(messageList?.className).toContain('min-w-0')
    expect(messageList?.className).toContain('overflow-x-hidden')

    act(() => root.unmount())
  })

  it('does not show a manual Run action for an assigned support agent', () => {
    supportHooks.useConversation.mockReturnValue({
      isFetched: true,
      data: {
        id: 'conv-1',
        workspace_id: 'ws-1',
        display_id: 1,
        subject: 'Question',
        status: 'open',
        priority: 'medium',
        source: 'widget',
        assigned_agent_id: 'agent-1',
        unread_count: 0,
        created_at: '2026-06-03T09:00:00.000Z',
        updated_at: '2026-06-03T10:01:00.000Z',
      },
    })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([]) })
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = createTestQueryClient()

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <MessageThread workspaceId="ws-1" conversationId="conv-1" />
        </QueryClientProvider>,
      )
      vi.runAllTimers()
    })

    expect(Array.from(container.querySelectorAll('button')).some((button) => button.textContent?.trim() === 'Run')).toBe(false)
    act(() => root.unmount())
  })

  it('uses the compact Inbox-first header in the mobile sheet presentation', () => {
    supportHooks.useConversation.mockReturnValue({
      isFetched: true,
      data: {
        id: 'conv-1',
        workspace_id: 'ws-1',
        display_id: 42,
        subject: 'A long billing question',
        status: 'open',
        priority: 'medium',
        source: 'widget',
        unread_count: 0,
        created_at: '2026-06-03T09:00:00.000Z',
        updated_at: '2026-06-03T10:01:00.000Z',
      },
    })
    supportHooks.useConversationMessages.mockReturnValue({ isLoading: false, data: seedSupportMessagePages([]) })
    const onBackToInbox = vi.fn()
    const onOpenDetails = vi.fn()
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    const queryClient = createTestQueryClient()

    act(() => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <MessageThread
            workspaceId="ws-1"
            conversationId="conv-1"
            presentation="mobile-sheet"
            onBackToInbox={onBackToInbox}
            onOpenDetails={onOpenDetails}
          />
        </QueryClientProvider>,
      )
      vi.runAllTimers()
    })

    const returnButton = container.querySelector<HTMLButtonElement>('[aria-label="Return to Inbox"]')
    const detailsButton = container.querySelector<HTMLButtonElement>('[aria-label="Open conversation details"]')
    expect(returnButton?.textContent?.trim()).toBe('')
    expect(detailsButton?.textContent).toContain('#42')
    expect(detailsButton?.textContent).toContain('A long billing question')
    expect(container.querySelector('[aria-label="Create task"]')).toBeTruthy()
    expect(container.querySelector('[aria-label="Resolve conversation"]')).toBeTruthy()
    expect(container.querySelector('[aria-label="Open conversation actions"]')).toBeTruthy()
    expect(container.textContent).not.toContain('Create Task')
      expect(container.querySelector('[data-testid="ai-control"]')).toBeNull()
      expect(container.querySelector('[aria-label="Open conversation actions"]')).toBeTruthy()

    act(() => {
      returnButton?.click()
      detailsButton?.click()
    })
    expect(onBackToInbox).toHaveBeenCalledOnce()
    expect(onOpenDetails).toHaveBeenCalledOnce()

    act(() => root.unmount())
  })

  it('keeps assignment messages and notes while hiding routine join events', () => {
    const base = { workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'user' as const,
      created_at: '2026-09-13T09:00:00Z', updated_at: '2026-09-13T09:00:00Z', is_internal: true }
    const joined = { ...base, id: 'joined', message_type: 'system', system_event_type: 'teammate_joined', content: 'Waqar joined the conversation.' }
    const assigned = { ...base, id: 'assigned', message_type: 'system', system_event_type: 'assigned', content: 'Assigned to Sarah.' }
    const note = { ...base, id: 'note', message_type: 'reply', content: 'Waqar joined the conversation.' }
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', created_at: base.created_at } })
    supportHooks.useConversationMessages.mockReturnValue({ data: seedSupportMessagePages([joined, assigned, note]), isLoading: false, hasNextPage: false })
    const container = document.createElement('div'); document.body.appendChild(container)
    const root = createRoot(container); const client = createTestQueryClient()
    act(() => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
    act(() => { vi.runAllTimers() })
    expect(container.querySelector('[data-support-message-id="joined"]')).toBeNull()
    expect(container.querySelector('[data-support-message-id="assigned"]')?.textContent).toBe('Assigned to Sarah.')
    expect(container.querySelector('[data-support-message-id="note"]')?.textContent).toBe(note.content)
    act(() => root.unmount()); client.clear()
  })

  it.each(['event-first', 'ack-first', 'refetch-only', 'other-teammate'])('keeps the immediate reply stable with joined status arriving %s', (delivery) => {
    const customer = { id: 'customer', workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: (delivery === 'other-teammate' ? 'user' : 'customer') as 'user' | 'customer', sender_user_id: delivery === 'other-teammate' ? 'user-2' : undefined,
      content: 'Customer question', is_internal: false, message_type: 'reply', created_at: '2026-09-07T10:00:00Z', updated_at: '2026-09-07T10:00:00Z' }
    const optimistic = { ...customer, id: 'optimistic-send', client_message_id: 'optimistic-send', sender_type: 'user' as const,
      sender_user_id: 'user-1', content: 'Teammate reply', created_at: '2026-09-07T10:00:01Z' }
    const joined = { ...optimistic, id: 'joined', client_message_id: '', content: 'Waqar joined the conversation.',
      message_type: 'system', system_event_type: 'teammate_joined', metadata: JSON.stringify({ reply_client_message_id: optimistic.client_message_id }), created_at: '2026-09-07T10:00:02Z' }
    const saved = { ...optimistic, id: 'saved-reply', created_at: '2026-09-07T10:00:03Z' }
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: {
      id: 'conv-1', workspace_id: 'ws-1', subject: 'Question', status: 'open', priority: 'medium', source: 'widget',
      created_at: customer.created_at, updated_at: customer.created_at, unread_count: 0,
    } })
    const container = document.createElement('div'); document.body.appendChild(container)
    const root = createRoot(container); const client = createTestQueryClient()
    let pages = seedSupportMessagePages([customer])
    const render = () => {
      supportHooks.useConversationMessages.mockReturnValue({ data: pages, isLoading: false, hasNextPage: false })
      act(() => { root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>) })
      act(() => { vi.runAllTimers() })
    }
    const order = () => [...container.querySelectorAll('[data-support-message-id]')].map((row) => row.textContent)
    render()
    pages = appendMessageToNewestPage(pages, optimistic); render()
    const preview = order()
    const previewNode = container.querySelector('[data-support-message-id="optimistic-send"]')
    expect(previewNode?.querySelector('[data-testid="message-bubble"]')?.getAttribute("data-consecutive")).toBe("false")
    if (delivery === 'ack-first') { pages = replaceMessageInPages(pages, optimistic.id, saved)!; render() }
    if (delivery !== 'refetch-only') { pages = appendMessageToNewestPage(pages, joined); render() }
    const realtimeJoin = order()
    expect(previewNode?.querySelector('[data-testid="message-bubble"]')?.getAttribute("data-consecutive")).toBe("false")
    pages = appendMessageToNewestPage(pages, saved)
    pages = replaceMessageInPages(pages, optimistic.id, saved)!; render()
    const confirmed = order()
    const savedNode = container.querySelector('[data-support-message-id="saved-reply"]')
    pages = seedSupportMessagePages([customer, joined, { ...saved, client_message_id: undefined, metadata: JSON.stringify({ client_message_id: optimistic.client_message_id }) }]); render()
    const refreshed = order()
    expect(preview).toEqual(['Customer question', 'Teammate reply'])
    if (delivery !== 'refetch-only') expect(realtimeJoin).toEqual(['Customer question', 'Teammate reply'])
    expect(confirmed).toEqual(realtimeJoin)
    expect(refreshed).toEqual(['Customer question', 'Teammate reply'])
    expect(previewNode).toBe(savedNode)
    expect(container.querySelector('[data-support-message-id="saved-reply"]')).toBe(previewNode)
    expect(previewNode?.querySelector('[data-testid="message-bubble"]')?.getAttribute("data-consecutive")).toBe("false")
    act(() => root.unmount()); client.clear()
  })

  it.each([{ historyCount: 1, reducedMotion: false, batchReply: false }, { historyCount: 5, reducedMotion: false, batchReply: false }, { historyCount: 1, reducedMotion: true, batchReply: false }, { historyCount: 5, reducedMotion: false, batchReply: true }])('keeps an immediate reply steady with $historyCount previous messages and reduced motion $reducedMotion, new reply $batchReply', ({ historyCount, reducedMotion, batchReply }) => {
    const history = Array.from({ length: historyCount }, (_, index) => ({
      id: `customer-${index}`, workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'customer' as const,
      content: 'Customer question', is_internal: false, message_type: 'reply', created_at: '2026-09-07T10:00:00Z', updated_at: '2026-09-07T10:00:00Z',
    }))
    const pending = { ...history[0], id: 'client-reply', client_message_id: 'client-reply', sender_type: 'user' as const, content: 'Immediate reply', created_at: '2026-09-07T10:00:01Z' }
    const joined = { ...history[0], id: 'joined', message_type: 'system', system_event_type: 'teammate_joined',
      metadata: JSON.stringify({ reply_client_message_id: pending.client_message_id }), content: 'Waqar joined the conversation.' }
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: {
      id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', created_at: history[0].created_at,
    } })
    const container = document.createElement('div'); document.body.appendChild(container)
    const root = createRoot(container); const client = createTestQueryClient()
    let pages = seedSupportMessagePages(history)
    const render = (settle = true) => {
      supportHooks.useConversationMessages.mockReturnValue({ data: pages, isLoading: false, hasNextPage: false })
      act(() => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
      if (settle) act(() => { vi.runAllTimers() })
    }
    render()
    const viewport = container.querySelector<HTMLElement>('[data-slot="scroll-area-viewport"]')!
    let scrollTop = 0
    const rows = () => [...container.querySelectorAll<HTMLElement>('[data-support-message-id]')]
    Object.defineProperties(viewport, {
      scrollHeight: { configurable: true, get: () => Math.max(300, rows().length * 100) },
      clientHeight: { configurable: true, value: 300 },
      scrollTop: { configurable: true, get: () => scrollTop, set: (value) => { scrollTop = Math.max(0, Math.min(value, viewport.scrollHeight - 300)) } },
    })
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function () {
      const rowIndex = rows().indexOf(this)
      const top = rowIndex >= 0 ? rowIndex * 100 - scrollTop : 0
      return { top, bottom: top + (this === viewport ? 300 : 100), left: 0, right: 300, height: this === viewport ? 300 : 100, width: 300, x: 0, y: top, toJSON: () => ({}) }
    })
    const previousMatchMedia = window.matchMedia
    window.matchMedia = vi.fn().mockReturnValue({ matches: reducedMotion })
    const previousAnimate = HTMLElement.prototype.animate
    const animate = vi.fn()
    HTMLElement.prototype.animate = animate
    try {
      pages = appendMessageToNewestPage(pages, pending); render()
      const reply = container.querySelector<HTMLElement>('[data-support-message-id="client-reply"]')!
      expect(reply.textContent).toBe('Immediate reply')
      const top = reply.getBoundingClientRect().top
      animate.mockClear()
      pages = appendMessageToNewestPage(pages, joined)
      if (batchReply) pages = appendMessageToNewestPage(pages, { ...history[0], id: 'new-customer-reply', content: 'New customer reply', created_at: '2026-09-07T10:00:02Z' })
      render(false)
      expect(rows().indexOf(reply)).toBe(historyCount)
      if (historyCount > 1) expect(reply.getBoundingClientRect().top).toBe(top - (batchReply ? 100 : 0))
      expect(animate).not.toHaveBeenCalled()
      expect(container.querySelector('[data-support-message-id="joined"]')).toBeNull()
    } finally {
      act(() => root.unmount()); client.clear(); rect.mockRestore()
      window.matchMedia = previousMatchMedia
      if (previousAnimate) HTMLElement.prototype.animate = previousAnimate
      else delete (HTMLElement.prototype as Partial<HTMLElement>).animate
    }
  })

  it.each(['realtime', 'pagination'])('preserves a reader in history when a joined row arrives through %s', (arrival) => {
    const history = Array.from({ length: 6 }, (_, index) => ({
      id: `reply-${index}`, client_message_id: `client-${index}`, workspace_id: 'ws-1', conversation_id: 'conv-1', sender_type: 'user' as const,
      content: `Reply ${index}`, is_internal: false, message_type: 'reply', created_at: '2026-09-07T10:00:00Z', updated_at: '2026-09-07T10:00:00Z',
    }))
    const joined = { ...history[0], id: 'joined', client_message_id: '', message_type: 'system', system_event_type: 'teammate_joined',
      metadata: JSON.stringify({ reply_client_message_id: 'client-0' }), content: 'Waqar joined the conversation.' }
    supportHooks.useConversation.mockReturnValue({ isFetched: true, data: { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', created_at: history[0].created_at } })
    const container = document.createElement('div'); document.body.appendChild(container)
    const root = createRoot(container); const client = createTestQueryClient()
    const fetchNextPage = vi.fn()
    let pages = seedSupportMessagePages(history)
    const render = () => {
      supportHooks.useConversationMessages.mockReturnValue({ data: pages, isLoading: false, hasNextPage: arrival === 'pagination', fetchNextPage, isFetchingNextPage: false, isFetchNextPageError: arrival === 'pagination' })
      act(() => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" /></QueryClientProvider>))
      act(() => { vi.runAllTimers() })
    }
    render()
    const viewport = container.querySelector<HTMLElement>('[data-slot="scroll-area-viewport"]')!
    let scrollTop = 200
    const rows = () => [...container.querySelectorAll<HTMLElement>('[data-support-message-id]')]
    Object.defineProperties(viewport, {
      scrollHeight: { configurable: true, get: () => rows().length * 100 },
      clientHeight: { configurable: true, value: 300 },
      scrollTop: { configurable: true, get: () => scrollTop, set: (value) => { scrollTop = Math.max(0, Math.min(value, viewport.scrollHeight - 300)) } },
    })
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function () {
      const rowIndex = rows().indexOf(this)
      const top = rowIndex >= 0 ? rowIndex * 100 - scrollTop : 0
      return { top, bottom: top + (this === viewport ? 300 : 100), left: 0, right: 300, height: this === viewport ? 300 : 100, width: 300, x: 0, y: top, toJSON: () => ({}) }
    })
    try {
      act(() => { viewport.dispatchEvent(new Event('scroll')) })
      const anchor = container.querySelector<HTMLElement>('[data-support-message-id="reply-2"]')!
      const top = anchor.getBoundingClientRect().top
      if (arrival === 'pagination') {
        const button = [...container.querySelectorAll('button')].find((node) => node.textContent?.includes('Load earlier messages'))!
        act(() => button.click())
        expect(fetchNextPage).toHaveBeenCalledOnce()
        pages = { ...pages, pages: [...pages.pages, { data: [joined], has_more: false }], pageParams: [undefined, 'older'] }
      } else pages = appendMessageToNewestPage(pages, joined)
      render()
      expect(anchor.getBoundingClientRect().top).toBe(top)
      expect(scrollTop).toBe(200)
    } finally { act(() => root.unmount()); client.clear(); rect.mockRestore() }
  })


  describe('unavailable and failed conversations', () => {
    const renderThread = async (props: Partial<Parameters<typeof MessageThread>[0]> = {}) => {
      const container = document.createElement('div')
      document.body.appendChild(container)
      const root = createRoot(container)
      const client = createTestQueryClient()
      await act(async () => root.render(<QueryClientProvider client={client}><MessageThread workspaceId="ws-1" conversationId="conv-1" {...props} /></QueryClientProvider>))
      return { container, unmount: () => { act(() => root.unmount()); client.clear() } }
    }
    const buttonNamed = (container: HTMLElement, name: string) => [...container.querySelectorAll('button')].find((node) => node.textContent?.trim() === name)
    const conversation = { id: 'conv-1', workspace_id: 'ws-1', status: 'open', source: 'widget', subject: 'Secret subject', display_id: 7 }

    it.each([
      ['missing (404)', 404],
      ['denied (403)', 403],
    ])('shows the same unavailable state for a %s conversation and hides cached content', async (_label, status) => {
      const onBackToInbox = vi.fn()
      // A refetch after denial keeps stale data in the query; it must not render.
      supportHooks.useConversation.mockReturnValue({ data: conversation, isFetched: true, error: new SupportConversationLoadError('conversation not found', status), refetch: vi.fn() })
      supportHooks.useConversationMessages.mockReturnValue({ data: seedSupportMessagePages([{ id: 'm1', conversation_id: 'conv-1', sender_type: 'customer', content: 'Cached secret', is_internal: false, created_at: '2026-09-10T12:00:00Z' }] as never), isLoading: false })
      const { container, unmount } = await renderThread({ onBackToInbox })
      try {
        expect(container.textContent).toContain('Conversation unavailable')
        expect(container.textContent).toContain('You may not have access to this conversation, or it may no longer exist')
        expect(container.textContent).not.toContain('Secret subject')
        expect(container.textContent).not.toContain('Cached secret')
        expect(container.textContent).not.toContain('No messages yet')
        expect(container.textContent).not.toContain('Select a conversation')
        expect(container.querySelector('[data-support-reply-composer]')).toBeNull()
        expect(buttonNamed(container, 'Retry')).toBeUndefined()
        act(() => buttonNamed(container, 'Back to inbox')!.click())
        expect(onBackToInbox).toHaveBeenCalledOnce()
      } finally { unmount() }
    })

    it('shows the unavailable state in the mobile sheet with a back action', async () => {
      supportHooks.useConversation.mockReturnValue({ data: undefined, isFetched: true, error: new SupportConversationLoadError('conversation not found', 404), refetch: vi.fn() })
      const { container, unmount } = await renderThread({ presentation: 'mobile-sheet', onBackToInbox: vi.fn() })
      try {
        expect(container.querySelector('[aria-label="Return to Inbox"]')).toBeTruthy()
        expect(buttonNamed(container, 'Back to inbox')).toBeTruthy()
        expect(container.textContent).toContain('Conversation unavailable')
      } finally { unmount() }
    })

    it('shows a retryable load error for a server or network failure, never raw error text', async () => {
      const refetch = vi.fn()
      supportHooks.useConversation.mockReturnValue({ data: undefined, isFetched: true, error: new SupportConversationLoadError('pq: connection refused', 500), refetch })
      const { container, unmount } = await renderThread({ onBackToInbox: vi.fn() })
      try {
        expect(container.textContent).toContain("Couldn't load this conversation")
        expect(container.textContent).not.toContain('pq:')
        expect(container.textContent).not.toContain('Conversation unavailable')
        expect(buttonNamed(container, 'Back to inbox')).toBeTruthy()
        act(() => buttonNamed(container, 'Retry')!.click())
        expect(refetch).toHaveBeenCalledOnce()
      } finally { unmount() }
    })

    it('keeps the initial loading state distinct from errors', async () => {
      supportHooks.useConversation.mockReturnValue({ data: undefined, isFetched: false, isFetching: true })
      const { container, unmount } = await renderThread()
      try {
        expect(container.querySelector('[data-testid="support-thread-header-skeleton"]')).toBeTruthy()
        expect(container.textContent).not.toContain('Conversation unavailable')
        expect(container.textContent).not.toContain("Couldn't load")
      } finally { unmount() }
    })

    it('shows a history load error instead of an empty history when messages fail', async () => {
      const refetch = vi.fn()
      supportHooks.useConversation.mockReturnValue({ data: conversation, isFetched: true })
      supportHooks.useConversationMessages.mockReturnValue({ data: undefined, isLoading: false, isError: true, refetch })
      const { container, unmount } = await renderThread()
      try {
        expect(container.textContent).toContain("Couldn't load messages")
        expect(container.textContent).not.toContain('No messages yet')
        act(() => buttonNamed(container, 'Retry')!.click())
        expect(refetch).toHaveBeenCalledOnce()
      } finally { unmount() }
    })

    it('keeps the normal empty history for a loaded thread with no messages', async () => {
      supportHooks.useConversation.mockReturnValue({ data: conversation, isFetched: true })
      supportHooks.useConversationMessages.mockReturnValue({ data: seedSupportMessagePages([]), isLoading: false, isError: false })
      const { container, unmount } = await renderThread()
      try {
        expect(container.textContent).toContain('No messages yet')
        expect(container.textContent).not.toContain("Couldn't load")
      } finally { unmount() }
    })

    it('reserves the select-a-conversation prompt for no conversation ID', async () => {
      const { container, unmount } = await renderThread({ conversationId: null })
      try {
        expect(container.textContent).toContain('Select a conversation')
      } finally { unmount() }
    })
  })
})
