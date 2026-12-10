import { useState } from 'react'
import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { getInitials } from '@/lib/initials'
import { formatReportDuration, formatReportRating } from '@/lib/supportReportFormat'
import type { SupportReportTeammate } from '@/lib/supportReportTypes'
import { MetricLabel, ReportSection, ReportShareCell, ReportShareHead, ReportTable } from './ReportLayout'

type Column = 'resolved' | 'replies_sent' | 'first_human_response' | 'csat_average'
type Sort = { key: Column; direction: 'ascending' | 'descending' }

export function ReportTeam({ teammates }: { teammates: SupportReportTeammate[] }) {
  const [sort, setSort] = useState<Sort>({ key: 'resolved', direction: 'descending' })
  const hasRatings = teammates.some((teammate) => teammate.csat_responses > 0)
  const totalResolved = teammates.reduce((total, teammate) => total + teammate.resolved, 0)
  const totalReplies = teammates.reduce((total, teammate) => total + teammate.replies_sent, 0)
  const value = (row: SupportReportTeammate) => sort.key === 'first_human_response' ? row.first_human_response.median_seconds : row[sort.key]
  const rows = [...teammates].sort((a, b) => {
    const left = value(a)
    const right = value(b)
    if (left === right) return 0
    if (left === null) return 1
    if (right === null) return -1
    return sort.direction === 'ascending' ? left - right : right - left
  })
  function toggleSort(key: Column) {
    const ascending = key === sort.key ? sort.direction === 'descending' : key === 'first_human_response'
    setSort({ key, direction: ascending ? 'ascending' : 'descending' })
  }

  function sortableHeader(key: Column, label: string, definition?: string) {
    const paired = key === 'resolved' || key === 'replies_sent'
    return (
      <TableHead scope="col" className={paired ? 'pr-0 text-right' : 'text-right'} aria-sort={sort.key === key ? sort.direction : undefined}>
        <button type="button" className="inline-flex items-center gap-1 rounded-sm hover:text-quiet-text-primary focus-visible:outline-2" onClick={() => toggleSort(key)}>
          {label}
          {sort.key === key && <span aria-hidden="true">{sort.direction === 'ascending' ? '↑' : '↓'}</span>}
        </button>
        {definition && <span className="ml-1 inline-flex align-middle"><MetricLabel label={label} definition={definition} iconOnly /></span>}
      </TableHead>
    )
  }

  return (
    <ReportSection title="Teammate activity">
      {teammates.length === 0 ? (
        <p className="text-sm text-quiet-text-tertiary">No teammate replies or resolutions in this period.</p>
      ) : (
        <ReportTable aria-label="Teammate activity" className="max-w-5xl">
          <TableHeader>
            <TableRow>
              <TableHead>Teammate</TableHead>
              {sortableHeader('resolved', 'Resolved')}
              <ReportShareHead of="resolutions credited to the teammates shown" />
              {sortableHeader('replies_sent', 'Replies sent')}
              <ReportShareHead of="replies sent by the teammates shown" />
              {sortableHeader('first_human_response', 'First response', 'The median wait for a first team reply in conversations where this teammate sent that reply.')}
              {hasRatings && sortableHeader('csat_average', 'CSAT')}
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((teammate) => (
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
