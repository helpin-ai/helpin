// Read-only "view as user" mode. The admin console opens the app in a new tab
// with a one-time code; the tab exchanges it for a short-lived token kept in
// that tab's sessionStorage only. While it exists, every API request carries
// that token and never the operator's own cookies, and nothing here touches
// localStorage, which the operator's own app tabs share.

export const IMPERSONATION_STORAGE_KEY = 'helpin_impersonation'
export const IMPERSONATION_READ_ONLY_MESSAGE = "Read-only: you're viewing as a user."

const RENEW_INTERVAL_MS = 4 * 60 * 1000

export interface ImpersonationSession {
  access_token: string
  expires_at: string
  session_id: string
  session_expires_at: string
  user: { id: string; email: string; full_name: string }
  operator_email: string
}

export type ImpersonationRefreshResult = 'ok' | 'ended' | 'failed'

function tabStorage(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.sessionStorage
  } catch {
    return null
  }
}

/** readImpersonation returns this tab's view-as session, or null. */
export function readImpersonation(): ImpersonationSession | null {
  const raw = tabStorage()?.getItem(IMPERSONATION_STORAGE_KEY)
  if (!raw) return null
  try {
    const session = JSON.parse(raw) as ImpersonationSession
    if (typeof session?.access_token !== 'string' || !session.access_token || typeof session.session_expires_at !== 'string') return null
    return session
  } catch {
    return null
  }
}

export function isImpersonating(): boolean {
  return readImpersonation() !== null
}

export function writeImpersonation(session: ImpersonationSession): void {
  tabStorage()?.setItem(IMPERSONATION_STORAGE_KEY, JSON.stringify(session))
}

export function clearImpersonation(): void {
  tabStorage()?.removeItem(IMPERSONATION_STORAGE_KEY)
}

let ended = false
const endedListeners = new Set<() => void>()

/** impersonationEnded reports whether this tab's view-as session has ended. */
export function impersonationEnded(): boolean {
  return ended
}

/** markImpersonationEnded drops the session and tells the UI to stop. */
export function markImpersonationEnded(): void {
  clearImpersonation()
  stopImpersonationRenewal()
  if (ended) return
  ended = true
  endedListeners.forEach((listener) => listener())
}

export function subscribeImpersonationEnded(listener: () => void): () => void {
  endedListeners.add(listener)
  return () => endedListeners.delete(listener)
}

let readOnlyHandler: (() => void) | null = null

/** setImpersonationReadOnlyHandler is called when the API refuses a request as read-only. */
export function setImpersonationReadOnlyHandler(handler: (() => void) | null): void {
  readOnlyHandler = handler
}

export function notifyImpersonationReadOnly(): void {
  readOnlyHandler?.()
}

/**
 * impersonationRequestInit returns init for an API call: in view-as mode it
 * carries the view-as token and omits cookies; otherwise init is unchanged.
 */
export function impersonationRequestInit(init: RequestInit = {}): RequestInit {
  const session = readImpersonation()
  if (!session) return init
  const headers = new Headers(init.headers)
  headers.set('Authorization', `Bearer ${session.access_token}`)
  return { ...init, credentials: 'omit', headers }
}

function postAsImpersonation(apiBase: string, path: string, token: string): Promise<Response> {
  return fetch(`${apiBase}${path}`, {
    method: 'POST',
    credentials: 'omit',
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: '{}',
  })
}

let refreshing: Promise<ImpersonationRefreshResult> | null = null

/**
 * refreshImpersonation renews the view-as token. 'ended' means the server
 * refused it (session over); 'failed' is a network or server error worth
 * retrying later. Concurrent callers share one request.
 */
export function refreshImpersonation(apiBase: string): Promise<ImpersonationRefreshResult> {
  const session = readImpersonation()
  if (!session) return Promise.resolve('ended')
  refreshing ??= postAsImpersonation(apiBase, '/auth/impersonation/refresh', session.access_token)
    .then(async (response): Promise<ImpersonationRefreshResult> => {
      if (response.status === 401 || response.status === 403) return 'ended'
      if (!response.ok) return 'failed'
      const data = await response.json()
      if (readImpersonation()?.session_id !== session.session_id) return 'ended'
      writeImpersonation({
        ...session,
        access_token: data.access_token,
        expires_at: data.expires_at,
        session_expires_at: data.session_expires_at ?? session.session_expires_at,
      })
      return 'ok'
    })
    .catch((): ImpersonationRefreshResult => 'failed')
    .finally(() => {
      refreshing = null
    })
  return refreshing
}

/** endImpersonation ends the session on the server and in this tab. */
export async function endImpersonation(apiBase: string): Promise<void> {
  const session = readImpersonation()
  if (session) {
    const response = await postAsImpersonation(apiBase, '/auth/impersonation/end', session.access_token)
    if (response.status !== 204) throw new Error('Could not confirm the end of the view-as session.')
  }
  markImpersonationEnded()
}

/**
 * fetchAsImpersonation sends an API request with the view-as token. On a 401
 * it renews once and retries; if the session is over it ends view-as mode.
 * It never runs the normal sign-in refresh and never clears stored sessions.
 */
export async function fetchAsImpersonation(apiBase: string, path: string, init: RequestInit = {}): Promise<Response> {
  const url = `${apiBase}${path}`
  let response = await fetch(url, impersonationRequestInit(init))
  if (response.status === 401) {
    const renewed = await refreshImpersonation(apiBase)
    if (renewed === 'failed') throw new Error('Could not renew the view-as session.')
    if (renewed === 'ok') {
      response = await fetch(url, impersonationRequestInit(init))
    }
    if (renewed === 'ended' || response.status === 401) {
      markImpersonationEnded()
    }
  }
  return response
}

let renewTimer: ReturnType<typeof setInterval> | null = null

/** startImpersonationRenewal renews the token about every 4 minutes until the session ends. */
export function startImpersonationRenewal(apiBase: string): void {
  stopImpersonationRenewal()
  const tick = async () => {
    const session = readImpersonation()
    if (!session || Date.parse(session.session_expires_at) <= Date.now()) {
      markImpersonationEnded()
      return
    }
    if ((await refreshImpersonation(apiBase)) === 'ended') markImpersonationEnded()
  }
  renewTimer = setInterval(() => void tick(), RENEW_INTERVAL_MS)
}

export function stopImpersonationRenewal(): void {
  if (renewTimer !== null) {
    clearInterval(renewTimer)
    renewTimer = null
  }
}

/** resetImpersonationStateForTests clears module state between tests. */
export function resetImpersonationStateForTests(): void {
  ended = false
  endedListeners.clear()
  readOnlyHandler = null
  refreshing = null
  stopImpersonationRenewal()
}
