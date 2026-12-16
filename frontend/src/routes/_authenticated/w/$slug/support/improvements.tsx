import { createFileRoute } from '@tanstack/react-router'
import { SupportImprovementsPage } from '@/pages/support/improvements/SupportImprovementsPage'
import type { ImprovementLocation } from '@/lib/services/supportImprovementsService'

function RouteComponent() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <SupportImprovementsPage
      search={search}
      onNavigate={(next, replace) => void navigate({ search: next, replace })}
    />
  )
}

export const Route = createFileRoute(
  '/_authenticated/w/$slug/support/improvements',
)({
  validateSearch: (input: Record<string, unknown>): ImprovementLocation => ({
    replay: input.replay === 1 || input.replay === '1' ? 1 : undefined,
    view: input.view === 'following' ? 'following' : undefined,
    page:
      typeof input.page === 'number' &&
      Number.isSafeInteger(input.page) &&
      input.page > 1
        ? input.page
        : undefined,
    item:
      typeof input.item === 'string' && input.item.length < 100
        ? input.item
        : undefined,
  }),
  component: RouteComponent,
})
