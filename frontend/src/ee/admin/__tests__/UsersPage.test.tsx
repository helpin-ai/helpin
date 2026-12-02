// @vitest-environment jsdom
import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ users: vi.fn(), push: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push: mocks.push } }) }))
vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return { ...actual, adminApi: { ...actual.adminApi, users: mocks.users } }
})

import type { AdminUserRow } from '../lib/adminApi'
import { UsersPage } from '../pages/UsersPage'
import { button, render, typeInto } from './testUtils'

const user = (id: string, email: string, extra: Partial<AdminUserRow> = {}): AdminUserRow => ({
  id,
  email,
  full_name: `Name ${id}`,
  email_verified_at: '2026-11-01T00:00:00Z',
  is_platform_admin: false,
  two_factor_enabled: true,
  google_linked: false,
  created_at: '2026-11-01T00:00:00Z',
  ...extra,
})

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <UsersPage />
    </QueryClientProvider>,
  )
}

describe('UsersPage', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    mocks.users.mockReset()
    mocks.push.mockReset()
  })

  it('lists users, loads the next page and links to the detail page', async () => {
    mocks.users
      .mockResolvedValueOnce({ data: [user('u1', 'ada@example.com', { is_platform_admin: true })], next_cursor: 'c1' })
      .mockResolvedValueOnce({ data: [user('u2', 'bob@example.com', { email_verified_at: null })] })
    const { container, unmount } = renderPage()
    // The full suite can be slow enough that one tick isn't enough for the first page.
    await vi.waitFor(() => expect(container.querySelector('tbody tr')).not.toBeNull())

    const rows = () => Array.from(container.querySelectorAll('tbody tr')).map((row) => Array.from(row.querySelectorAll('td')).map((cell) => cell.textContent))
    expect(rows()[0].slice(0, 5)).toEqual(['ada@example.com', 'Name u1', 'Yes', 'Yes', 'Yes'])
    expect(mocks.users).toHaveBeenCalledWith('', undefined, undefined)

    await act(async () => {
      button('Load more')?.click()
    })
    await vi.waitFor(() => expect(rows()).toHaveLength(2))
    expect(mocks.users).toHaveBeenLastCalledWith('', 'c1', undefined)
    expect(rows()[1].slice(0, 3)).toEqual(['bob@example.com', 'Name u2', 'No'])
    expect(button('Load more')).toBeUndefined()

    const link = container.querySelector('a[href="/users/u1"]') as HTMLAnchorElement
    act(() => link.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 })))
    expect(mocks.push).toHaveBeenCalledWith('/users/u1')
    unmount()
  })

  it('searches on submit and shows an empty state', async () => {
    mocks.users.mockResolvedValueOnce({ data: [user('u1', 'ada@example.com')] }).mockResolvedValueOnce({ data: [] })
    const { container, unmount } = renderPage()
    await vi.waitFor(() => expect(container.querySelector('tbody tr')).not.toBeNull())

    typeInto(container.querySelector('input[type="search"]'), '  nobody  ')
    await act(async () => {
      container.querySelector('form')?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    })
    await vi.waitFor(() => expect(container.textContent).toContain('Nothing found'))
    expect(mocks.users).toHaveBeenLastCalledWith('nobody', undefined, undefined)
    unmount()
  })

  it('filters to suspended users and shows when they were suspended', async () => {
    mocks.users
      .mockResolvedValueOnce({ data: [user('u1', 'ada@example.com')] })
      .mockResolvedValueOnce({ data: [user('u2', 'bob@example.com', { suspended_at: '2026-11-20T09:00:00Z' })] })
    const { container, unmount } = renderPage()
    await vi.waitFor(() => expect(container.querySelector('tbody tr')?.textContent).toContain('ada@example.com'))

    await act(async () => {
      button('Suspended')?.click()
    })

    await vi.waitFor(() => expect(container.querySelector('tbody tr')?.textContent).toContain('bob@example.com'))
    expect(mocks.users).toHaveBeenLastCalledWith('', undefined, 'suspended')
    unmount()
  })

  it('shows the API error', async () => {
    mocks.users.mockRejectedValue(new Error('the admin request failed'))
    const { container, unmount } = renderPage()
    await vi.waitFor(() => expect(container.querySelector('[role="alert"]')?.textContent).toBe('the admin request failed'))
    unmount()
  })
})
