// @vitest-environment jsdom
import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ me: vi.fn(), impersonations: vi.fn(), emailQueue: vi.fn(), emailDiagnostics: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push: vi.fn() } }) }))
vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return { ...actual, adminApi: { ...actual.adminApi, ...mocks } }
})

import { EmailDiagnosticsPage, EmailQueuePage } from '../pages/EmailOpsPages'
import { ImpersonationsPage } from '../pages/ImpersonationsPage'
import { render } from './testUtils'

async function renderPage(page: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(<QueryClientProvider client={client}>{page}</QueryClientProvider>)
  // Wait for the queries to settle; a busy test run can take a few ticks.
  for (let i = 0; i < 50 && view.container.textContent?.includes('Loading'); i++) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20))
    })
  }
  return view
}

// The Go handlers send null for empty lists; the pages must still render.
describe('admin pages with empty data', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    vi.clearAllMocks()
  })

  it('shows the empty view-as session list', async () => {
    mocks.me.mockResolvedValue({ permissions: ['admin.impersonate'] })
    mocks.impersonations.mockResolvedValue({ data: [] })
    const { container } = await renderPage(<ImpersonationsPage />)
    expect(container.textContent).toContain('No sessions')
  })

  it('shows an email queue whose entries are null', async () => {
    mocks.emailQueue.mockResolvedValue({ entries: null, total: 0 })
    const { container } = await renderPage(<EmailQueuePage />)
    expect(container.textContent).toContain('0 waiting')
  })

  it('shows diagnostics whose lists are null', async () => {
    mocks.emailDiagnostics.mockResolvedValue({
      config: { app_email_configured: true },
      queue: {},
      inbound_backlog: {},
      recent_logs: null,
      log_counts: null,
      recent_webhooks: null,
    })
    const { container } = await renderPage(<EmailDiagnosticsPage />)
    expect(container.textContent).toContain('Recent webhooks')
  })
})
