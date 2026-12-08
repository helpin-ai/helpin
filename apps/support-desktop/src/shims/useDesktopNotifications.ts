import { useCallback } from 'react'
import type { WSEvent } from '@/hooks/useWebSocket'

// The web hook shows browser notifications, which the desktop webview can't
// display. The desktop app sends its own OS notifications from
// lib/desktopNotifications.ts instead.
export function useDesktopNotifications(_workspaceId: string) {
  return useCallback(async (_event: WSEvent) => {}, [])
}
