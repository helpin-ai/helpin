// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ me: vi.fn(), demos: vi.fn(), push: vi.fn(), signOut: vi.fn(), toastError: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({
  useRouter: () => ({ history: { push: mocks.push } }),
  useRouterState: () => '/users',
  Outlet: () => <div>page content</div>,
}))
vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return { ...actual, adminApi: { ...actual.adminApi, me: mocks.me, demos: mocks.demos, signOut: mocks.signOut } }
})
vi.mock('sonner', () => ({ toast: { error: mocks.toastError, success: vi.fn() } }))

import { AdminLayout } from '../components/AdminLayout'
import { AdminApiError } from '../lib/adminApi'
import { button, flush, render } from './testUtils'

async function renderLayout(permissions: string[], role: string) {
  mocks.me.mockResolvedValue({ user_id: 'op1', email: 'ops@helpin.test', full_name: 'Ops', role, permissions })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={client}>
      <AdminLayout />
    </QueryClientProvider>,
  )
  await vi.waitFor(() => expect(view.container.textContent).toContain('ops@helpin.test'))
  await flush()
  const nav = () => Array.from(view.container.querySelectorAll('nav a')).map((link) => link.textContent)
  return { ...view, nav }
}

describe('AdminLayout', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    Object.values(mocks).forEach((mock) => mock.mockReset())
  })

  it('shows only the sections a support user may open, and the role', async () => {
    const { container, nav, unmount } = await renderLayout(
      ['admin.playground.use', 'admin.users.read', 'admin.users.password_reset', 'admin.impersonate', 'admin.orgs.read', 'admin.audit.read', 'admin.email_ops.read', 'admin.billing.read'],
      'support',
    )
    expect(nav()).toEqual(['Chat Playground', 'Users', 'Organizations', 'Workspaces', 'View-as sessions', 'Audit log', 'Inbound email', 'Email queue', 'Email diagnostics', 'Email webhooks'])
    expect(container.textContent).toContain('ops@helpin.test')
    expect(container.textContent).toContain('support')
    expect(container.textContent).toContain('page content')
    expect(mocks.demos).not.toHaveBeenCalled()
    unmount()
  })

  it('hides Demos when demo provisioning is off', async () => {
    mocks.demos.mockRejectedValue(new AdminApiError(404, 'Demos are not available', 'demos_unavailable'))
    const { nav, unmount } = await renderLayout(['admin.users.read', 'admin.demos.read'], 'operator')
    await vi.waitFor(() => expect(mocks.demos).toHaveBeenCalled())
    await flush()
    expect(nav()).toEqual(['Users'])
    unmount()
  })

  it('shows Demos when provisioning is on', async () => {
    mocks.demos.mockResolvedValue({ data: [] })
    const { nav, unmount } = await renderLayout(['admin.users.read', 'admin.demos.read'], 'operator')
    await vi.waitFor(() => expect(nav()).toEqual(['Users', 'Demos']))
    unmount()
  })

  it('tells a user with no permissions so and renders no page', async () => {
    const { container, nav, unmount } = await renderLayout([], '')
    expect(nav()).toEqual([])
    expect(container.textContent).toContain('Your account has no admin console permissions')
    expect(container.textContent).not.toContain('page content')
    unmount()
  })

  it('stays signed in and says so when sign-out fails, so the operator can retry', async () => {
    mocks.signOut.mockRejectedValueOnce(new AdminApiError(503, 'sign-out failed; your session is still active, try again', 'signout_failed'))
    const { unmount } = await renderLayout(['admin.users.read'], 'operator')
    button('Sign out')!.click()
    await vi.waitFor(() => expect(mocks.toastError).toHaveBeenCalled())
    expect(mocks.push).not.toHaveBeenCalled()

    mocks.signOut.mockResolvedValueOnce(undefined)
    await flush()
    button('Sign out')!.click()
    await vi.waitFor(() => expect(mocks.push).toHaveBeenCalledWith('/sign-in'))
    unmount()
  })

  it('treats an already-expired session as signed out', async () => {
    mocks.signOut.mockRejectedValueOnce(new AdminApiError(401, 'invalid or expired token', 'session_invalid'))
    const { unmount } = await renderLayout(['admin.users.read'], 'operator')
    button('Sign out')!.click()
    await vi.waitFor(() => expect(mocks.push).toHaveBeenCalledWith('/sign-in'))
    expect(mocks.toastError).not.toHaveBeenCalled()
    unmount()
  })
})
