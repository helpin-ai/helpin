import { createRootRoute, createRoute, createRouter, Outlet, redirect } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { ThemeProvider } from 'next-themes'

import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'

import { AdminLayout } from './components/AdminLayout'
import { errorMessage } from './lib/format'
import { adminMeQuery } from './hooks/useAdmin'
import { AdminApiError } from './lib/adminApi'
import { ChatPlaygroundPage } from './pages/ChatPlaygroundPage'
import { AuditPage } from './pages/AuditPage'
import { DemoDetailPage, DemosPage } from './pages/DemosPages'
import {
  EmailDiagnosticsPage,
  EmailQueuePage,
  InboundEmailDetailPage,
  InboundEmailsPage,
  WebhookEventDetailPage,
  WebhookEventsPage,
} from './pages/EmailOpsPages'
import { ImpersonationsPage } from './pages/ImpersonationsPage'
import { OrganizationDetailPage, OrganizationsPage, WorkspaceDetailPage, WorkspacesPage } from './pages/DirectoryPages'
import { SignInPage } from './pages/SignInPage'
import { UserDetailPage } from './pages/UserDetailPage'
import { UsersPage } from './pages/UsersPage'

/** createAdminRouter builds the admin console's own route tree. */
export function createAdminRouter(queryClient: QueryClient) {
  const rootRoute = createRootRoute({
    component: () => (
      <ThemeProvider attribute="class" forcedTheme="light" disableTransitionOnChange>
        <TooltipProvider>
          <Outlet />
          <Toaster closeButton />
        </TooltipProvider>
      </ThemeProvider>
    ),
  })
  const signInRoute = createRoute({ getParentRoute: () => rootRoute, path: '/sign-in', component: SignInPage })
  // Every other page needs an admin session; /me refreshes it once on a 401.
  const appRoute = createRoute({
    getParentRoute: () => rootRoute,
    id: 'app',
    beforeLoad: async () => {
      try {
        await queryClient.ensureQueryData(adminMeQuery)
      } catch (error) {
        if (error instanceof AdminApiError && error.status === 401) throw redirect({ href: '/sign-in' })
        throw error
      }
    },
    component: AdminLayout,
  })
  const indexRoute = createRoute({
    getParentRoute: () => appRoute,
    path: '/',
    beforeLoad: () => {
      throw redirect({ href: '/users' })
    },
  })
  const usersRoute = createRoute({ getParentRoute: () => appRoute, path: '/users', component: UsersPage })
  const userRoute = createRoute({
    getParentRoute: () => appRoute,
    path: '/users/$userId',
    component: function UserRoute() {
      const { userId } = userRoute.useParams()
      return <UserDetailPage key={userId} userId={userId} />
    },
  })
  const organizationsRoute = createRoute({ getParentRoute: () => appRoute, path: '/organizations', component: OrganizationsPage })
  const organizationRoute = createRoute({
    getParentRoute: () => appRoute,
    path: '/organizations/$orgId',
    component: function OrganizationRoute() {
      const { orgId } = organizationRoute.useParams()
      return <OrganizationDetailPage orgId={orgId} />
    },
  })
  const workspacesRoute = createRoute({ getParentRoute: () => appRoute, path: '/workspaces', component: WorkspacesPage })
  const workspaceRoute = createRoute({
    getParentRoute: () => appRoute,
    path: '/workspaces/$workspaceId',
    component: function WorkspaceRoute() {
      const { workspaceId } = workspaceRoute.useParams()
      return <WorkspaceDetailPage workspaceId={workspaceId} />
    },
  })
  const auditRoute = createRoute({ getParentRoute: () => appRoute, path: '/audit', component: AuditPage })
  const impersonationsRoute = createRoute({ getParentRoute: () => appRoute, path: '/impersonations', component: ImpersonationsPage })
  const inboundRoute = createRoute({ getParentRoute: () => appRoute, path: '/email/inbound', component: InboundEmailsPage })
  const inboundDetailRoute = createRoute({
    getParentRoute: () => appRoute,
    path: '/email/inbound/$inboundId',
    component: function InboundRoute() {
      const { inboundId } = inboundDetailRoute.useParams()
      return <InboundEmailDetailPage key={inboundId} inboundId={inboundId} />
    },
  })
  const queueRoute = createRoute({ getParentRoute: () => appRoute, path: '/email/queue', component: EmailQueuePage })
  const diagnosticsRoute = createRoute({ getParentRoute: () => appRoute, path: '/email/diagnostics', component: EmailDiagnosticsPage })
  const webhooksRoute = createRoute({ getParentRoute: () => appRoute, path: '/email/webhooks', component: WebhookEventsPage })
  const webhookRoute = createRoute({
    getParentRoute: () => appRoute,
    path: '/email/webhooks/$eventId',
    component: function WebhookRoute() {
      const { eventId } = webhookRoute.useParams()
      return <WebhookEventDetailPage eventId={eventId} />
    },
  })
  const demosRoute = createRoute({ getParentRoute: () => appRoute, path: '/demos', component: DemosPage })
  const demoRoute = createRoute({
    getParentRoute: () => appRoute,
    path: '/demos/$demoId',
    component: function DemoRoute() {
      const { demoId } = demoRoute.useParams()
      return <DemoDetailPage demoId={demoId} />
    },
  })

  const routeTree = rootRoute.addChildren([
    signInRoute,
    appRoute.addChildren([
      indexRoute,
      createRoute({ getParentRoute: () => appRoute, path: '/chat-playground', component: ChatPlaygroundPage }),
      usersRoute,
      userRoute,
      organizationsRoute,
      organizationRoute,
      workspacesRoute,
      workspaceRoute,
      auditRoute,
      impersonationsRoute,
      inboundRoute,
      inboundDetailRoute,
      queueRoute,
      diagnosticsRoute,
      webhooksRoute,
      webhookRoute,
      demosRoute,
      demoRoute,
    ]),
  ])
  return createRouter({
    routeTree,
    defaultErrorComponent: ({ error }) => (
      <p role="alert" className="p-6 text-sm text-quiet-accent">
        {errorMessage(error)}
      </p>
    ),
  })
}
