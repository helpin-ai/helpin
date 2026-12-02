// The admin console opens /impersonate#code=… to start a read-only "view as
// user" tab. main.tsx imports this module first, so the one-time code leaves
// the URL before analytics, the support widget or the router can read it.

function isEntryPath(): boolean {
  return typeof window !== 'undefined' && window.location.pathname.replace(/\/+$/, '') === '/impersonate'
}

/** isImpersonationEntry is true while the tab is opening a view-as session. */
export const isImpersonationEntry = isEntryPath()

let capturedCode: string | null = null

/** captureImpersonationCode moves the code out of the URL fragment and keeps it in memory. */
export function captureImpersonationCode(): void {
  if (!isEntryPath()) return
  const match = /(?:^#|&)code=([^&]+)/.exec(window.location.hash)
  if (match) capturedCode = decodeURIComponent(match[1])
  if (window.location.hash) window.history.replaceState(window.history.state, '', window.location.pathname)
}

/** takeImpersonationCode returns the captured code once. */
export function takeImpersonationCode(): string | null {
  captureImpersonationCode()
  const code = capturedCode
  capturedCode = null
  return code
}

captureImpersonationCode()
