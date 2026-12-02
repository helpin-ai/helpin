// @vitest-environment jsdom
import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  me: vi.fn(),
  user: vi.fn(),
  auditEvents: vi.fn(),
  startImpersonation: vi.fn(),
  suspend: vi.fn(),
  push: vi.fn(),
}))

vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push: mocks.push } }) }))
vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return {
    ...actual,
    adminApi: {
      ...actual.adminApi,
      me: mocks.me,
      user: mocks.user,
      auditEvents: mocks.auditEvents,
      startImpersonation: mocks.startImpersonation,
      suspend: mocks.suspend,
    },
  }
})

import type { AdminMe, AdminUserView } from '../lib/adminApi'
import { UserDetailPage } from '../pages/UserDetailPage'
import { button, flush, render, typeInto } from './testUtils'

const OPERATOR = [
  'admin.users.read',
  'admin.users.write',
  'admin.users.password_reset',
  'admin.users.suspend',
  'admin.impersonate',
  'admin.orgs.read',
  'admin.audit.read',
]
const SUPPORT = ['admin.users.read', 'admin.users.password_reset', 'admin.impersonate', 'admin.orgs.read', 'admin.audit.read']

const me = (permissions: string[], role: string): AdminMe => ({
  user_id: 'op1',
  email: 'ops@helpin.test',
  full_name: 'Ops',
  role,
  permissions,
  auth_time: '2026-12-01T09:00:00Z',
  step_up_expires_at: '2026-12-01T09:10:00Z',
  session_expires_at: '2026-12-01T17:00:00Z',
})

const target = (extra: Partial<AdminUserView> = {}): AdminUserView => ({
  id: 'u1',
  email: 'jane@acme.test',
  full_name: 'Jane',
  email_verified_at: '2026-11-01T00:00:00Z',
  is_platform_admin: false,
  two_factor_enabled: true,
  google_linked: false,
  suspended_at: null,
  created_at: '2026-11-01T00:00:00Z',
  passkey_count: 0,
  sessions_revoked_at: null,
  organizations: [],
  workspaces: [],
  last_billing_email_sync: null,
  ...extra,
})

async function renderPage(permissions: string[], role: string, user = target()) {
  mocks.me.mockResolvedValue(me(permissions, role))
  mocks.user.mockResolvedValue(user)
  mocks.auditEvents.mockResolvedValue({ data: [] })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={client}>
      <UserDetailPage userId={user.id} />
    </QueryClientProvider>,
  )
  // Wait for both the user and the operator's permissions to load.
  await vi.waitFor(() => expect(view.container.querySelector('h1')?.textContent).toBe(user.email))
  await vi.waitFor(() => expect(mocks.me).toHaveBeenCalled())
  await flush()
  return view
}

describe('UserDetailPage permissions', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    vi.restoreAllMocks()
    Object.values(mocks).forEach((mock) => mock.mockReset())
  })

  it('shows every action to an operator', async () => {
    const { unmount } = await renderPage(OPERATOR, 'operator')
    for (const label of ['View as user', 'Change email', 'Send password reset', 'Revoke sessions', 'Reset 2FA', 'Suspend']) {
      expect(button(label), label).toBeDefined()
    }
    unmount()
  })

  it('hides Suspend and Change email from support but keeps Password reset and View as user', async () => {
    const { unmount } = await renderPage(SUPPORT, 'support')
    expect(button('Send password reset')).toBeDefined()
    expect(button('View as user')).toBeDefined()
    expect(button('Change email')).toBeUndefined()
    expect(button('Suspend')).toBeUndefined()
    expect(button('Revoke sessions')).toBeUndefined()
    expect(button('Reset 2FA')).toBeUndefined()
    unmount()
  })

  it('offers only Suspend and Revoke sessions on another platform admin', async () => {
    const { unmount } = await renderPage(OPERATOR, 'operator', target({ is_platform_admin: true }))
    // Takeover actions and view-as are refused for platform admins.
    expect(button('View as user')).toBeUndefined()
    expect(button('Change email')).toBeUndefined()
    expect(button('Reset 2FA')).toBeUndefined()
    expect(button('Remove passkeys')).toBeUndefined()
    // Suspending is how a rogue operator is stopped.
    expect(button('Suspend')).toBeDefined()
    expect(button('Revoke sessions')).toBeDefined()
    unmount()
  })

  it('offers no actions on the operator’s own row', async () => {
    const { container, unmount } = await renderPage(OPERATOR, 'operator', target({ id: 'op1' }))
    expect(container.textContent).toContain('Your own account')
    expect(button('View as user')).toBeUndefined()
    expect(button('Suspend')).toBeUndefined()
    unmount()
  })

  it('shows a banner and Unsuspend for a suspended user', async () => {
    const { container, unmount } = await renderPage(OPERATOR, 'operator', target({ suspended_at: '2026-11-30T12:00:00Z' }))
    expect(container.querySelector('[role="status"]')?.textContent).toContain('Suspended')
    expect(button('Unsuspend')).toBeDefined()
    expect(button('Suspend')).toBeUndefined()
    expect(button('View as user')).toBeUndefined()
    unmount()
  })

  it('opens the view-as tab with noopener after the reason is confirmed', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    mocks.startImpersonation.mockResolvedValue({
      session_id: 's1',
      expires_at: '2026-12-01T10:30:00Z',
      app_url: 'https://app.helpin.test/impersonate#code=abc',
    })
    const { container, unmount } = await renderPage(SUPPORT, 'support')

    await act(async () => {
      button('View as user')?.click()
    })
    typeInto(document.body.querySelector('textarea'), 'Ticket 4411: billing page looks wrong')
    typeInto(document.body.querySelector('input[type="number"]'), '10')
    await act(async () => {
      button('Open view-as tab')?.click()
    })
    await vi.waitFor(() => expect(open).toHaveBeenCalled())

    expect(mocks.startImpersonation).toHaveBeenCalledWith('u1', 'Ticket 4411: billing page looks wrong', 10)
    expect(open).toHaveBeenCalledWith('https://app.helpin.test/impersonate#code=abc', '_blank', 'noopener,noreferrer')
    const fallback = container.querySelector('a[target="_blank"]') as HTMLAnchorElement
    expect(fallback.getAttribute('rel')).toBe('noopener noreferrer')
    unmount()
  })

  it('refuses a duration over 30 minutes', async () => {
    const { unmount } = await renderPage(SUPPORT, 'support')
    await act(async () => {
      button('View as user')?.click()
    })
    typeInto(document.body.querySelector('textarea'), 'Ticket 4411')
    typeInto(document.body.querySelector('input[type="number"]'), '45')
    expect(button('Open view-as tab')?.disabled).toBe(true)
    unmount()
  })
})
