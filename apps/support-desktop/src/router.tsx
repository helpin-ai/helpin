import { useEffect } from 'react'
import {
  Link,
  Navigate,
  Outlet,
  createRootRouteWithContext,
  createRoute,
  createRouter,
  redirect,
} from '@tanstack/react-router'
import { ThemeProvider, useTheme } from 'next-themes'
import { ConfirmProvider } from '@/components/ui/confirm-dialog'
import { TooltipProvider } from '@/components/ui/tooltip'
import { useQuery } from '@tanstack/react-query'
import { workspacesService } from '@/lib/services/workspacesService'
import { useAuthStore } from '@/stores/authStore'
import { SessionRetry } from '@/components/auth/SessionRetry'
import type { User } from '@/lib/types'
import { DesktopNavigationGuard } from '@desktop/components/DesktopNavigationGuard'
import { DesktopTitleBar } from '@desktop/components/DesktopTitleBar'
import { LoginPage } from '@desktop/pages/login-page'
import { OpenInWebPage } from '@desktop/pages/open-in-web-page'
import { SupportWorkspacePage } from '@desktop/pages/support-workspace-page'
import { NoWorkspacePage } from '@desktop/pages/no-workspace-page'
import { pickLandingWorkspace } from '@desktop/lib/landingWorkspace'

export interface RouterContext {
  auth: {
    user: User | null
    loading: boolean
    serverUnreachable: boolean
  }
}

function requireAuth({ context }: { context: RouterContext }) {
  if (!context.auth.loading && !context.auth.user && !context.auth.serverUnreachable) {
    throw redirect({ to: '/login' })
  }
}

const rootRoute = createRootRouteWithContext<RouterContext>()({
  component: RootComponent,
  notFoundComponent: NotFoundComponent,
})

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  component: IndexPage,
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  component: LoginRouteComponent,
})

// The web workspace list (shared components still link to it). The app itself lands
// straight in an inbox and switches workspaces from the sidebar.
const workspacesRoute = webPageRoute('/workspaces')

const noWorkspaceRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/no-workspace',
  beforeLoad: requireAuth,
  component: NoWorkspacePage,
})

const supportWorkspaceRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/support',
  beforeLoad: requireAuth,
  component: SupportWorkspacePage,
})

const supportConversationRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/support/$conversationId',
  beforeLoad: requireAuth,
  component: SupportWorkspacePage,
})

const crmContactRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/crm/contacts/$contactId',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open CRM Contact"
      pathBuilder={({ slug, contactId }) => `/w/${slug}/crm/contacts/${contactId}`}
    />
  ),
})

const docsDocumentRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/docs/documents/$docId',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open Document"
      pathBuilder={({ slug, docId }) => `/w/${slug}/docs/documents/${docId}`}
    />
  ),
})

const pmTaskRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/pm/tasks/$taskId',
  beforeLoad: requireAuth,
  // Same search as the web task route; the task panel's agent runs set `run`.
  validateSearch: (search: Record<string, unknown>) => ({
    team: typeof search.team === 'string' ? search.team : undefined,
    run: search.run != null ? String(search.run) : undefined,
  }),
  component: () => (
    <OpenInWebPage
      title="Open Task"
      pathBuilder={({ slug, taskId }) => `/w/${slug}/pm/tasks/${taskId}`}
    />
  ),
})

// "Open in web" stubs for web routes that SHARED support components navigate to
// (e.g. EntityEmbedNodeView links to deals/companies; SupportInboxLayout links to
// chat settings). Declaring them here keeps those components' typed `navigate()`
// calls compiling against this app's router, and routes them to the browser at
// runtime. If web adds a new navigation target the desktop slice reaches, its
// typecheck fails — add a stub here (the CI desktop gate surfaces this in the PR).
const crmDealRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/crm/deals/$dealId',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open CRM Deal"
      pathBuilder={({ slug, dealId }) => `/w/${slug}/crm/deals/${dealId}`}
    />
  ),
})

const crmCompanyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/crm/companies/$companyId',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open CRM Company"
      pathBuilder={({ slug, companyId }) => `/w/${slug}/crm/companies/${companyId}`}
    />
  ),
})

const chatSettingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/settings/chat-general',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open Chat Settings"
      pathBuilder={({ slug }) => `/w/${slug}/settings/chat-general`}
    />
  ),
})

const billingSettingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/settings/billing',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open Billing Settings"
      pathBuilder={({ slug }) => `/w/${slug}/settings/billing`}
    />
  ),
})

const inboxesRoutingSettingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/settings/inboxes-routing',
  beforeLoad: requireAuth,
  validateSearch: (search: Record<string, unknown>) => ({
    tab: typeof search.tab === 'string' ? search.tab : undefined,
    create_inbox: search.create_inbox === true || search.create_inbox === 'true',
  }),
  component: () => (
    <OpenInWebPage
      title="Open Inbox Routing Settings"
      pathBuilder={({ slug }) => `/w/${slug}/settings/inboxes-routing`}
    />
  ),
})

const supportSearchRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/w/$slug/support/search',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open Support Search"
      pathBuilder={({ slug }) => `/w/${slug}/support/search`}
    />
  ),
})

// Stubs for web pages the task, deal and contact panels link to. Clicks never
// reach these (DesktopNavigationGuard opens the browser); they exist so the
// panels' typed navigation compiles and a direct load still has a page.
function webPageRoute<TPath extends string>(path: TPath) {
  return createRoute({
    getParentRoute: () => rootRoute,
    path,
    beforeLoad: requireAuth,
    component: () => (
      <OpenInWebPage
        title="Open in Helpin"
        pathBuilder={(params) => path.replace(/\$(\w+)/g, (_, key: string) => params[key] ?? '')}
      />
    ),
  })
}

const crmContactsRoute = webPageRoute('/w/$slug/crm/contacts')
const crmMeetingRoute = webPageRoute('/w/$slug/crm/meetings/$meetingId')
const pmTasksRoute = webPageRoute('/w/$slug/pm/tasks')
// The search box's "All results" page lives on the web.
const searchRoute = webPageRoute('/w/$slug/search')
const pmObjectiveRoute = webPageRoute('/w/$slug/pm/objectives/$objectiveId')
const pmEpicRoute = webPageRoute('/w/$slug/pm/epics/$epicId')
const pmSprintRoute = webPageRoute('/w/$slug/pm/sprints/$sprintId')
// Without these, /support/coverage and /support/reports matched /support/$conversationId.
const supportImprovementsRoute = webPageRoute('/w/$slug/support/improvements')
const supportCoverageRoute = webPageRoute('/w/$slug/support/coverage')
const supportReportsRoute = webPageRoute('/w/$slug/support/reports')

// Catch-all: any web route this desktop app does not implement natively opens in
// the browser instead of dead-ending on "not found". More specific routes above
// win; this only matches leftover paths at runtime.
const openInWebSplatRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '$',
  beforeLoad: requireAuth,
  component: () => (
    <OpenInWebPage
      title="Open in Helpin"
      pathBuilder={(params) => `/${params._splat ?? ''}`}
    />
  ),
})

const routeTree = rootRoute.addChildren([
  indexRoute,
  loginRoute,
  workspacesRoute,
  noWorkspaceRoute,
  supportWorkspaceRoute,
  supportConversationRoute,
  crmContactRoute,
  crmDealRoute,
  crmCompanyRoute,
  docsDocumentRoute,
  pmTaskRoute,
  crmContactsRoute,
  crmMeetingRoute,
  pmTasksRoute,
  searchRoute,
  pmObjectiveRoute,
  pmEpicRoute,
  pmSprintRoute,
  supportImprovementsRoute,
  supportCoverageRoute,
  supportReportsRoute,
  chatSettingsRoute,
  billingSettingsRoute,
  inboxesRoutingSettingsRoute,
  supportSearchRoute,
  openInWebSplatRoute,
])

export const router = createRouter({
  routeTree,
  context: {
    auth: {
      user: null,
      loading: true,
      serverUnreachable: false,
    },
  },
  defaultPreload: 'intent',
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

/** Listens for Tauri menu "theme-change" events and applies them via next-themes. */
function TauriThemeListener() {
  const { theme, setTheme } = useTheme()

  useEffect(() => {
    let unlisten: (() => void) | undefined

    async function setup() {
      try {
        const { listen } = await import('@tauri-apps/api/event')
        const unlistenFn = await listen<string>('theme-change', (event) => {
          if (event.payload === 'toggle') {
            setTheme(theme === 'dark' ? 'light' : 'dark')
          } else {
            setTheme(event.payload)
          }
        })
        unlisten = unlistenFn
      } catch {
        // Not running inside Tauri (e.g. browser dev mode) — ignore
      }
    }

    setup()
    return () => unlisten?.()
  }, [theme, setTheme])

  return null
}

function RootComponent() {
  const needsRetry = useAuthStore((state) => state.serverUnreachable && !state.user)
  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      <TooltipProvider>
        <ConfirmProvider>
          <TauriThemeListener />
          <DesktopNavigationGuard />
          <DesktopTitleBar />
          {needsRetry ? <SessionRetry /> : <Outlet />}
        </ConfirmProvider>
      </TooltipProvider>
    </ThemeProvider>
  )
}

function IndexPage() {
  const user = useAuthStore((state) => state.user)
  const loading = useAuthStore((state) => state.loading)

  const { data: workspaces, isPending } = useQuery({
    queryKey: ['desktop-index-workspaces'],
    queryFn: async () => {
      const response = await workspacesService.list()
      return response.data ?? []
    },
    enabled: !!user,
    staleTime: 60_000,
  })

  if (loading || (user && isPending)) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <div className="h-8 w-8 animate-spin rounded-full border-b-2 border-primary" />
      </div>
    )
  }

  if (!user) {
    return <Navigate to="/login" />
  }

  const landing = pickLandingWorkspace(workspaces ?? [], user)
  if (!landing) {
    return <Navigate to="/no-workspace" />
  }

  return <Navigate to="/w/$slug/support" params={{ slug: landing.slug }} />
}

function LoginRouteComponent() {
  const user = useAuthStore((state) => state.user)

  if (user) {
    return <Navigate to="/" />
  }

  return <LoginPage />
}

function NotFoundComponent() {
  return (
    <div className="flex min-h-screen items-center justify-center px-6">
      <div className="w-full max-w-md rounded-3xl border border-border/70 bg-card/95 p-8 text-center shadow-lg shadow-black/5">
        <h1 className="text-xl font-semibold">Page not found</h1>
        <p className="mt-2 text-sm text-muted-foreground">
          The support desktop route you requested does not exist.
        </p>
        <Link
          to="/"
          className="mt-6 inline-flex h-10 items-center justify-center rounded-xl bg-primary px-4 text-sm font-medium text-primary-foreground transition hover:opacity-95"
        >
          Back to app
        </Link>
      </div>
    </div>
  )
}
