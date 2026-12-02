// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { impersonationEnded, resetImpersonationStateForTests } from '@helpin-ai/support-core'

import { ImpersonationBanner } from '../ImpersonationBanner'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

describe('ImpersonationBanner', () => {
  const data = new Map<string, string>()
  const fetchMock = vi.fn()

  beforeEach(() => {
    data.clear()
    resetImpersonationStateForTests()
    Object.defineProperty(window, 'sessionStorage', {
      configurable: true,
      value: {
        getItem: (key: string) => data.get(key) ?? null,
        setItem: (key: string, value: string) => void data.set(key, value),
        removeItem: (key: string) => void data.delete(key),
      },
    })
    data.set(
      'helpin_impersonation',
      JSON.stringify({
        access_token: 'view-token',
        expires_at: new Date(Date.now() + 5 * 60_000).toISOString(),
        session_id: 's1',
        session_expires_at: new Date(Date.now() + 23 * 60_000 - 1000).toISOString(),
        user: { id: 'u1', email: 'jane@acme.test', full_name: 'Jane' },
        operator_email: 'ops@helpin.test',
      }),
    )
    fetchMock.mockReset().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('shows who is being viewed and the time left, and End ends the session', async () => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    await act(async () => {
      createRoot(container).render(<ImpersonationBanner />)
    })

    expect(container.textContent).toContain('Viewing as jane@acme.test')
    expect(container.textContent).toContain('read-only')
    expect(container.textContent).toContain('23 min left')

    await act(async () => {
      Array.from(container.querySelectorAll('button')).find((el) => el.textContent === 'End')?.click()
    })

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toMatch(/\/auth\/impersonation\/end$/)
    expect(init.method).toBe('POST')
    expect(init.credentials).toBe('omit')
    expect(new Headers(init.headers).get('Authorization')).toBe('Bearer view-token')
    expect(data.has('helpin_impersonation')).toBe(false)
    expect(impersonationEnded()).toBe(true)
  })
})
