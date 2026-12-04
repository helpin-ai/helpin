// @vitest-environment jsdom
import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ signIn: vi.fn(), push: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push: mocks.push } }) }))
vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return { ...actual, adminApi: { ...actual.adminApi, signIn: mocks.signIn } }
})

import { AdminApiError } from '../lib/adminApi'
import { SignInPage } from '../pages/SignInPage'
import { flush, render, typeInto } from './testUtils'

function renderPage() {
  const view = render(
    <QueryClientProvider client={new QueryClient()}>
      <SignInPage />
    </QueryClientProvider>,
  )
  const [email, password, code] = Array.from(view.container.querySelectorAll('input'))
  typeInto(email, 'op@example.com')
  typeInto(password, 'secret')
  typeInto(code, '123456')
  return view
}

async function submit(container: HTMLElement) {
  await act(async () => {
    container.querySelector('form')?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
  })
  await flush()
}

describe('SignInPage', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    mocks.signIn.mockReset()
    mocks.push.mockReset()
  })

  it('shows the API error message for bad credentials', async () => {
    mocks.signIn.mockRejectedValue(new AdminApiError(401, 'invalid email, password or authentication code', 'invalid_credentials'))
    const { container, unmount } = renderPage()

    await submit(container)

    expect(mocks.signIn).toHaveBeenCalledWith('op@example.com', 'secret', '123456')
    expect(container.querySelector('[role="alert"]')?.textContent).toBe('invalid email, password or authentication code')
    expect(mocks.push).not.toHaveBeenCalled()
    unmount()
  })

  it('sends admins without 2FA to the main app to turn it on', async () => {
    mocks.signIn.mockRejectedValue(new AdminApiError(403, 'turn on two-factor authentication', 'totp_not_enrolled'))
    const { container, unmount } = renderPage()

    await submit(container)

    expect(container.querySelector('[role="alert"]')?.textContent).toContain('Settings → Security')
    unmount()
  })

  it('opens the users list after signing in', async () => {
    mocks.signIn.mockResolvedValue({ user_id: 'op', email: 'op@example.com' })
    const { container, unmount } = renderPage()

    await submit(container)

    expect(mocks.push).toHaveBeenCalledWith('/users')
    unmount()
  })
})
