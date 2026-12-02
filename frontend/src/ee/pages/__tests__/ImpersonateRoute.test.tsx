// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

function memoryStorage() {
  const data = new Map<string, string>()
  return {
    getItem: vi.fn((key: string) => data.get(key) ?? null),
    setItem: vi.fn((key: string, value: string) => void data.set(key, value)),
    removeItem: vi.fn((key: string) => void data.delete(key)),
    clear: vi.fn(() => data.clear()),
    key: vi.fn(),
    get length() {
      return data.size
    },
  }
}

describe('ImpersonateRoute', () => {
  let session: ReturnType<typeof memoryStorage>
  let local: ReturnType<typeof memoryStorage>
  const fetchMock = vi.fn()

  beforeEach(() => {
    vi.resetModules()
    session = memoryStorage()
    local = memoryStorage()
    Object.defineProperty(window, 'sessionStorage', { value: session, configurable: true })
    Object.defineProperty(window, 'localStorage', { value: local, configurable: true })
    vi.stubGlobal('fetch', fetchMock)
    fetchMock.mockReset()
    window.history.replaceState(null, '', '/impersonate#code=one-time-code')
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
    window.history.replaceState(null, '', '/')
  })

  async function renderPage() {
    const page = await import('../ImpersonateRoute')
    const { impersonateNavigation } = await import('@/ee/lib/impersonationExchange')
    const enterApp = vi.spyOn(impersonateNavigation, 'enterApp').mockImplementation(() => undefined)
    const container = document.createElement('div')
    document.body.appendChild(container)
    await act(async () => {
      createRoot(container).render(<page.ImpersonateRoute />)
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    return { container, enterApp }
  }

  it('removes the code from the URL before exchanging it and stores the token in sessionStorage only', async () => {
    let hashAtRequest: string | null = null
    fetchMock.mockImplementation(async () => {
      hashAtRequest = window.location.hash
      return new Response(
        JSON.stringify({
          access_token: 'view-token',
          expires_at: '2026-12-01T10:05:00Z',
          session_id: 's1',
          session_expires_at: '2026-12-01T10:30:00Z',
          user: { id: 'u1', email: 'jane@acme.test', full_name: 'Jane' },
          operator_email: 'ops@helpin.test',
        }),
        { status: 200 },
      )
    })

    const { enterApp } = await renderPage()

    expect(hashAtRequest).toBe('')
    expect(window.location.href).not.toContain('one-time-code')
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toMatch(/\/auth\/impersonation\/exchange$/)
    expect(init.credentials).toBe('omit')
    expect(JSON.parse(String(init.body))).toEqual({ code: 'one-time-code' })
    expect(JSON.parse(session.getItem('helpin_impersonation')!).access_token).toBe('view-token')
    expect(local.setItem).not.toHaveBeenCalled()
    expect(document.cookie).toBe('')
    expect(enterApp).toHaveBeenCalledTimes(1)
  })

  it('shows the expired-link page when the exchange fails', async () => {
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ code: 'impersonation_invalid' }), { status: 401 }))

    const { container, enterApp } = await renderPage()

    expect(container.textContent).toContain('This view-as-user link has expired or was already used')
    expect(session.setItem).not.toHaveBeenCalled()
    expect(enterApp).not.toHaveBeenCalled()
  })

  it('does not call the API when the link has no code', async () => {
    window.history.replaceState(null, '', '/impersonate')
    const { container } = await renderPage()
    expect(fetchMock).not.toHaveBeenCalled()
    expect(container.textContent).toContain('expired or was already used')
  })
})
