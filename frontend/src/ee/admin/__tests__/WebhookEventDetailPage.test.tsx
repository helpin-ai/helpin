// @vitest-environment jsdom
import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ reactivateBounce: vi.fn(), webhookEvent: vi.fn() }))
vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push: vi.fn() } }) }))
vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return { ...actual, adminApi: { ...actual.adminApi, ...api } }
})

import { adminKeys } from '../hooks/useAdmin'
import { WebhookEventDetailPage } from '../pages/EmailOpsPages'
import { button, flush, render, typeInto } from './testUtils'

const event = { id: 'b1', provider: 'postmark', event_type: 'bounce', raw_payload: '{}' }
const address = 'billing@example.com'
function renderEvent(write: boolean, eligible: boolean) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  client.setQueryData(adminKeys.me(), {
    permissions: [write ? 'admin.email_ops.write' : 'admin.email_ops.read'],
  })
  client.setQueryData(adminKeys.webhookEvent(event.id), {
    ...event,
    reactivation_address: eligible ? address : undefined,
  })
  return render(
    <QueryClientProvider client={client}>
      <WebhookEventDetailPage eventId={event.id} />
    </QueryClientProvider>,
  )
}

describe('Postmark reactivation', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    vi.clearAllMocks()
  })

  it('only offers the action for eligible events and authorized operators', () => {
    for (const [write, eligible] of [
      [false, true],
      [true, false],
    ]) {
      const view = renderEvent(write, eligible)
      expect(button('Reactivate in Postmark')).toBeUndefined()
      view.unmount()
    }
  })

  it('explains the shared impact and submits the event and confirmed address with a reason', async () => {
    api.reactivateBounce.mockResolvedValue({ status: 'active' })
    api.webhookEvent.mockResolvedValue(event)
    const view = renderEvent(true, true)
    act(() => button('Reactivate in Postmark')!.click())
    expect(document.body.textContent).toContain(address)
    expect(document.body.textContent).toContain('all workspaces sharing this stream')
    expect(button('Reactivate')?.disabled).toBe(true)
    typeInto(document.body.querySelector('textarea'), 'Verified mailbox')
    await act(async () => {
      button('Reactivate')!.click()
    })
    await flush()
    expect(api.reactivateBounce).toHaveBeenCalledWith(event.id, 'Verified mailbox', address)
    expect(api.webhookEvent).toHaveBeenCalledWith(event.id)
    view.unmount()
  })
})
