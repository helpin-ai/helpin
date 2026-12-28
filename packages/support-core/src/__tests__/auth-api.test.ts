// @vitest-environment node
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createApiClient, fetchWithSessionAuth } from '../auth-api'
import {
  configureSessionStorage,
  createCookieSessionStorage,
  createMemorySessionStorage,
  getSessionStorage,
} from '../session'

const originalStorage = getSessionStorage()

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  configureSessionStorage(originalStorage)
})

describe('API request headers', () => {
  const base = 'https://example.test/api'
  const client = createApiClient(base)

  it('keeps cookie GETs free of a default content type, including after refresh', async () => {
    configureSessionStorage(createCookieSessionStorage())
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response(null, { status: 401 }))
      .mockResolvedValueOnce(Response.json({}))
      .mockResolvedValueOnce(Response.json({ id: 'user' }))
    vi.stubGlobal('fetch', fetch)

    expect((await client.get('/auth/me')).data).toEqual({ id: 'user' })
    expect(fetch.mock.calls.map(([url, init]) => [
      url, init.method ?? 'GET', init.credentials, Object.fromEntries(new Headers(init.headers)),
    ])).toEqual([
      [base + '/auth/me', 'GET', 'include', {}],
      [base + '/auth/refresh', 'POST', 'include', { 'content-type': 'application/json' }],
      [base + '/auth/me', 'GET', 'include', {}],
    ])
  })

  it('uses the renewed bearer token and keeps caller headers on retry', async () => {
    configureSessionStorage(createMemorySessionStorage({ accessToken: 'old', refreshToken: 'renew' }))
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response(null, { status: 401 }))
      .mockResolvedValueOnce(Response.json({ access_token: 'new', refresh_token: 'next' }))
      .mockResolvedValueOnce(Response.json([]))
    vi.stubGlobal('fetch', fetch)
    const headers = new Headers({ 'X-Workspace-ID': 'ws', Authorization: 'stale' })

    await client.get('/items', { method: 'get', headers })
    for (const [index, token] of [[0, 'old'], [2, 'new']] as const) {
      const sent = new Headers(fetch.mock.calls[index][1].headers)
      expect(sent.get('Authorization')).toBe('Bearer ' + token)
      expect(sent.get('X-Workspace-ID')).toBe('ws')
      expect(sent.has('Content-Type')).toBe(false)
    }
    expect(headers.get('Authorization')).toBe('stale')
  })

  it('honors explicit headers in all GET header formats without a session token', async () => {
    configureSessionStorage(createCookieSessionStorage())
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetch)
    const headers = { 'content-type': 'text/plain', authorization: 'Bearer caller' }
    await client.get('/items', { headers })
    await client.get('/items', { headers: new Headers(headers) })
    await client.get('/items', { headers: Object.entries(headers) })
    expect(fetch).toHaveBeenCalledTimes(3)
    for (const [, init] of fetch.mock.calls) {
      expect(Object.fromEntries(new Headers(init.headers))).toEqual(headers)
    }
  })

  it('keeps JSON defaults for writes and lets fetch set the multipart boundary for uploads', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetch)
    await client.post('/items', { name: 'item' })
    await client.post('/empty')
    await client.get('/custom', { method: 'POST' })
    const form = new FormData()
    await fetchWithSessionAuth(base, '/upload', { method: 'POST', body: form })
    expect(fetch.mock.calls.map(([, init]) => new Headers(init.headers).get('Content-Type'))).toEqual([
      'application/json', 'application/json', 'application/json', null,
    ])
    expect(fetch.mock.calls[0][1].body).toBe(JSON.stringify({ name: 'item' }))
    expect(fetch.mock.calls[3][1].body).toBe(form)
  })
})

describe('API error responses', () => {
  it.each([
    ['12', 12],
    ['1', 1],
    ['Tue, 22 Dec 2026 10:00:08 GMT', 8],
    ['invalid', 60],
    [null, 60],
  ] as const)('uses Retry-After %s for the general rate limit without replaying the request', async (header, seconds) => {
    const now = Date.parse('2026-12-22T10:00:00Z')
    vi.useFakeTimers({ now })
    const fetch = vi.fn().mockResolvedValue(Response.json({ code: 'rate_limited', error: 'Too many requests.' }, {
      status: 429, headers: header ? { 'Retry-After': header } : {},
    }))
    vi.stubGlobal('fetch', fetch)
    const result = await createApiClient('/api').post('/support/inbox/conversations/bulk', {})
    expect(result).toMatchObject({
      status: 429, retryAt: now + seconds * 1000,
      error: `Too many requests. Try again in ${seconds} second${seconds === 1 ? '' : 's'}.`,
    })
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('keeps endpoint-specific 429 guidance', async () => {
    const error = 'Preview temporarily unavailable'
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({ error }, {
      status: 429, headers: { 'Retry-After': '5' },
    })))
    const result = await createApiClient('/api').get('/link-preview')
    expect(result.error).toBe(error)
    expect(result.retryAt).toBeUndefined()
  })

  it.each([['404 page not found\n', 404], ['null', 503], ['{}', 500]] as const)(
    'rejects %s with status %i even without an HTTP status label',
    async (body, status) => {
      vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(body, { status })))
      const result = await createApiClient('https://example.test/api').get('/crm/outreach/enrollments')
      expect(result.data).toBeNull()
      expect(result.error).toBe(`Request failed (HTTP ${status})`)
      expect(result.status).toBe(status)
      expect(result.isNetworkError).not.toBe(true)
    },
  )
  it('marks only an unmatched route as eligible for compatibility fallback', async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response('404 page not found\n', { status: 404 }))
      .mockResolvedValueOnce(new Response('module is disabled for this installation\n', { status: 404 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: 'Conversation missing' }), { status: 404 }))
    vi.stubGlobal('fetch', fetch)
    const client = createApiClient('https://example.test/api')
    expect((await client.post('/translation/sends', {})).isMissingRoute).toBe(true)
    expect((await client.post('/translation/sends', {})).isMissingRoute).toBe(false)
    expect((await client.post('/translation/sends', {})).isMissingRoute).toBe(false)
  })
  it('preserves a useful server validation message', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({error:'Add a sequence name'}), {status:400})))
    expect((await createApiClient('https://example.test/api').post('/crm/outreach/sequences', {})).error).toBe('Add a sequence name')
  })
  it('preserves the code for a permanently refused upload', async () => {
    const body = { error: 'File contents do not match its type', code: 'attachment_refused' }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status: 400 })))
    const result = await createApiClient('https://example.test/api').patch('/support/inbox/attachments/id/confirm')
    expect(result).toMatchObject(body)
  })
  it('keeps an intentional no-content success valid', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, {status:204})))
    expect(await createApiClient('https://example.test/api').del('/item')).toEqual({data:null,error:null,status:204})
  })
})
