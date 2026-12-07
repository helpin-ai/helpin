import { useEffect } from 'react'
import { defaultStringifySearch, useBlocker, useRouter } from '@tanstack/react-router'
import { useDealPanelStore } from '@/stores/dealPanelStore'
import { useTaskPanelStore } from '@/stores/taskPanelStore'
import { useContactPanelStore } from '@desktop/lib/contactPanelStore'
import { openInSystemBrowser, openWorkspaceWebUrl } from '@desktop/lib/webApp'

// Routes this app renders. Every other route is a web-app page.
const DESKTOP_ROUTES = new Set(['/', '/login', '/no-workspace', '/w/$slug/support', '/w/$slug/support/$conversationId'])

/**
 * Opens a web-app page without leaving the inbox: tasks, deals and contacts in
 * a panel over it, anything else in the system browser. Returns false for
 * routes this app renders itself.
 */
function openWithoutLeaving(routeId: string, params: Record<string, string>, path: string): boolean {
  if (DESKTOP_ROUTES.has(routeId)) return false
  if (routeId === '/w/$slug/pm/tasks/$taskId') useTaskPanelStore.getState().openTask(params.taskId)
  else if (routeId === '/w/$slug/crm/deals/$dealId') useDealPanelStore.getState().openDeal(params.dealId)
  else if (routeId === '/w/$slug/crm/contacts/$contactId') useContactPanelStore.getState().open(params.contactId)
  else openWorkspaceWebUrl(path)
  return true
}

/**
 * Keeps links to web-app pages from replacing the inbox with an "Open in
 * browser" page. The stub routes in router.tsx still render for a direct load.
 */
export function DesktopNavigationGuard() {
  const router = useRouter()

  useBlocker({
    shouldBlockFn: ({ next }) => openWithoutLeaving(
      next.routeId,
      next.params as Record<string, string>,
      next.pathname + defaultStringifySearch(next.search as Record<string, unknown>),
    ),
    enableBeforeUnload: false,
  })

  // Links with target="_blank" skip the router, so catch them here.
  useEffect(() => {
    const onClick = (event: MouseEvent) => {
      if (event.defaultPrevented || event.button !== 0) return
      const anchor = event.target instanceof Element ? event.target.closest('a[href]') : null
      if (!(anchor instanceof HTMLAnchorElement) || anchor.target !== '_blank') return
      event.preventDefault()
      const url = new URL(anchor.href)
      if (url.origin !== window.location.origin) {
        void openInSystemBrowser(url.href)
        return
      }
      const match = router.matchRoutes(url.pathname, {}).at(-1)
      if (!match || !openWithoutLeaving(match.routeId, match.params as Record<string, string>, url.pathname + url.search)) {
        void router.navigate({ href: url.pathname + url.search })
      }
    }
    document.addEventListener('click', onClick, true)
    return () => document.removeEventListener('click', onClick, true)
  }, [router])

  return null
}
