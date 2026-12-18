import { createFileRoute } from '@tanstack/react-router'
import { SupportImprovementsPage } from '@/pages/support/improvements/SupportImprovementsPage'
import {
  categories,
  workStatuses,
  sortOptions,
  improvementOptions,
  type ImprovementLocation,
} from '@/lib/services/supportImprovementsService'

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
    q:
      typeof input.q === 'string'
        ? input.q.slice(0, 200) || undefined
        : undefined,
    category: improvementOptions(input.category, categories),
    work: improvementOptions(input.work, workStatuses),
    sort: improvementOptions(input.sort, sortOptions)?.[0],
    replay: input.replay === 1 || input.replay === '1' ? 1 : undefined,
    view:
      input.view === 'following' ||
      input.view === 'resolved' ||
      input.view === 'ignored'
        ? input.view
        : undefined,
    page:
      typeof input.page === 'number' &&
      Number.isSafeInteger(input.page) &&
      input.page > 1 &&
      input.page <= 1_000_000
        ? input.page
        : undefined,
    item:
      typeof input.item === 'string' && input.item.length < 100
        ? input.item
        : undefined,
  }),
  component: RouteComponent,
})
