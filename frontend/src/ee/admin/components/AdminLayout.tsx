import { Outlet, useRouter, useRouterState } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'

import { QuietPageViewport, QuietTextAction } from '@/components/design-system/quiet'
import {
  Briefcase01Icon,
  Building03Icon,
  Clock01Icon,
  Logout01Icon,
  Mail01Icon,
  SparklesIcon,
  UserIcon,
  ViewIcon,
} from '@/lib/icons'
import { cn } from '@/lib/utils'

import { useAdminCan, useAdminMe, useDemosAvailable } from '../hooks/useAdmin'
import { AdminApiError, adminApi, type AdminPermission } from '../lib/adminApi'
import { errorMessage } from '../lib/format'
import { AdminLink } from './AdminParts'

type NavItem = { to: string; label: string; icon: typeof UserIcon; permission: AdminPermission }

const navItems: NavItem[] = [
  { to: '/chat-playground', label: 'Chat Playground', icon: SparklesIcon, permission: 'admin.playground.use' },
  { to: '/users', label: 'Users', icon: UserIcon, permission: 'admin.users.read' },
  { to: '/organizations', label: 'Organizations', icon: Building03Icon, permission: 'admin.orgs.read' },
  { to: '/workspaces', label: 'Workspaces', icon: Briefcase01Icon, permission: 'admin.orgs.read' },
  { to: '/impersonations', label: 'View-as sessions', icon: ViewIcon, permission: 'admin.audit.read' },
  { to: '/audit', label: 'Audit log', icon: Clock01Icon, permission: 'admin.audit.read' },
  { to: '/email/inbound', label: 'Inbound email', icon: Mail01Icon, permission: 'admin.email_ops.read' },
  { to: '/email/queue', label: 'Email queue', icon: Mail01Icon, permission: 'admin.email_ops.read' },
  { to: '/email/diagnostics', label: 'Email diagnostics', icon: Mail01Icon, permission: 'admin.email_ops.read' },
  { to: '/email/webhooks', label: 'Email webhooks', icon: Mail01Icon, permission: 'admin.email_ops.read' },
  { to: '/demos', label: 'Demos', icon: SparklesIcon, permission: 'admin.demos.read' },
]

export function AdminLayout() {
  const router = useRouter()
  const queryClient = useQueryClient()
  const pathname = useRouterState({ select: (state) => state.location.pathname })
  const { data: me } = useAdminMe()
  const can = useAdminCan()
  const { data: demosAvailable } = useDemosAvailable(can('admin.demos.read'))
  // Demos shows only once the server confirms demo provisioning is on.
  const visible = navItems.filter((item) => can(item.permission) && (item.to !== '/demos' || demosAvailable === true))

  const [signingOut, setSigningOut] = useState(false)
  const signOut = async () => {
    setSigningOut(true)
    try {
      await adminApi.signOut()
    } catch (error) {
      // 401: the session is already over. Anything else: it may still be live, so stay and let them retry.
      if (!(error instanceof AdminApiError && error.status === 401)) {
        toast.error(`Sign-out didn't finish: ${errorMessage(error)}`)
        return
      }
    } finally {
      setSigningOut(false)
    }
    queryClient.clear()
    router.history.push('/sign-in')
  }

  return (
    <div className="flex h-screen flex-col bg-background text-quiet-text-primary">
      <div className="border-b border-quiet-divider-strong px-4 py-1.5 text-[12px] text-quiet-text-secondary">
        Admin console · every change is audited
      </div>
      <div className="flex min-h-0 flex-1">
        <nav aria-label="Admin sections" className="flex w-56 shrink-0 flex-col border-r border-quiet-divider-strong px-3 py-4">
          <div className="px-2 pb-4 text-[13.5px] font-semibold tracking-[-0.008em]">Helpin admin</div>
          <ul className="space-y-0.5">
            {visible.map(({ to, label, icon: Icon }) => {
              const active = pathname === to || pathname.startsWith(`${to}/`)
              return (
                <li key={to}>
                  <AdminLink
                    to={to}
                    className={cn(
                      'flex items-center gap-2 rounded-md px-2 py-1.5 text-sm transition-colors hover:bg-quiet-hover',
                      active ? 'font-semibold text-quiet-text-primary' : 'text-quiet-text-secondary',
                    )}
                  >
                    <Icon className="h-[15px] w-[15px] shrink-0" aria-hidden="true" />
                    {label}
                  </AdminLink>
                </li>
              )
            })}
          </ul>
          <div className="mt-auto space-y-2 border-t border-quiet-divider-light px-2 pt-3">
            <div className="truncate text-[12.5px] text-quiet-text-tertiary" title={me?.email}>
              {me?.email}
            </div>
            <div className="text-[11.5px] uppercase tracking-[0.03em] text-quiet-muted">{me?.role || 'No role'}</div>
            <QuietTextAction onClick={signOut} disabled={signingOut} className="gap-1.5">
              <Logout01Icon className="h-4 w-4" aria-hidden="true" />
              {signingOut ? 'Signing out…' : 'Sign out'}
            </QuietTextAction>
          </div>
        </nav>
        <main className="min-w-0 flex-1">
          <QuietPageViewport>
            {me && me.permissions.length === 0 ? (
              <div className="max-w-xl space-y-2 py-8">
                <h1 className="text-[20px] font-semibold tracking-[-0.018em]">Your account has no admin console permissions</h1>
                <p className="text-sm leading-[1.6] text-quiet-text-secondary">
                  Ask an operator to add your email to the admin or support list.
                </p>
              </div>
            ) : (
              <Outlet />
            )}
          </QuietPageViewport>
        </main>
      </div>
    </div>
  )
}
