import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AdminApiError, adminApi } from '../lib/adminApi'

const json = (status: number, body: unknown) =>
  new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

describe('adminApi', () => {
  const fetchMock = vi.fn()

  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('refreshes the session once on 401 and retries the request', async () => {
    fetchMock
      .mockResolvedValueOnce(json(401, { error: 'sign in', code: 'admin_session_required' }))
      .mockResolvedValueOnce(json(200, { user_id: 'op' }))
      .mockResolvedValueOnce(json(200, { user_id: 'op', email: 'op@example.com' }))

    const me = await adminApi.me()

    expect(me.email).toBe('op@example.com')
    expect(fetchMock.mock.calls.map(([url, init]) => `${init.method} ${url}`)).toEqual([
      'GET /api/admin/me',
      'POST /api/admin/auth/refresh',
      'GET /api/admin/me',
    ])
  })

  it('surfaces the 401 when the refresh fails', async () => {
    fetchMock
      .mockResolvedValueOnce(json(401, { error: 'sign in to the admin console', code: 'admin_session_required' }))
      .mockResolvedValueOnce(json(401, { error: 'expired', code: 'admin_session_required' }))

    await expect(adminApi.me()).rejects.toMatchObject({ status: 401, code: 'admin_session_required' })
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('sends JSON with a body on every write, even an empty one', async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }))

    await adminApi.signOut()

    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/admin/auth/signout')
    expect(init.method).toBe('POST')
    expect(init.credentials).toBe('same-origin')
    expect(init.headers['Content-Type']).toBe('application/json')
    expect(init.body).toBe('{}')
  })

  it('does not try to refresh a failed sign-in', async () => {
    fetchMock.mockResolvedValueOnce(json(401, { error: 'invalid email, password or authentication code', code: 'invalid_credentials' }))

    await expect(adminApi.signIn('a@example.com', 'pw', '123456')).rejects.toMatchObject({ code: 'invalid_credentials' })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ email: 'a@example.com', password: 'pw', totp_code: '123456' })
  })

  it('turns an error body into an AdminApiError with message and code', async () => {
    fetchMock.mockResolvedValueOnce(json(409, { error: 'email is already used by another account', code: 'email_taken' }))

    const error = await adminApi
      .changeEmail('user 1', { email: 'b@example.com', mark_verified: false, reason: 'ticket 42' })
      .catch((err: unknown) => err)

    expect(error).toBeInstanceOf(AdminApiError)
    expect(error).toMatchObject({ status: 409, code: 'email_taken', message: 'email is already used by another account' })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/admin/users/user%201/email')
    expect(init.method).toBe('PATCH')
  })

  it('builds list queries from non-empty filters only', async () => {
    fetchMock.mockResolvedValueOnce(json(200, { data: [] }))

    await adminApi.auditEvents({ target_type: 'user', target_id: 'u1', action: '' }, 'abc')

    expect(fetchMock.mock.calls[0][0]).toBe('/api/admin/audit-events?target_type=user&target_id=u1&cursor=abc')
  })
})
