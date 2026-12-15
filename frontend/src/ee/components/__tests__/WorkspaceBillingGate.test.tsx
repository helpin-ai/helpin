// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { expect, it, vi } from 'vitest'
import type { WorkspaceBillingSummary } from '@/lib/types'
import { WorkspaceBillingGate } from '../WorkspaceBillingNotice'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

it.each([true, false])('only mounts the permitted workspace screen during a slow redirect (locked=%s)', async locked => {
  const support = vi.fn(() => <p>Support</p>)
  let finishBilling!: () => void
  const billingReady = new Promise<void>(resolve => { finishBilling = resolve })
  const rootRoute = createRootRoute()
  const auth = createRoute({ getParentRoute: () => rootRoute, id: '_authenticated' })
  const workspace = createRoute({
    getParentRoute: () => auth,
    path: 'w/$slug',
    component: () => (
      <WorkspaceBillingGate slug="acme" billing={{ locked } as WorkspaceBillingSummary}>
        <Outlet />
      </WorkspaceBillingGate>
    ),
  })
  const inbox = createRoute({ getParentRoute: () => workspace, path: 'support', component: support })
  const billing = createRoute({
    getParentRoute: () => workspace,
    path: 'settings/billing',
    loader: () => billingReady,
    component: () => <p>Billing</p>,
  })
  const router = createRouter({
    defaultPendingMinMs: 0,
    routeTree: rootRoute.addChildren([auth.addChildren([workspace.addChildren([inbox, billing])])]),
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
      expect(container.textContent).toBe('Support')
    }
  } finally {
    finishBilling()
    await act(async () => root.unmount())
    scroll.mockRestore()
  }
})
