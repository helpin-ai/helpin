import { useCallback, useEffect } from 'react'
import { useParams } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useSupportInboxStore } from '@/stores/supportInboxStore'
import { SupportInboxLayout } from '@/components/support/SupportInboxLayout'
import { SidebarInset, SidebarProvider } from '@/components/ui/sidebar'
import { useRealtimeSync } from '@/hooks/useRealtimeSync'
import type { WSEvent } from '@/hooks/useWebSocket'
import { workspacesService } from '@/lib/services/workspacesService'
import { useWorkspaceStore } from '@/stores/workspaceStore'
import { useAuthStore } from '@/stores/authStore'
import { GlobalDealPanel } from '@/components/crm/GlobalDealPanel'
import { GlobalTaskPanel } from '@/components/pm/GlobalTaskPanel'
import { WorkspaceKeyboardShortcuts } from '@/components/layout/WorkspaceKeyboardShortcuts'
import { WorkspaceCommandSearch } from '@/components/layout/WorkspaceCommandSearch'
import { DesktopContactPanel } from '@desktop/components/DesktopContactPanel'
import { DesktopSupportSidebar } from '@desktop/components/DesktopSupportSidebar'
import { rememberLastWorkspace } from '@desktop/lib/landingWorkspace'
import { handleSupportRealtimeEvent, ensureNotificationPermission } from '@desktop/lib/desktopNotifications'

export function SupportWorkspacePage() {
  const params = useParams({ strict: false }) as { slug: string; conversationId?: string }
  const currentWorkspace = useWorkspaceStore((state) => state.currentWorkspace)
  const setCurrentWorkspace = useWorkspaceStore((state) => state.setCurrentWorkspace)
  const currentUserId = useAuthStore((state) => state.user?.id ?? '')
  const selectedConversationId = useSupportInboxStore((state) => state.selectedConversationId)
  const visibleConversationId = params.conversationId ?? selectedConversationId ?? null

  const workspaceQuery = useQuery({
    queryKey: ['desktop-workspace', params.slug],
    queryFn: async () => {
      const response = await workspacesService.getBySlug(params.slug)
      if (response.error || !response.data) {
        throw new Error(response.error || 'Failed to load workspace')
      }
      return response.data
    },
  })

  const workspaceId = workspaceQuery.data?.id ?? ''

  // Request notification permission on mount.
  useEffect(() => {
    ensureNotificationPermission()
  }, [])

  const handleRealtimeEvent = useCallback(
    (event: WSEvent) => {
      handleSupportRealtimeEvent(event, {
        currentUserId,
        selectedConversationId: visibleConversationId,
        workspaceSlug: params.slug,
      })
    },
    [currentUserId, visibleConversationId, params.slug],
  )

  // Same live-update path as the web app; desktop adds OS notifications on top.
  useRealtimeSync(workspaceId, { onEvent: handleRealtimeEvent })

  useEffect(() => {
    if (workspaceQuery.data) {
      setCurrentWorkspace(workspaceQuery.data)
      if (currentUserId) rememberLastWorkspace(currentUserId, workspaceQuery.data.slug)
    }
  }, [currentUserId, setCurrentWorkspace, workspaceQuery.data])

  if (workspaceQuery.isLoading || (workspaceQuery.data && currentWorkspace?.id !== workspaceQuery.data.id)) {
    return (
      <div className="flex h-screen items-center justify-center">
        <div className="h-8 w-8 animate-spin rounded-full border-b-2 border-primary" />
      </div>
    )
  }

  if (workspaceQuery.error || !workspaceQuery.data) {
    return (
      <div className="flex h-screen items-center justify-center">
        <p className="text-sm text-muted-foreground">
          {workspaceQuery.error instanceof Error ? workspaceQuery.error.message : 'Failed to load workspace.'}
        </p>
      </div>
    )
  }

  return (
    <div className="h-screen bg-[radial-gradient(circle_at_20%_20%,rgba(188,214,231,0.75),rgba(245,248,251,0.92)_45%,rgba(187,210,229,0.55)_100%)] dark:bg-none dark:bg-background">
      <div className="h-full w-full overflow-hidden border border-border/70 bg-background/92 shadow-[0_30px_80px_-45px_rgba(15,23,42,0.45)] backdrop-blur dark:bg-background dark:backdrop-blur-none">
      <SidebarProvider className="!min-h-0 h-full">
        <WorkspaceKeyboardShortcuts modules={['support']} currentModule="support" supportDesktop>
          <DesktopSupportSidebar
            workspaceId={workspaceId}
            wsSlug={params.slug}
          />
          <SidebarInset className="relative min-w-0 overflow-hidden">
            <SupportInboxLayout />
          </SidebarInset>
          {/* Tasks, deals and contacts open over the inbox; see DesktopNavigationGuard. */}
          <GlobalTaskPanel workspaceId={workspaceId} />
          {/* Results open through DesktopNavigationGuard: conversations here, tasks in the panel, the rest in the browser. */}
          <WorkspaceCommandSearch />
          <GlobalDealPanel workspaceId={workspaceId} />
          <DesktopContactPanel />
        </WorkspaceKeyboardShortcuts>
      </SidebarProvider>
      </div>
    </div>
  )
}
