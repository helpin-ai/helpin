// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { DeliveryActivity, EmailRecovery, EmailWarning } from '../emailDeliveryHistory'
import type { EmailAddressState } from '../emailDeliveryState'

const post = vi.hoisted(() => vi.fn())
const widget = vi.hoisted(() => ({ show: vi.fn(), open: vi.fn() }))
vi.mock('@/lib/helpin', () => ({ helpinClient: widget }))
const edition = vi.hoisted(() => ({ defaultSupportWidgetKey: 'cloud' }))
vi.mock('@edition/config', () => edition)
vi.mock('@/lib/api', () => ({ api: { post } }))
;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

it('keeps SMTP diagnostics out of the visible activity and its attributes', () => {
  const host = document.createElement('div')
  const root = createRoot(host)
  const address = 'customer@example.com'
  try {
    act(() =>
      root.render(
        <DeliveryActivity
          scope={{ workspaceId: 'ws', id: 'thread' }}
          messageId="message"
          activity={{
            recipients: [{ address, role: 'To', status: 'bounced', attempt: 'log', can_resend: false }],
            history: [
              {
                id: 'bounce',
                kind: 'bounce',
                reason: 'soft_bounce',
                at: '2026-03-20T13:15:00Z',
                address,
                bounce_details: {
                  type: 'SoftBounce',
                  description: 'Provider description',
                  details: '452 4.2.2 Mailbox full',
                },
              },
            ],
          }}
        />,
      ),
    )
    expect(host.textContent).toContain('Temporary delivery failure')
    expect(host.innerHTML).not.toMatch(/SoftBounce|Provider description|452|Mailbox full/)
  } finally {
    act(() => root.unmount())
  }
})

it('shows sidebar guidance for the current address, edition and bounce history only while blocked', () => {
  const host = document.createElement('div')
  const root = createRoot(host)
  const state: EmailAddressState = {
    address: 'billing@example.com',
    version: 'v1',
    blocked: true,
    reason: 'inactive',
    bounce_count: 0,
    admin_only: false,
    can_unblock: false,
  }
  const warning = (overrides: Partial<EmailAddressState> = {}) => {
    act(() =>
      root.render(
        <TooltipProvider>
          <EmailWarning state={{ ...state, ...overrides }} />
        </TooltipProvider>,
      ),
    )
    return host.querySelector('button')?.getAttribute('aria-label')
  }
  try {
    expect(warning()).toContain('Postmark blocked delivery to this address. Contact Helpin Support.')
    expect(warning({ can_unblock: true })).toContain('Select Unblock email to check again.')
    expect(warning({ admin_only: true })).toContain('Repeated delivery block · Admin only')
    edition.defaultSupportWidgetKey = ''
    expect(warning()).toContain('Contact your server administrator.')
    expect(warning({ reason: 'hard_bounce', bounce_count: 2, admin_only: true })).toContain(
      '2 hard bounces · Admin only',
    )
    expect(warning({ reason: undefined })).toBe('Email blocked')
    expect(warning({ blocked: false })).toBeUndefined()
  } finally {
    edition.defaultSupportWidgetKey = 'cloud'
    act(() => root.unmount())
  }
})

it('explains unavailable actions on focus and tap without making a delivery request', async () => {
  post.mockClear()
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  const client = new QueryClient()
  const state: EmailAddressState = {
    address: 'billing@example.com',
    version: 'v1',
    blocked: true,
    reason: 'hard_bounce',
    bounce_count: 1,
    admin_only: false,
    can_unblock: false,
  }
  const render = (overrides: Partial<EmailAddressState>, crm = false) => {
    act(() =>
      root.render(
        <QueryClientProvider client={client}>
          <TooltipProvider>
            <EmailRecovery
              scope={{ workspaceId: 'ws', id: 'target', crm }}
              state={{ ...state, ...overrides }}
            />
          </TooltipProvider>
        </QueryClientProvider>,
      ),
    )
    return host.querySelector('button')!
  }
  try {
    const trigger = render({ unblock_disabled_reason: 'edit_required' })
    expect(trigger.textContent).toBe('Unblock email')
    await act(async () => trigger.focus())
    const hint = () => document.querySelector('[role="tooltip"]')?.textContent
    expect(hint()).toContain('edit access in Support')
    await act(async () => trigger.blur())
    expect(hint()).toBeUndefined()
    await act(async () => trigger.click())
    expect(hint()).toContain('edit access in Support')
    render({ unblock_disabled_reason: 'edit_required' }, true)
    expect(hint()).toContain('edit access in CRM')
    const reasons = {
      unsubscribed: 'opted out',
      spam: 'marked as spam',
      unconfirmed_recipient: 'Confirm the primary recipient',
      manual: 'blocked manually',
      complaint: 'spam complaint',
      inactive: 'Postmark blocked delivery to this address',
      unverified: 'can’t verify this block',
      not_configured: 'Postmark isn’t configured for email replies',
    } as const
    for (const reason of Object.keys(reasons) as (keyof typeof reasons)[]) {
      render({ unblock_disabled_reason: reason })
      expect(hint()).toContain(reasons[reason])
    }
    const repeated = { admin_only: true, bounce_count: 2 }
    render({ ...repeated, unblock_disabled_reason: 'admin_required' })
    expect(hint()).toContain('Admin only · 2 hard bounces')
    render({ ...repeated, unblock_disabled_reason: 'not_configured' })
    expect(hint()).toContain('Contact Helpin Support.')
    expect(hint()).not.toContain('Admin only')
    edition.defaultSupportWidgetKey = ''
    render({ unblock_disabled_reason: 'not_configured' })
    expect(hint()).toContain('Contact your server administrator.')
    expect(hint()).not.toContain('Helpin Support')
    render({ reason: 'legacy' })
    expect(hint()).toContain('can’t verify this block')
    expect(document.querySelector('[role="dialog"]')).toBeNull()
    expect(post).not.toHaveBeenCalled()
  } finally {
    edition.defaultSupportWidgetKey = 'cloud'
    act(() => root.unmount())
    client.clear()
    host.remove()
    vi.unstubAllGlobals()
  }
})

it.each([
  ['postmark_manual_block', 'A manual block in Postmark needs review.', true],
  ['postmark_spam_complaint', 'Postmark recorded a spam complaint.', false],
])('keeps %s blocked without inviting a retry', async (code, error, review) => {
  post.mockReset().mockResolvedValueOnce({ code, error, data: null })
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  const client = new QueryClient()
  const state = {
    address: 'billing@example.com',
    version: 'v1',
    blocked: true,
    reason: 'inactive',
    admin_only: false,
    bounce_count: 0,
    can_unblock: true,
  }
  const dialog = () => document.querySelector('[role="dialog"]')!
  try {
    act(() =>
      root.render(
        <QueryClientProvider client={client}>
          <EmailRecovery scope={{ workspaceId: 'ws', id: 'thread' }} state={state} origin="draft" />
        </QueryClientProvider>,
      ),
    )
    act(() => host.querySelector('button')!.click())
    expect(dialog().textContent).toContain('We’ll check with Postmark first.')
    expect(dialog().textContent).toContain('Unblocking won’t send your draft.')
    act(() => dialog().querySelector('input')!.click())
    await act(async () => {
      Array.from(dialog().querySelectorAll('button'))
        .find((b) => b.textContent === 'Unblock email')!
        .click()
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
    expect(dialog().querySelector('[role="alert"]')?.textContent).toContain(error)
    expect(dialog().textContent?.includes('Contact Helpin Support')).toBe(review)
    expect(dialog().textContent).toContain('Email still blocked')
    expect(dialog().textContent).not.toContain('We’ll check with Postmark first.')
    expect(dialog().textContent).not.toContain('Try again')
    expect(dialog().querySelector('input')).toBeNull()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post.mock.calls[0][0]).toBe(
      '/support/inbox/conversations/thread/email-blocks/v1/unblock?workspace_id=ws',
    )
  } finally {
    act(() => root.unmount())
    client.clear()
    host.remove()
  }
})

it('rechecks a Postmark block after a temporary error without sending', async () => {
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  const client = new QueryClient()
  post.mockReset()
  const closeActivity = vi.fn()
  const scope = { workspaceId: 'ws', id: 'contact', crm: true }
  const state = {
    address: 'billing@example.com',
    version: 'v1',
    blocked: true,
    reason: 'hard_bounce',
    bounce_count: 2,
    admin_only: true,
    can_unblock: true,
  }
  const error = 'Postmark still blocks this address. We couldn’t verify a hard bounce for this workspace.'
  post
    .mockResolvedValueOnce({ error, code: 'email_provider_suppressed', data: null })
    .mockResolvedValueOnce({
      error: 'We couldn’t check delivery with Postmark. Try again in a moment.',
      code: 'email_provider_check_failed',
      data: null,
    })
    .mockResolvedValueOnce({ error: null, data: { unblocked: true } })
  const click = async (target: HTMLElement | null | undefined) => {
    expect(target).toBeTruthy()
    await act(async () => {
      target!.click()
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
  const dialog = () => document.querySelector('[role="dialog"]')
  const button = (label: string) =>
    Array.from(dialog()!.querySelectorAll('button')).find((b) => b.textContent === label)
  try {
    act(() =>
      root.render(
        <QueryClientProvider client={client}>
          <EmailRecovery scope={scope} state={state} origin="crm" onContactSupport={closeActivity} />
        </QueryClientProvider>,
      ),
    )
    await click(host.querySelector('button'))
    expect(dialog()?.textContent).toContain('2 hard bounces')
    expect(button('Unblock email')?.disabled).toBe(true)
    await click(dialog()!.querySelector('input'))
    await click(button('Unblock email'))
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(error)
    expect(dialog()?.textContent).toContain('Postmark')
    expect(widget.open).not.toHaveBeenCalled()
    await click(button('Contact Helpin Support'))
    expect(closeActivity).toHaveBeenCalledOnce()
    expect(widget.show).toHaveBeenCalledOnce()
    expect(widget.open).toHaveBeenCalledOnce()
    expect(dialog()).toBeNull()
    expect(post).toHaveBeenCalledTimes(1)
    await click(host.querySelector('button'))
    expect(dialog()?.querySelector('[role="alert"]')).toBeNull()
    await click(dialog()!.querySelector('input'))
    await click(button('Unblock email'))
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(
      'We couldn’t check delivery with Postmark. Try again in a moment.',
    )
    expect(button('Contact Helpin Support')).toBeUndefined()
    await click(button('Try again'))
    expect(dialog()).toBeNull()
    expect(post).toHaveBeenCalledTimes(3)
    expect(post.mock.calls[0][0]).toBe('/crm/contacts/contact/email-blocks/v1/unblock?workspace_id=ws')
    expect(post.mock.calls[2]).toEqual(post.mock.calls[1])
  } finally {
    act(() => root.unmount())
    client.clear()
    host.remove()
  }
})
