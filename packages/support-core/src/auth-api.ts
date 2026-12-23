import {
  fetchAsImpersonation,
  IMPERSONATION_READ_ONLY_MESSAGE,
  isImpersonating,
  notifyImpersonationReadOnly,
  readImpersonation,
} from './impersonation'
import { clearSession, getAccessToken, getRefreshToken, getRememberMe, writeSession } from './session'
import { rateLimitMessage, rateLimitRetryAt, secondsUntil } from './rate-limit'

export interface ApiResponse<T> {
  data: T | null
  error: string | null
  status?: number
  retryAt?: number
  code?: string
  blockedRecipients?: string[]
  isNetworkError?: boolean
  isMissingRoute?: boolean
}

interface ApiClientOptions {
  onUnauthorized?: () => void
  clearOnUnauthorized?: boolean
}

interface ApiClient {
  get: <T>(path: string, init?: RequestInit) => Promise<ApiResponse<T>>
  post: <T>(path: string, body?: unknown) => Promise<ApiResponse<T>>
  put: <T>(path: string, body?: unknown) => Promise<ApiResponse<T>>
  patch: <T>(path: string, body?: unknown) => Promise<ApiResponse<T>>
  del: <T>(path: string, body?: unknown) => Promise<ApiResponse<T>>
}

const TOKEN_REFRESH_INTERVAL = 5 * 60 * 1000

let refreshTimerId: ReturnType<typeof setInterval> | null = null
let visibilityCleanup: (() => void) | null = null

function resolveRequestUrl(apiBase: string, path: string): string {
  return `${apiBase}${path}`
}

// In a view-as tab the view-as token replaces the operator's own session.
function currentToken(): string | null {
  return readImpersonation()?.access_token ?? getAccessToken()
}

function mergeAuthHeaders(token: string | null, headers?: HeadersInit): HeadersInit {
  return {
    ...headers,
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
  }
}

function requestHeaders({ method = 'GET', body, headers }: RequestInit): HeadersInit | undefined {
  // An automatic JSON content type forces a CORS preflight even for cookie-only reads.
  if (method.toUpperCase() === 'GET' && body == null) {
    if (!headers) return undefined

    // The retry path spreads a record and supplies the current session token on each attempt.
    const explicit = new Headers(headers)
    if (currentToken()) explicit.delete('Authorization')
    return Object.fromEntries(explicit)
  }

  return {
    'Content-Type': 'application/json',
    ...mergeAuthHeaders(currentToken(), headers),
  }
}

function shouldAttemptAuthRefresh(path: string): boolean {
  const pathname = path.split(/[?#]/, 1)[0]
  return pathname === '/auth/me' || !pathname.startsWith('/auth/')
}

async function tryRefreshToken(apiBase: string): Promise<boolean> {
  // A view-as tab renews its own token; it must never refresh or overwrite
  // the operator's session.
  if (isImpersonating()) return false
  const refreshToken = getRefreshToken()

  try {
    const response = await fetch(resolveRequestUrl(apiBase, '/auth/refresh'), {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: refreshToken ? JSON.stringify({ refresh_token: refreshToken }) : undefined,
    })

    if (!response.ok) {
      return false
    }

    const data = await response.json()
    await writeSession({
      accessToken: data.access_token,
      refreshToken: data.refresh_token,
      rememberMe: getRememberMe(),
    })
    return true
  } catch {
    return false
  }
}

async function fetchWithAuthRetry(
  apiBase: string,
  path: string,
  init: RequestInit = {},
  options: ApiClientOptions = {},
): Promise<Response> {
  if (isImpersonating()) {
    return fetchAsImpersonation(apiBase, path, init)
  }
  const shouldClearOnUnauthorized = options.clearOnUnauthorized !== false
  const token = getAccessToken()
  let response = await fetch(resolveRequestUrl(apiBase, path), {
    ...init,
    credentials: 'include',
    headers: mergeAuthHeaders(token, init.headers),
  })

  if (response.status !== 401 || !shouldAttemptAuthRefresh(path)) {
    return response
  }

  const refreshed = await tryRefreshToken(apiBase)
  if (!refreshed) {
    if (shouldClearOnUnauthorized) {
      await clearSession()
      stopTokenRefreshTimer()
    }
    if (path !== '/auth/me') {
      options.onUnauthorized?.()
    }
    return response
  }

  response = await fetch(resolveRequestUrl(apiBase, path), {
    ...init,
    credentials: 'include',
    headers: mergeAuthHeaders(getAccessToken(), init.headers),
  })

  if (response.status === 401) {
    if (shouldClearOnUnauthorized) {
      await clearSession()
      stopTokenRefreshTimer()
    }
    if (path !== '/auth/me') {
      options.onUnauthorized?.()
    }
  }

  return response
}

async function request<T>(
  apiBase: string,
  path: string,
  options: RequestInit = {},
  onUnauthorized?: () => void,
): Promise<ApiResponse<T>> {
  try {
    const response = await fetchWithAuthRetry(
      apiBase,
      path,
      {
        ...options,
        headers: requestHeaders(options),
      },
      { onUnauthorized },
    )

    if (!response.ok) {
      // Chi's unmatched route response is plain text. Preserve that signal so
      // callers can use an older endpoint without retrying a request that ran.
      const body = await response.text()
      let errorPayload: { error?: string; code?: string; blocked_recipients?: unknown } = {}
      try { errorPayload = JSON.parse(body) } catch { /* Plain-text error. */ }
      if (response.status === 403 && errorPayload?.code?.startsWith('impersonation_') && isImpersonating()) {
        notifyImpersonationReadOnly()
        return { data: null, error: IMPERSONATION_READ_ONLY_MESSAGE, status: 403 }
      }
      const isMissingRoute = (response.status === 404 && body.trim() === '404 page not found')
        || (response.status === 405 && body.trim() === 'Method Not Allowed')
      // Older API deployments sent only the message. Keep endpoint-specific
      // 429 guidance (e.g. email verification or daily quotas) intact.
      const limited = response.status === 429 && (errorPayload?.code === 'rate_limited'
        || !errorPayload?.error || errorPayload.error === 'rate limit exceeded, retry shortly')
      const retryAt = limited ? rateLimitRetryAt(response.headers.get('Retry-After')) : undefined
      return {
        data: null,
        error: retryAt ? rateLimitMessage(secondsUntil(retryAt))
          : errorPayload?.error || response.statusText || `Request failed (HTTP ${response.status})`,
        ...(retryAt && { retryAt }),
        status: response.status,
        ...(typeof errorPayload?.code === 'string' && { code: errorPayload.code }),
        ...(Array.isArray(errorPayload?.blocked_recipients) && {
          blockedRecipients: errorPayload.blocked_recipients.filter((item): item is string => typeof item === 'string'),
        }),
        isMissingRoute,
      }
    }

    if (response.status === 204) {
      return { data: null as T, error: null, status: 204 }
    }

    return { data: await response.json(), error: null, status: response.status }
  } catch (error) {
    return {
      data: null,
      error: error instanceof Error ? error.message : 'Network error',
      isNetworkError: true,
    }
  }
}

export function createApiClient(apiBase: string, options: ApiClientOptions = {}): ApiClient {
  return {
    get: <T>(path: string, init?: RequestInit) => request<T>(apiBase, path, init ?? {}, options.onUnauthorized),
    post: <T>(path: string, body?: unknown) =>
      request<T>(apiBase, path, { method: 'POST', body: body ? JSON.stringify(body) : undefined }, options.onUnauthorized),
    put: <T>(path: string, body?: unknown) =>
      request<T>(apiBase, path, { method: 'PUT', body: body ? JSON.stringify(body) : undefined }, options.onUnauthorized),
    patch: <T>(path: string, body?: unknown) =>
      request<T>(apiBase, path, { method: 'PATCH', body: body ? JSON.stringify(body) : undefined }, options.onUnauthorized),
    del: <T>(path: string, body?: unknown) =>
      request<T>(apiBase, path, { method: 'DELETE', body: body ? JSON.stringify(body) : undefined }, options.onUnauthorized),
  }
}

export async function fetchWithSessionAuth(
  apiBase: string,
  path: string,
  init: RequestInit = {},
  options: ApiClientOptions = {},
): Promise<Response> {
  const token = currentToken()
  return fetchWithAuthRetry(
    apiBase,
    path,
    {
      ...init,
      headers: mergeAuthHeaders(token, init.headers),
    },
    { ...options, clearOnUnauthorized: options.clearOnUnauthorized ?? false },
  )
}

export function buildWorkspaceWebSocketUrl(apiBase: string, workspaceId: string): string {
  // View-as tabs never open the live connection; the server refuses it too.
  if (!workspaceId || isImpersonating()) {
    return ''
  }
  const token = getAccessToken()

  const base = apiBase.replace(/^http/, 'ws').replace(/\/api\/?$/, '/api')
  const params = new URLSearchParams({ workspace_id: workspaceId })
  if (token) {
    params.set('token', token)
  }
  return `${base}/ws?${params.toString()}`
}

export function startTokenRefreshTimer(apiBase: string): void {
  stopTokenRefreshTimer()
  if (isImpersonating()) return
  refreshTimerId = setInterval(() => {
    void tryRefreshToken(apiBase)
  }, TOKEN_REFRESH_INTERVAL)
}

export function stopTokenRefreshTimer(): void {
  if (refreshTimerId !== null) {
    clearInterval(refreshTimerId)
    refreshTimerId = null
  }
}

export function setupVisibilityRefresh(apiBase: string): () => void {
  if (typeof document === 'undefined') {
    return () => {}
  }

  if (visibilityCleanup) {
    return visibilityCleanup
  }

  const handler = () => {
    if (document.visibilityState === 'visible') {
      void tryRefreshToken(apiBase)
    }
  }

  document.addEventListener('visibilitychange', handler)
  visibilityCleanup = () => {
    document.removeEventListener('visibilitychange', handler)
    visibilityCleanup = null
  }
  return visibilityCleanup
}
