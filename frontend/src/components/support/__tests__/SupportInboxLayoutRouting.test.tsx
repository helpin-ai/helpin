// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { SupportConversationLoadError } from '@/lib/supportConversationError'
import { useSupportInboxStore } from '@/stores/supportInboxStore'
import { useWorkspaceStore } from '@/stores/workspaceStore'
import { SupportInboxLayout } from '../SupportInboxLayout'

type Conversation = { id: string; mailbox_id: string | null; status?: string }
type Lookup = { data?: Conversation; error?: Error; isFetching?: boolean }
type ConversationRoute = { conversationId?: string; search: Record<string, unknown>; hash?: string }

const harness = vi.hoisted(() => ({
  route: { search: {} } as ConversationRoute,
  lookups: new Map<string, { data?: unknown; error?: Error }>(),
  scopes: { data: undefined as unknown, isFetched: false },
  health: { paused: false, can_review: false },
  navigate: vi.fn(),
  mailboxes: vi.fn(),
  newDialog: vi.fn(),
  teamDialog: vi.fn(),
  width: 1000,
  threads: [] as { conversationId: string | null; onBackToInbox?: () => void }[],
  views: { data: [] as unknown[] },
}))

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => harness.navigate,
  useLocation: () => ({ pathname: '/w/acme/support', search: harness.route.search, hash: harness.route.hash }),
  useSearch: () => harness.route.search,
  useParams: () => ({ conversationId: harness.route.conversationId }),
}))

vi.mock('../emailHealth', async (importOriginal) => ({
  ...await importOriginal<typeof import('../emailHealth')>(),
  useEmailHealth: () => ({ data: harness.health }),
}))

vi.mock('@/hooks/queries/useSupport', () => ({
  useConversation: (_workspaceId: string, id: string | null) => (id ? harness.lookups.get(id) ?? {} : {}),
  useInboxScopes: () => harness.scopes,
  useSupportMailboxes: harness.mailboxes,
  useSupportRoutingUsage: () => ({ data: undefined }),
  // Stable like real query data, so the route sync effect does not rerun every render.
  useSupportInboxViews: () => harness.views,
}))

vi.mock('@/hooks/queries', () => ({
  useWorkspaceAccess: () => ({ data: { permissions: ['support.read'] } }),
  usePermissions: () => ({ isAdmin: false }),
}))
vi.mock('@/hooks/useNotificationView', () => ({ useNotificationView: () => undefined }))
vi.mock('@/hooks/useSupportInboxShortcuts', () => ({ useSupportInboxShortcuts: () => undefined }))
vi.mock('@/hooks/use-min-width', () => ({ useMinWidth: (width: number) => width <= harness.width }))
vi.mock('../ConversationList', () => ({ ConversationList: () => <div data-testid="list" /> }))
vi.mock('../MessageThread', () => ({
  MessageThread: (props: { conversationId: string | null; onBackToInbox?: () => void }) => {
    harness.threads.push(props)
    return <div data-testid="thread" data-conversation-id={props.conversationId ?? ''} />
  },
}))
vi.mock('../NewConversationDialog', () => ({ NewConversationDialog: harness.newDialog }))
vi.mock('../SupportShortcutsDialog', () => ({ SupportShortcutsDialog: () => null }))
vi.mock('../TeamInboxDialog', () => ({ TeamInboxDialog: harness.teamDialog }))
vi.mock('@/components/ui/sheet', () => ({
  Sheet: ({ open }: { open: boolean }) => open ? <div data-testid="mobile-sheet" /> : null,
  SheetContent: () => null,
  SheetTitle: () => null,
  SheetDescription: () => null,
}))

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const selectable = { data: { shared_inbox: { id: 'shared' }, mailboxes: [{ id: 'billing', active: true }, { id: 'sales', active: true }] }, isFetched: true }

function setLookup(id: string, lookup: Lookup) {
  harness.lookups.set(id, lookup)
}

function correctionCalls() {
  return harness.navigate.mock.calls.map(([options]) => options).filter((options) => options.to === '/w/$slug/support/$conversationId')
}

describe('SupportInboxLayout routed conversation context', () => {
  let container: HTMLDivElement
  let root: Root

  const render = () => act(() => root.render(<SupportInboxLayout />))
  // Apply a replace navigation to the mocked route, as the router would.
  const followNavigation = () => {
    const last = harness.navigate.mock.calls.at(-1)?.[0]
    harness.route = { conversationId: last.params.conversationId, search: last.search ?? {}, hash: last.hash }
    render()
  }

  it('keeps the inbox open while email is paused and clears the banner on recovery', () => {
    harness.health = { paused: true, can_review: false }
    render()
    expect(container.textContent).toContain('Outgoing email temporarily paused')
    expect(container.querySelector('[data-testid="list"]')).toBeTruthy()
    harness.health = { paused: false, can_review: false }
    render()
    expect(container.textContent).not.toContain('Outgoing email temporarily paused')
  })

  beforeEach(() => {
    harness.health = { paused: false, can_review: false }
    harness.route = { conversationId: undefined, search: {} }
    harness.lookups.clear()
    harness.scopes = selectable
    harness.navigate.mockReset()
    harness.width = 1000
    harness.mailboxes.mockReset().mockReturnValue({ data: [] })
    harness.teamDialog.mockReset().mockReturnValue(null)
    harness.newDialog.mockReset().mockReturnValue(null)
    useSupportInboxStore.setState({ createDialogOpen: false, teamInboxDialogOpen: false, editMailboxId: null })
    harness.threads = []
    useWorkspaceStore.setState({ currentWorkspace: { id: 'ws-1', name: 'Acme', slug: 'acme' } } as never)
    useSupportInboxStore.setState({ selectedConversationId: null, selectedMailboxId: 'all', navFilter: 'inbox', activeCustomViewId: null })
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
  })

  afterEach(() => {
    act(() => root.unmount())
    container.remove()
  })

  it('only mounts requested dialogs and never treats a pending edit as a new inbox', () => {
    render()
    expect(harness.mailboxes).toHaveBeenLastCalledWith('')
    expect(harness.newDialog).not.toHaveBeenCalled()
    expect(harness.teamDialog).not.toHaveBeenCalled()
    act(() => useSupportInboxStore.getState().setCreateDialogOpen(true))
    expect(harness.newDialog).toHaveBeenCalled()
    harness.mailboxes.mockReturnValue({ isPending: true })
    act(() => useSupportInboxStore.setState({ createDialogOpen: false, editMailboxId: 'billing', teamInboxDialogOpen: true }))
    expect(harness.mailboxes).toHaveBeenLastCalledWith('ws-1')
    expect(harness.teamDialog).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('Loading inbox')
    harness.mailboxes.mockReturnValue({ data: [] })
    render()
    expect(harness.teamDialog).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('Inbox unavailable')
    harness.mailboxes.mockReturnValue({ data: [{ id: 'billing', name: 'Billing' }] })
    render()
    expect(harness.teamDialog.mock.calls.at(-1)?.[0].mailbox.id).toBe('billing')
  })

  it('keeps the inbox retry accessible on resize and shows the conversation again after closing', () => {
    harness.route = { conversationId: 'conv-1', search: {} }
    useSupportInboxStore.setState({ editMailboxId: 'billing', teamInboxDialogOpen: true })
    render()
    harness.width = 390
    render()
    expect(document.body.textContent).toContain('Inbox unavailable')
    expect(container.querySelector('[data-testid="mobile-sheet"]')).toBeNull()
    act(() => useSupportInboxStore.getState().setTeamInboxDialogOpen(false))
    expect(container.querySelector('[data-testid="mobile-sheet"]')).not.toBeNull()
  })

  it('keeps a bare link open after the conversation moved, even with a stale persisted inbox', () => {
    useSupportInboxStore.setState({ selectedMailboxId: 'billing' })
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-1', search: {} }
    render()

    expect(useSupportInboxStore.getState().selectedConversationId).toBe('conv-1')
    expect(useSupportInboxStore.getState().selectedMailboxId).toBe('all')
    expect(correctionCalls()).toEqual([])
    expect(harness.navigate.mock.calls.some(([options]) => options.to === '/w/$slug/support')).toBe(false)
  })

  it.each([{}, { view: 'team', team_inbox: 'billing' }])('opens a linked spam conversation in Spam with its message anchor (%j)', (search) => {
    const hash = 'message-a0000000-0000-4000-8000-000000000001'
    harness.scopes = { data: undefined, isFetched: false }
    harness.route = { conversationId: 'conv-1', search, hash }
    render()
    expect(harness.navigate).not.toHaveBeenCalled()

    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales', status: 'spam' } })
    render()
    expect(correctionCalls()).toEqual([{
      to: '/w/$slug/support/$conversationId',
      params: { slug: 'acme', conversationId: 'conv-1' },
      search: { view: 'spam' }, hash, replace: true,
    }])
    followNavigation()
    expect(useSupportInboxStore.getState()).toMatchObject({
      navFilter: 'spam', selectedMailboxId: 'all', selectedConversationId: 'conv-1',
      conversationListFilters: { states: ['spam'] },
    })
    expect(correctionCalls()).toHaveLength(1)
  })

  it('rechecks the same link after leaving the thread and refreshing cached details', () => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: null, status: 'open' } })
    harness.route = { conversationId: 'conv-1', search: {} }
    render()
    harness.route = { search: {} }
    render()
    harness.route = { conversationId: 'conv-1', search: {} }
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: null, status: 'open' }, isFetching: true })
    render()
    expect(correctionCalls()).toEqual([])

    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: null, status: 'spam' } })
    render()
    expect(correctionCalls()).toHaveLength(1)
    followNavigation()
    expect(useSupportInboxStore.getState().navFilter).toBe('spam')
  })

  it('rechecks an Inbox link to a spam conversation already open in another view', () => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: null, status: 'spam' } })
    harness.route = { conversationId: 'conv-1', search: { view: 'custom', custom_view: 'review' } }
    render()
    harness.route = { conversationId: 'conv-1', search: {} }
    render()
    expect(correctionCalls()).toHaveLength(1)
    followNavigation()
    expect(useSupportInboxStore.getState().navFilter).toBe('spam')
  })

  it.each([{ view: 'custom', custom_view: 'review' }, { states: 'spam,open' }, { view: 'spam' }])('retains a chosen view for spam (%j)', (search) => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: null, status: 'spam' } })
    harness.route = { conversationId: 'conv-1', search }
    render()
    expect(correctionCalls()).toEqual([])
    expect(useSupportInboxStore.getState().selectedConversationId).toBe('conv-1')
  })

  it('replaces a stale team_inbox hint with the conversation inbox and keeps the ID', () => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-1', search: { view: 'team', team_inbox: 'billing' } }
    render()

    expect(correctionCalls()).toEqual([{
      to: '/w/$slug/support/$conversationId',
      params: { slug: 'acme', conversationId: 'conv-1' },
      search: { view: 'team', team_inbox: 'sales' },
      replace: true,
    }])
    followNavigation()
    expect(useSupportInboxStore.getState().selectedMailboxId).toBe('sales')
    expect(useSupportInboxStore.getState().selectedConversationId).toBe('conv-1')
    render()
    expect(correctionCalls()).toHaveLength(1)
    expect(harness.navigate.mock.calls.some(([options]) => options.to === '/w/$slug/support')).toBe(false)
  })

  it('treats a legacy inbox hint the same way and drops stale list constraints', () => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-1', search: { inbox: 'billing', mailbox_ids: 'billing', q: 'refund' } }
    render()

    expect(correctionCalls().at(-1)?.search).toEqual({ view: 'team', team_inbox: 'sales' })
  })

  it.each([
    ['is not in the inbox picker', 'hidden'],
    ['has no mailbox', null],
  ])('uses the general inbox when the conversation mailbox %s', (_label, mailboxId) => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: mailboxId } })
    harness.route = { conversationId: 'conv-1', search: { view: 'team', team_inbox: 'billing' } }
    render()

    expect(correctionCalls().at(-1)).toMatchObject({ params: { conversationId: 'conv-1' }, search: {}, replace: true })
    followNavigation()
    expect(useSupportInboxStore.getState().selectedMailboxId).toBe('all')
    expect(useSupportInboxStore.getState().selectedConversationId).toBe('conv-1')
    render()
    expect(correctionCalls()).toHaveLength(1)
  })

  it('waits for the inbox picker before choosing a context', () => {
    harness.scopes = { data: undefined, isFetched: false }
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-1', search: { view: 'team', team_inbox: 'billing' } }
    render()
    expect(correctionCalls()).toEqual([])

    harness.scopes = selectable
    render()
    expect(correctionCalls().at(-1)?.search).toEqual({ view: 'team', team_inbox: 'sales' })
  })

  it('keeps an unavailable conversation selected without revealing a destination or auto-closing', () => {
    // Cached detail from before the denial must not drive a redirect.
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales', status: 'spam' }, error: new SupportConversationLoadError('conversation not found', 404) })
    harness.route = { conversationId: 'conv-1', search: { view: 'team', team_inbox: 'billing' } }
    render()

    expect(harness.navigate).not.toHaveBeenCalled()
    expect(useSupportInboxStore.getState().selectedConversationId).toBe('conv-1')
    expect(harness.threads.at(-1)?.conversationId).toBe('conv-1')
  })

  it('ignores an older lookup for a previous route ID', () => {
    harness.route = { conversationId: 'conv-1', search: { view: 'team', team_inbox: 'billing' } }
    render()
    // conv-1 resolves (in another inbox) only after the route moved to conv-2.
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-2', search: { view: 'team', team_inbox: 'billing' } }
    render()

    expect(correctionCalls()).toEqual([])
    expect(useSupportInboxStore.getState().selectedConversationId).toBe('conv-2')
  })

  it('lets the viewer go back to the inbox from the desktop thread', () => {
    setLookup('conv-1', { error: new SupportConversationLoadError('conversation not found', 404) })
    harness.route = { conversationId: 'conv-1', search: {} }
    render()

    act(() => harness.threads.at(-1)?.onBackToInbox?.())
    expect(useSupportInboxStore.getState().selectedConversationId).toBeNull()
    expect(harness.navigate).toHaveBeenLastCalledWith({ to: '/w/$slug/support', params: { slug: 'acme' }, search: {} })
  })

  it('does not correct an explicit inbox switch or a closed thread', () => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-1', search: {} }
    render()

    act(() => useSupportInboxStore.getState().setSelectedMailboxId('billing'))
    harness.route = { conversationId: undefined, search: { view: 'team', team_inbox: 'billing' } }
    render()

    expect(correctionCalls()).toEqual([])
    expect(useSupportInboxStore.getState().selectedMailboxId).toBe('billing')
    expect(useSupportInboxStore.getState().selectedConversationId).toBeNull()
  })

  it('closes the thread when the open conversation moves out of the selected inbox in-session', () => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-1', search: { view: 'team', team_inbox: 'sales' } }
    render()
    expect(correctionCalls()).toEqual([])

    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'billing' } })
    render()

    expect(correctionCalls()).toEqual([])
    expect(useSupportInboxStore.getState().selectedConversationId).toBeNull()
    expect(harness.navigate.mock.calls.at(-1)?.[0]).toMatchObject({ to: '/w/$slug/support', replace: true })
  })

  it('does not close a corrected link while its navigation is still pending', () => {
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    harness.route = { conversationId: 'conv-1', search: { view: 'team', team_inbox: 'billing' } }
    render()
    expect(correctionCalls()).toHaveLength(1)

    // A refetch lands before the router applies the replace navigation.
    setLookup('conv-1', { data: { id: 'conv-1', mailbox_id: 'sales' } })
    render()
    expect(useSupportInboxStore.getState().selectedConversationId).toBe('conv-1')
    expect(harness.navigate.mock.calls.some(([options]) => options.to === '/w/$slug/support')).toBe(false)
  })
})
