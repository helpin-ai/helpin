// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { expect, it, vi } from 'vitest'
import type { WorkspaceBillingSummary } from '@/lib/types'
import { WorkspaceBillingGate, WorkspaceBillingNotice } from '../WorkspaceBillingNotice'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

it.each([
  { app: 'web', locked: true },
  { app: 'web', locked: false },
  { app: 'desktop', locked: true },
  { app: 'desktop', locked: false },
])('only mounts the permitted workspace screen during a slow redirect ($app, locked=$locked)', async ({ app, locked }) => {
  const support = vi.fn(() => <p>Support</p>)
  let finishBilling!: () => void
  const billingReady = new Promise<void>(resolve => { finishBilling = resolve })
  const summary = { locked, status: 'past_due' } as WorkspaceBillingSummary
  const Gate = () => (
    <WorkspaceBillingGate slug="acme" billing={summary}>
      <WorkspaceBillingNotice slug="acme" billing={summary} isOwner />
      <Outlet />
    </WorkspaceBillingGate>
  )
  // Desktop registers the same URLs directly under the root, without the web auth layout.
  const desktop = app === 'desktop'
  const rootRoute = createRootRoute({ component: desktop ? Gate : Outlet })
  const auth = createRoute({ getParentRoute: () => rootRoute, id: '_authenticated' })
  const workspace = createRoute({ getParentRoute: () => auth, path: 'w/$slug', component: Gate })
  const getParentRoute = () => desktop ? rootRoute : workspace
  const inbox = createRoute({
    getParentRoute,
    path: desktop ? '/w/$slug/support' : 'support',
    component: support,
  })
  const billing = createRoute({
    getParentRoute,
    path: desktop ? '/w/$slug/settings/billing' : 'settings/billing',
    loader: () => billingReady,
    component: () => <p>Billing</p>,
  })
  const screens = [inbox, billing]
  const router = createRouter({
    defaultPendingMinMs: 0,
    routeTree: rootRoute.addChildren(desktop ? screens : [auth.addChildren([workspace.addChildren(screens)])]),
    history: createMemoryHistory({ initialEntries: ['/w/acme/support'] }),
  })
  const container = document.createElement('div')
  const scroll = vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  const root = createRoot(container)
  try {
    await act(async () => {
      await router.load()
      root.render(<RouterProvider router={router} />)
    })
    if (locked) {
      expect(router.state.location.pathname).toBe('/w/acme/settings/billing')
      expect(support).not.toHaveBeenCalled()
      await act(async () => { finishBilling() })
      expect(container.textContent).toBe('Billing')
      expect(support).not.toHaveBeenCalled()
    } else {
      expect(container.textContent).toContain('Support')
      expect(container.textContent).toContain('Payment needs attention')
      expect(container.querySelector('a')?.pathname).toBe('/w/acme/settings/billing')
    }
  } finally {
    finishBilling()
    await act(async () => root.unmount())
    scroll.mockRestore()
  }
})
