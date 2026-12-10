import { TableBody, TableCell, TableRow } from '@/components/ui/table'
import { getInitials } from '@/lib/initials'
import { formatReportDuration, formatReportRating } from '@/lib/supportReportFormat'
import type { SupportReportTeammate } from '@/lib/supportReportTypes'
import { ReportSection, ReportShareCell, ReportTable } from './ReportLayout'
import { ReportSortHeader } from './ReportSortHeader'
import { useReportTableSort, type ReportSortColumn } from './useReportTableSort'

const columns: ReportSortColumn<SupportReportTeammate>[] = [
  { label: 'Teammate', value: (row) => row.name, firstDirection: 'ascending', className: 'text-left' },
  { label: 'Resolved', value: (row) => row.resolved, className: 'pr-0' },
  { label: 'Share of team resolutions', shortLabel: '%', value: (row) => row.resolved, className: 'w-12 pr-0 pl-2 text-left' },
  { label: 'Replies sent', value: (row) => row.replies_sent, className: 'pr-0' },
  { label: 'Share of team replies', shortLabel: '%', value: (row) => row.replies_sent, className: 'w-12 pr-0 pl-2 text-left' },
  { label: 'First response', value: (row) => row.first_human_response.median_seconds, firstDirection: 'ascending',
    definition: 'The median wait for a first team reply in conversations where this teammate sent that reply.' },
  { label: 'CSAT', value: (row) => row.csat_responses ? row.csat_average : null },
]

export function ReportTeam({ teammates }: { teammates: SupportReportTeammate[] }) {
  const hasRatings = teammates.some((teammate) => teammate.csat_responses > 0)
  const visibleColumns = columns.filter((column) => column.label !== 'CSAT' || hasRatings)
  const { sortedRows, sort, onSort } = useReportTableSort(teammates, visibleColumns, 'Resolved')
  const totalResolved = teammates.reduce((total, teammate) => total + teammate.resolved, 0)
  const totalReplies = teammates.reduce((total, teammate) => total + teammate.replies_sent, 0)

  return (
    <ReportSection title="Teammate activity">
      {teammates.length === 0 ? (
        <p className="text-sm text-quiet-text-tertiary">No teammate replies or resolutions in this period.</p>
      ) : (
        <ReportTable aria-label="Teammate activity" className="max-w-5xl">
          <ReportSortHeader columns={visibleColumns} sort={sort} onSort={onSort} />
          <TableBody>
            {sortedRows.map((teammate) => (
              <TableRow key={teammate.user_id}>
                <TableCell>
                  <span className="flex min-w-0 max-w-40 items-center gap-2 @2xl:max-w-xs">
                    {teammate.avatar_url ? (
                      <img src={teammate.avatar_url} alt="" className="h-6 w-6 shrink-0 rounded-full object-cover" />
                    ) : (
                      <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-muted text-[10px] font-semibold">{getInitials(teammate.name)}</span>
                    )}
                    <span className="truncate" title={teammate.name}>{teammate.name}</span>
                  </span>
                </TableCell>
                <TableCell className="pr-0 text-right tabular-nums">{teammate.resolved.toLocaleString()}</TableCell>
                <ReportShareCell count={teammate.resolved} total={totalResolved} />
                <TableCell className="pr-0 text-right tabular-nums">{teammate.replies_sent.toLocaleString()}</TableCell>
                <ReportShareCell count={teammate.replies_sent} total={totalReplies} />
                <TableCell className="text-right tabular-nums">{formatReportDuration(teammate.first_human_response.median_seconds)}</TableCell>
                {hasRatings && <TableCell className="text-right tabular-nums">
                  {teammate.csat_responses ? `${formatReportRating(teammate.csat_average)} (${teammate.csat_responses})` : '—'}
                </TableCell>}
              </TableRow>
            ))}
          </TableBody>
        </ReportTable>
      )}
    </ReportSection>
  )
}
