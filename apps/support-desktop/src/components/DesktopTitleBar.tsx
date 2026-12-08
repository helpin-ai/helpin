import { useRouterState } from '@tanstack/react-router'
import { usesOverlayTitleBar } from '@desktop/lib/desktopHost'

/**
 * Drag strip for pages without the inbox sidebar (sign-in, workspace picker).
 * The inbox drags by the space above its sidebar instead, so its headers stay clickable.
 */
export function DesktopTitleBar() {
  const onInbox = useRouterState({
    select: (state) => state.matches.some((match) => match.routeId === '/w/$slug/support' || match.routeId === '/w/$slug/support/$conversationId'),
  })
  if (!usesOverlayTitleBar() || onInbox) return null
  return <div data-tauri-drag-region className="fixed inset-x-0 top-0 z-50 h-7" />
}
