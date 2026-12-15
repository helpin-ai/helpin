import { Suspense } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { Route } from '@/routes/_authenticated/w/$slug/settings/billing'

vi.mock('@tanstack/react-router', async importOriginal => ({
  ...await importOriginal<typeof import('@tanstack/react-router')>(),
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/w/workspace/settings/billing', hash: '' }),
}))

vi.mock('@/ee/pages/settings/BillingSettingsPage', () => ({
  BillingSettingsPage: () => <h1>Billing</h1>,
}))

it('renders Billing without suspending again once the route has loaded', async () => {
  vi.spyOn(Route, 'useSearch').mockReturnValue({ choose_plan: undefined })
  const BillingRoute = Route.options.component!
  await BillingRoute.preload?.()
  const html = renderToStaticMarkup(
    <Suspense fallback="Loading">
      <BillingRoute />
    </Suspense>,
  )
  expect(html).toContain('<h1>Billing</h1>')
})
