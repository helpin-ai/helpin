// @vitest-environment jsdom
import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ reactivateBounce: vi.fn(), webhookEvent: vi.fn(), emailPauses: vi.fn(), restoreEmail: vi.fn() }))
vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push: vi.fn() } }) }))
vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return { ...actual, adminApi: { ...actual.adminApi, ...api } }
})

import { adminKeys } from '../hooks/useAdmin'
import { EmailDiagnosticsPage, WebhookEventDetailPage } from '../pages/EmailOpsPages'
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

it('requires email operations write access and a reason to restore a specific pause', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  client.setQueryData(adminKeys.me(), { permissions: ['admin.email_ops.read'] })
  client.setQueryData(adminKeys.emailDiagnostics(), { config: {}, recent_emails: [], recent_webhooks: [] })
  client.setQueryData(adminKeys.emailPauses(), [
    { id: 'pause-1', workspace_name: 'Acme', created_at: '2026-12-17T10:00:00Z', reason: 'burst', burst: 5 },
  ])
  const view = render(<QueryClientProvider client={client}><EmailDiagnosticsPage /></QueryClientProvider>)
  try {
    expect(document.body.textContent).toContain('5 hard bounces in 10 minutes')
    expect(button('Restore sending')).toBeUndefined()
    act(() => { client.setQueryData(adminKeys.me(), { permissions: ['admin.email_ops.write'] }) })
    await flush()
    act(() => button('Restore sending')!.click())
    expect(document.body.textContent).toContain('Blocked addresses stay blocked')
    const confirm = () => document.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')
    expect(confirm()?.disabled).toBe(true)
    api.restoreEmail.mockResolvedValue({ status: 'restored' })
    api.emailPauses.mockResolvedValue([])
    typeInto(document.body.querySelector('textarea'), 'Checked sender history')
    await act(async () => { confirm()!.click() })
    await flush()
    expect(api.restoreEmail).toHaveBeenCalledWith('pause-1', 'Checked sender history')
    expect(api.emailPauses).toHaveBeenCalledOnce()
  } finally { view.unmount() }
})
