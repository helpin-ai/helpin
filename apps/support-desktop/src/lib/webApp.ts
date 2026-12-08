import { API_BASE } from '@/lib/api'
import { isTauriDesktop } from './desktopHost'

export const WEB_BASE_URL =
  import.meta.env.VITE_WEB_BASE_URL || API_BASE.replace(/\/api\/?$/, '')

export function buildWorkspaceWebUrl(pathname: string) {
  const base = new URL(`${WEB_BASE_URL.replace(/\/+$/, '')}/`)
  const url = new URL(pathname, base)
  if (url.origin !== base.origin) {
    return new URL(`${url.pathname}${url.search}${url.hash}`, base).toString()
  }
  return url.toString()
}

/** Opens a URL in the system browser, not inside the app's webview. */
export async function openInSystemBrowser(url: string) {
  if (isTauriDesktop()) {
    const { openUrl } = await import('@tauri-apps/plugin-opener')
    await openUrl(url)
    return
  }
  window.open(url, '_blank', 'noopener,noreferrer')
}

export function openWorkspaceWebUrl(pathname: string) {
  const url = buildWorkspaceWebUrl(pathname)
  void openInSystemBrowser(url)
  return url
}
