// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { SidebarProvider } from '@/components/ui/sidebar'
import { TooltipProvider } from '@/components/ui/tooltip'
import { SupportRailNav } from '../SupportRailNav'
import type { SupportInboxView, SupportInboxViewCount } from '@/lib/pmTypes'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  })),
})

function renderSupportRail({
  snoozedTotal = 0,
  customViews = [],
  customViewCounts = {},
  canManageSettings = false,
  showCustomViews = true,
  onCreateCustomView = vi.fn(),
  pathname = '/w/test-docs/support',
  onNavigate = vi.fn(),
}: {
  snoozedTotal?: number
  customViews?: SupportInboxView[]
  customViewCounts?: Record<string, SupportInboxViewCount>
  canManageSettings?: boolean
  showCustomViews?: boolean
  onCreateCustomView?: () => void
  pathname?: string
  onNavigate?: (path: string) => void
} = {}) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)

  act(() => {
    root.render(
      <TooltipProvider>
        <SidebarProvider>
          <SupportRailNav
            navFilter="inbox"
            selectedMailboxId="mailbox-test"
            activeCustomViewId={null}
            unreadStats={{
              inbox: 1,
              mine: 4,
              waiting: 0,
              ai_active: 0,
              inbox_total: 2,
              mine_total: 8,
              waiting_total: 0,
              ai_active_total: 0,
              total: 1,
              my_inbox: 0,
              unassigned: 0,
            }}
            inboxUnreadStats={{
              inbox: 2,
              mine: 0,
              waiting: 0,
              ai_active: 0,
              inbox_total: 9,
              mine_total: 0,
              waiting_total: 0,
              ai_active_total: 0,
              total: 2,
              my_inbox: 0,
              unassigned: 0,
              inbox_needs_human_reply: 3,
            }}
            globalUnreadStats={{
              inbox: 3,
              mine: 1,
              waiting: 0,
              ai_active: 1,
              inbox_total: 5,
              mine_total: 2,
              waiting_total: 0,
              snoozed_total: snoozedTotal,
              ai_active_total: 4,
              total: 3,
              my_inbox: 1,
              unassigned: 1,
              mine_needs_human_reply: 1,
            }}
            inboxScopes={{
              mailboxes: [
                {
                  id: 'mailbox-test',
                  name: 'Test',
                  total_count: 6,
                  unread_count: 1,
                  needs_human_reply_count: 0,
                },
              ],
            }}
            customViews={customViews}
            customViewCounts={customViewCounts}
            canManageSettings={canManageSettings}
            showCustomViews={showCustomViews}
            wsSlug="test-docs"
            pathname={pathname}
            onNavFilterChange={vi.fn()}
            onMailboxSelect={vi.fn()}
            onCustomViewSelect={vi.fn()}
            onEditCustomView={vi.fn()}
            onDeleteCustomView={vi.fn()}
            onCreateCustomView={onCreateCustomView}
            onCreateMailbox={vi.fn()}
            onEditMailbox={vi.fn()}
            onArchiveMailbox={vi.fn()}
            onNavigate={onNavigate}
          />
        </SidebarProvider>
      </TooltipProvider>,
    )
  })

  return {
    container,
    cleanup: () => {
      act(() => root.unmount())
      container.remove()
    },
  }
}

function buttonByText(container: HTMLElement, text: string) {
  return Array.from(container.querySelectorAll('button')).find((button) =>
    button.textContent?.includes(text),
  ) as HTMLButtonElement | undefined
}

describe('SupportRailNav', () => {
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('keeps team inbox active without scoping the AI handling badge', () => {
    const rendered = renderSupportRail()

    expect(buttonByText(rendered.container, 'Inbox')?.dataset.active).toBe('false')
    expect(buttonByText(rendered.container, 'Test')?.dataset.active).toBe('true')

    const aiHandling = buttonByText(rendered.container, 'AI Handling')
    expect(aiHandling?.textContent).toContain('4')
    expect(aiHandling?.textContent).not.toContain('1')
    expect(aiHandling?.querySelector('[data-slot="support-unread-dot"]')).toBeNull()
    expect(aiHandling?.querySelector('[data-slot="support-total-count"]')?.textContent).toBe('4')

    rendered.cleanup()
  })

  it('shows open totals for the shared Inbox, global Mine and each team inbox', () => {
    const rendered = renderSupportRail()
    const count = (label: string) =>
      buttonByText(rendered.container, label)?.querySelector('[data-slot="support-total-count"]')?.textContent

    expect(count('Inbox')).toBe('9')
    expect(count('Mine')).toBe('2')
    expect(count('Test')).toBe('6')
    expect(buttonByText(rendered.container, 'Inbox')?.getAttribute('aria-description')).toBeNull()

    rendered.cleanup()
  })

  it('shows the global Snoozed total without an unread dot while in a team inbox', () => {
    const rendered = renderSupportRail({ snoozedTotal: 7 })
    const snoozed = buttonByText(rendered.container, 'Snoozed')
    expect(snoozed?.querySelector('[data-slot="support-total-count"]')?.textContent).toBe('7')
    expect(snoozed?.querySelector('[data-slot="support-unread-dot"]')).toBeNull()
    rendered.cleanup()
  })

  it('hides the count when no conversations are snoozed', () => {
    const rendered = renderSupportRail()
    expect(buttonByText(rendered.container, 'Snoozed')?.querySelector('[data-slot="support-total-count"]')).toBeNull()
    rendered.cleanup()
  })

  it('shows red dots from personal unread counts rather than team reply state', () => {
    const rendered = renderSupportRail()

    expect(buttonByText(rendered.container, 'Inbox')?.querySelector('[data-slot="support-unread-dot"]')).toBeTruthy()
    expect(buttonByText(rendered.container, 'Mine')?.querySelector('[data-slot="support-unread-dot"]')).toBeTruthy()
    expect(buttonByText(rendered.container, 'Test')?.querySelector('[data-slot="support-unread-dot"]')).toBeTruthy()

    rendered.cleanup()
  })

  it('links to support reports and marks it active on the reports page', () => {
    const onNavigate = vi.fn()
    const { container, cleanup } = renderSupportRail({ onNavigate, pathname: '/w/test-docs/support/reports' })
    const reports = buttonByText(container, 'Reports')
    expect(reports?.getAttribute('data-active')).toBe('true')
    expect(buttonByText(container, 'Inbox')?.getAttribute('data-active')).not.toBe('true')
    act(() => reports?.click())
    expect(onNavigate).toHaveBeenCalledWith('/w/test-docs/support/reports')
    cleanup()
  })

  it('does not expose support global search as a sidebar list item', () => {
    const rendered = renderSupportRail()

    expect(buttonByText(rendered.container, 'Search')).toBeUndefined()

    rendered.cleanup()
  })

  it('shows custom views below team inboxes', () => {
    const rendered = renderSupportRail({
      customViews: [
        {
          id: 'view-1',
          workspace_id: 'ws-1',
          name: 'Escalations',
          filters: {},
          is_shared: false,
          view_type: 'custom',
          created_by: 'user-1',
          created_at: '2026-05-04T00:00:00Z',
          updated_at: '2026-05-04T00:00:00Z',
        },
      ],
    })

    const text = rendered.container.textContent ?? ''
    expect(text.indexOf('Team Inboxes')).toBeGreaterThan(-1)
    expect(text.indexOf('Custom views')).toBeGreaterThan(-1)
    expect(text.indexOf('Custom views')).toBeGreaterThan(text.indexOf('Team Inboxes'))

    rendered.cleanup()
  })

  it('offers custom view creation in the sidebar before any views exist', () => {
    const onCreateCustomView = vi.fn()
    const rendered = renderSupportRail({ onCreateCustomView })

    const text = rendered.container.textContent ?? ''
    expect(text.indexOf('Custom views')).toBeGreaterThan(text.indexOf('Team Inboxes'))
    const createAction = rendered.container.querySelector('[aria-label="Create custom view"]') as HTMLButtonElement
    const emptyAction = buttonByText(rendered.container, 'Create a view')
    expect(createAction).toBeTruthy()
    expect(emptyAction).toBeTruthy()

    act(() => createAction.click())
    act(() => emptyAction?.click())
    expect(onCreateCustomView).toHaveBeenCalledTimes(2)

    rendered.cleanup()
  })

  it('hides web-only custom views when disabled for desktop', () => {
    const rendered = renderSupportRail({ showCustomViews: false })

    expect(rendered.container.textContent).not.toContain('Custom views')
    expect(buttonByText(rendered.container, 'Create a view')).toBeUndefined()

    rendered.cleanup()
  })

  it('shows custom view workload count and unread dot', () => {
    const rendered = renderSupportRail({
      customViews: [
        {
          id: 'view-1',
          workspace_id: 'ws-1',
          name: 'Escalations',
          filters: {},
          is_shared: false,
          view_type: 'custom',
          created_by: 'user-1',
          created_at: '2026-05-04T00:00:00Z',
          updated_at: '2026-05-04T00:00:00Z',
        },
      ],
      customViewCounts: {
        'view-1': {
          view_id: 'view-1',
          total_count: 7,
          unread_count: 2,
        },
      },
    })

    const customView = buttonByText(rendered.container, 'Escalations')
    expect(customView?.textContent).toContain('7')
    expect(customView?.querySelector('[data-slot="support-unread-dot"]')).toBeTruthy()

    rendered.cleanup()
  })

  it('uses a shared trailing slot for team inbox counts', () => {
    const rendered = renderSupportRail({ canManageSettings: true })

    const teamInbox = buttonByText(rendered.container, 'Test')
    const teamCountSlot = teamInbox?.querySelector('[data-slot="support-total-count"]')?.parentElement
    const inboxCountSlot = buttonByText(rendered.container, 'Inbox')
      ?.querySelector('[data-slot="support-total-count"]')
      ?.parentElement

    expect(inboxCountSlot?.className).toContain('min-w-4')
    expect(inboxCountSlot?.className).toContain('justify-center')
    expect(teamCountSlot?.className).toContain('min-w-4')
    expect(teamCountSlot?.className).toContain('justify-center')

    rendered.cleanup()
  })

  it('matches the Docs and PM sidebar plus button styling', () => {
    const rendered = renderSupportRail({ canManageSettings: true })

    const createAction = rendered.container.querySelector('[data-slot="support-create-team-inbox-action"]')
    const createIcon = createAction?.querySelector('svg')

    expect(createAction?.className).toContain('group/plus')
    expect(createAction?.className).toContain('-mr-0.5')
    expect(createAction?.className).toContain('h-5')
    expect(createAction?.className).toContain('w-5')
    expect(createAction?.className).toContain('hover:bg-muted')
    expect(createIcon?.className.baseVal).toContain('h-3')
    expect(createIcon?.className.baseVal).toContain('w-3')
    expect(createIcon?.className.baseVal).toContain('group-hover/plus:text-foreground')

    rendered.cleanup()
  })

  it('keeps the action footer in sidebar flow instead of overlaying the trial banner', () => {
    const rendered = renderSupportRail()
    const footer = rendered.container.querySelector('.support-bottom-bar')

    expect(footer?.classList.contains('sticky')).toBe(true)
    expect(footer?.classList.contains('fixed')).toBe(false)
    expect(footer?.classList.contains('mt-auto')).toBe(true)

    rendered.cleanup()
  })
})
