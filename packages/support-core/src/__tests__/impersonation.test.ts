// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { buildWorkspaceWebSocketUrl, createApiClient, startTokenRefreshTimer, stopTokenRefreshTimer } from '../auth-api'
import {
  IMPERSONATION_READ_ONLY_MESSAGE,
  IMPERSONATION_STORAGE_KEY,
  endImpersonation,
  refreshImpersonation,
  impersonationEnded,
  readImpersonation,
  resetImpersonationStateForTests,
  setImpersonationReadOnlyHandler,
  subscribeImpersonationEnded,
  writeImpersonation,
  type ImpersonationSession,
} from '../impersonation'
import { configureSessionStorage, createMemorySessionStorage, getAccessToken } from '../session'

const API = 'https://app.example.test/api'

const session = (token = 'view-token'): ImpersonationSession => ({
  access_token: token,
  expires_at: new Date(Date.now() + 5 * 60_000).toISOString(),
  session_id: 's1',
  session_expires_at: new Date(Date.now() + 30 * 60_000).toISOString(),
  user: { id: 'u1', email: 'jane@acme.test', full_name: 'Jane' },
  operator_email: 'ops@helpin.test',
})

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

function call(fetchMock: ReturnType<typeof vi.fn>, index: number) {
  const [url, init] = fetchMock.mock.calls[index] as [string, RequestInit]
  return { url, init, auth: new Headers(init.headers).get('Authorization') }
}

describe('view-as (impersonation) mode', () => {
  const fetchMock = vi.fn()
  // The operator's own app tabs share localStorage; view-as mode must never write it.
  const fakeLocal = { getItem: vi.fn(() => null), setItem: vi.fn(), removeItem: vi.fn(), clear: vi.fn(), key: vi.fn(), length: 0 }

  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
    sessionStorage.clear()
    resetImpersonationStateForTests()
    // The operator is also signed in to the app as themselves.
    configureSessionStorage(createMemorySessionStorage({ accessToken: 'own-token', refreshToken: 'own-refresh' }))
    Object.values(fakeLocal).forEach((value) => typeof value === 'function' && value.mockClear())
    Object.defineProperty(window, 'localStorage', { value: fakeLocal, configurable: true })
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    stopTokenRefreshTimer()
  })

  it('keeps the session retryable until the server confirms the end', async () => {
    writeImpersonation(session())
    fetchMock.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(json(503, {}))
    for (let attempt = 0; attempt < 2; attempt++) {
      await expect(endImpersonation(API)).rejects.toThrow()
      expect(readImpersonation()?.access_token).toBe('view-token')
      expect(impersonationEnded()).toBe(false)
    }
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }))
    await endImpersonation(API)
    expect(impersonationEnded()).toBe(true)
    expect(readImpersonation()).toBeNull()
  })

  it('discards a refresh response that arrives after a confirmed end', async () => {
    writeImpersonation(session())
    let finish!: (value: Response) => void
    fetchMock.mockImplementationOnce(() => new Promise<Response>((resolve) => { finish = resolve }))
    const renewal = refreshImpersonation(API)
    fetchMock.mockResolvedValueOnce(new Response(null, {status: 204}))
    await endImpersonation(API)
    finish(json(200,session('new-token')))
    expect(await renewal).toBe('ended')
    expect(readImpersonation()).toBeNull()
  })

  it('can observe localStorage writes (guards the checks below)', () => {
    window.localStorage.setItem('probe', '1')
    expect(localStorageTouched()).toBe(true)
    window.localStorage.removeItem('probe')
  })

  const localStorageTouched = () =>
    fakeLocal.setItem.mock.calls.length + fakeLocal.removeItem.mock.calls.length + fakeLocal.clear.mock.calls.length > 0

  it('sends the view-as token, never the operator session, and omits cookies', async () => {
    writeImpersonation(session())
    fetchMock.mockResolvedValueOnce(json(200, { ok: true }))

    const result = await createApiClient(API).get('/auth/me')

    expect(result.data).toEqual({ ok: true })
    const sent = call(fetchMock, 0)
    expect(sent.auth).toBe('Bearer view-token')
    expect(sent.init.credentials).toBe('omit')
  })

  it('on 401 renews through the view-as endpoint, retries, and leaves the operator session alone', async () => {
    writeImpersonation(session('old-view'))
    fetchMock
      .mockResolvedValueOnce(json(401, { error: 'expired' }))
      .mockResolvedValueOnce(json(200, { access_token: 'new-view', expires_at: session().expires_at, session_expires_at: session().session_expires_at }))
      .mockResolvedValueOnce(json(200, { ok: true }))
    const onUnauthorized = vi.fn()

    const result = await createApiClient(API, { onUnauthorized }).get('/pm/tasks')

    expect(result.data).toEqual({ ok: true })
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([`${API}/pm/tasks`, `${API}/auth/impersonation/refresh`, `${API}/pm/tasks`])
    expect(call(fetchMock, 1).auth).toBe('Bearer old-view')
    expect(call(fetchMock, 1).init.credentials).toBe('omit')
    expect(call(fetchMock, 2).auth).toBe('Bearer new-view')
    expect(readImpersonation()?.access_token).toBe('new-view')
    expect(onUnauthorized).not.toHaveBeenCalled()
    expect(getAccessToken()).toBe('own-token')
    expect(localStorageTouched()).toBe(false)
  })

  it('ends view-as mode when renewal is refused, without signing the operator out', async () => {
    writeImpersonation(session())
    fetchMock.mockResolvedValueOnce(json(401, { error: 'expired' })).mockResolvedValueOnce(json(401, { code: 'impersonation_invalid' }))
    const onUnauthorized = vi.fn()
    const ended = vi.fn()
    subscribeImpersonationEnded(ended)

    const result = await createApiClient(API, { onUnauthorized }).get('/pm/tasks')

    expect(result.status).toBe(401)
    expect(fetchMock.mock.calls.map(([url]) => url)).not.toContain(`${API}/auth/refresh`)
    expect(ended).toHaveBeenCalledTimes(1)
    expect(impersonationEnded()).toBe(true)
    expect(sessionStorage.getItem(IMPERSONATION_STORAGE_KEY)).toBeNull()
    expect(onUnauthorized).not.toHaveBeenCalled()
    expect(getAccessToken()).toBe('own-token')
    expect(localStorageTouched()).toBe(false)
  })

  it('preserves the view-as session when renewal is temporarily unavailable', async () => {
    writeImpersonation(session())
    fetchMock.mockResolvedValueOnce(json(401, {})).mockResolvedValueOnce(json(503, {}))
    const result = await createApiClient(API).get('/auth/me')
    expect(result.error).toBeTruthy()
    expect(readImpersonation()).not.toBeNull()
  })

  it('shows the read-only message when the server refuses a write', async () => {
    writeImpersonation(session())
    fetchMock.mockResolvedValueOnce(json(403, { error: 'view-as-user sessions are read-only', code: 'impersonation_read_only' }))
    const readOnly = vi.fn()
    setImpersonationReadOnlyHandler(readOnly)

    const result = await createApiClient(API).post('/pm/tasks', { title: 'x' })

    expect(result.error).toBe(IMPERSONATION_READ_ONLY_MESSAGE)
    expect(readOnly).toHaveBeenCalledTimes(1)
  })

  it('never builds a live connection URL and never starts the sign-in refresh timer', () => {
    vi.useFakeTimers()
    writeImpersonation(session())
    expect(buildWorkspaceWebSocketUrl(API, 'ws-1')).toBe('')
    startTokenRefreshTimer(API)
    vi.advanceTimersByTime(10 * 60_000)
    expect(fetchMock).not.toHaveBeenCalled()
    vi.useRealTimers()
  })

  it('leaves normal sessions unchanged when there is no view-as session', async () => {
    fetchMock.mockResolvedValueOnce(json(200, { ok: true }))

    await createApiClient(API).get('/auth/me')

    const sent = call(fetchMock, 0)
    expect(sent.auth).toBe('Bearer own-token')
    expect(sent.init.credentials).toBe('include')
    expect(buildWorkspaceWebSocketUrl(API, 'ws-1')).toContain('/api/ws?workspace_id=ws-1')
  })
})
