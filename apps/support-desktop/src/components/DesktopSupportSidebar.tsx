import { useNavigate } from '@tanstack/react-router'
import {
  Sidebar,
  SidebarContent,
  SidebarHeader,
} from '@/components/ui/sidebar'
import { WorkspaceSwitcher } from '@/components/layout/WorkspaceSwitcher'
import { SidebarAccountMenu } from '@/components/layout/sidebar/SidebarAccountMenu'
import { SupportSidebarNav, SupportViewEditor } from '@/components/layout/sidebar/SupportSidebarNav'
import { usePermissions, useWorkspaceAccess } from '@/hooks/queries'
import { useSupportTeammatePresence, useUpdateMySupportTeammatePresence } from '@/hooks/queries/useSupport'
import { buildSettingsHomePath } from '@/lib/settingsDiscovery'
import { getInitials } from '@/lib/utils'
import { useAuthStore } from '@/stores/authStore'
import { usesOverlayTitleBar } from '@desktop/lib/desktopHost'
import { openWorkspaceWebUrl } from '@desktop/lib/webApp'

interface DesktopSupportSidebarProps {
  workspaceId: string
  wsSlug: string
}

export function DesktopSupportSidebar({ workspaceId, wsSlug }: DesktopSupportSidebarProps) {
  const navigate = useNavigate()
  const user = useAuthStore((state) => state.user)
  const signOut = useAuthStore((state) => state.signOut)
  const { data: access } = useWorkspaceAccess(workspaceId)
  const { canManageSettings } = usePermissions(access)
  const { data: teammatePresence = [] } = useSupportTeammatePresence(workspaceId)
  const updateMyPresence = useUpdateMySupportTeammatePresence(workspaceId)
  const myPresence = teammatePresence.find((entry) => entry.user_id === user?.id) ?? null

  return (
    <>
    <Sidebar collapsible="none" className="border-r border-border/70 bg-[#f0f0f2] dark:bg-sidebar">
      <SidebarHeader className="relative p-2 after:absolute after:right-2 after:bottom-0 after:left-2 after:h-px after:bg-border/70 after:[mask-image:linear-gradient(to_right,transparent,black_24px,black_calc(100%-24px),transparent)] dark:after:bg-sidebar-border">
        {/* Room for the macOS traffic lights; dragging here moves the window. */}
        {usesOverlayTitleBar() && <div data-tauri-drag-region className="-mx-2 -mt-2 h-9 shrink-0" />}
        <div className="flex items-center gap-1">
          <div className="min-w-0 flex-1">
            <WorkspaceSwitcher />
          </div>
          <SidebarAccountMenu
            user={user}
            initials={getInitials(user?.full_name || user?.email)}
            presence={myPresence}
            selectedPresenceMode={myPresence?.manual_status ?? 'auto'}
            onPresenceChange={(value) => updateMyPresence.mutate(value === 'auto' ? null : value)}
            // Profile and settings live in the web app.
            onProfile={() => openWorkspaceWebUrl(`/w/${wsSlug}/settings/profile`)}
            onSettings={() => openWorkspaceWebUrl(buildSettingsHomePath(wsSlug))}
            onSignOut={async () => {
              await signOut()
              await navigate({ to: '/login' })
            }}
          />
        </div>
      </SidebarHeader>

      <SidebarContent className="gap-0 px-2 pt-2">
        <SupportSidebarNav
          workspaceId={workspaceId}
          wsSlug={wsSlug}
          canManageSettings={canManageSettings}
          currentUserId={user?.id}
        />
      </SidebarContent>
    </Sidebar>
    <SupportViewEditor workspaceId={workspaceId} wsSlug={wsSlug} canManageSettings={canManageSettings} />
    </>
  )
}
