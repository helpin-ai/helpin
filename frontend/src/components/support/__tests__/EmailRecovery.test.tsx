// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'

import { EmailRecovery } from '../emailDeliveryHistory'

const post = vi.hoisted(() => vi.fn())
const widget = vi.hoisted(() => ({ show: vi.fn(), open: vi.fn() }))
vi.mock('@/lib/helpin', () => ({ helpinClient: widget }))
vi.mock('@edition/config', () => ({ defaultSupportWidgetKey: 'cloud' }))
vi.mock('@/lib/api', () => ({ api: { post } }))
;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

it('keeps the provider error in the dialog and rechecks the same block without sending', async () => {
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  const client = new QueryClient()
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
  const error = 'We couldn’t verify this hard bounce. The address is still blocked.'
  post
    .mockResolvedValueOnce({ error, code: 'email_provider_suppressed', data: null })
    .mockResolvedValueOnce({ error, code: 'email_provider_check_failed', data: null })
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
    expect(dialog()?.textContent).not.toContain('Postmark')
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
