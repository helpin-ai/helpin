import { createFileRoute } from '@tanstack/react-router'
import { SupportReportsPage } from '@/components/support/reports/SupportReportsPage'
import { parseSupportReportSearch } from '@/lib/supportReportFormat'

function RouteComponent() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return <SupportReportsPage search={search} onChange={(changes) => void navigate({ search: (current) => ({ ...current, ...changes }) })} />
}

export const Route = createFileRoute('/_authenticated/w/$slug/support/reports')({
  validateSearch: parseSupportReportSearch,
  component: RouteComponent,
})
