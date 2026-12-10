import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { TableBody, TableCell, TableRow } from '@/components/ui/table'
import { describeReportTrend, formatReportDuration, formatReportPercent, formatReportRating, formatReportShare } from '@/lib/supportReportFormat'
import type { SupportReportTopic } from '@/lib/supportReportTypes'
import { ReportChange, ReportTable } from './ReportLayout'
import { ReportSortHeader } from './ReportSortHeader'
import { useReportTableSort, type ReportSortColumn } from './useReportTableSort'

const COLLAPSED_TOPICS = 8

function TopicCount({ count, total, rate }: { count?: number; total: number; rate?: number | null }) {
  // Older report responses have AI rates only.
  if (count === undefined) return formatReportPercent(rate)
  return (
    <>
      {count.toLocaleString()}
      {total > 0 && <span className="text-xs text-quiet-text-tertiary"> ({formatReportShare(count, total)})</span>}
    </>
  )
}

interface ReportTopicsTableProps {
  topics: SupportReportTopic[]
  /** New conversations in the period, the base of each topic's share. */
  totalCreated: number
  workspaceSlug: string
  /** Support search filters matching the report's period and inbox. */
  searchFilters: { created_from: string; mailbox_ids?: string }
}

/**
 * One row per tag, busiest first, with conversations without a tag last.
 * Each tag opens Support search narrowed to that tag and the report period.
 */
export function ReportTopicsTable({ topics, totalCreated, workspaceSlug, searchFilters }: ReportTopicsTableProps) {
  const [showAll, setShowAll] = useState(false)
  const tagged = topics.filter((topic) => topic.tag_id)
  const untagged = topics.find((topic) => !topic.tag_id)
  const hasRatings = topics.some((topic) => topic.csat_responses > 0)
  // Older reports display only the rate in these columns. Sort by the value the table shows.
  const hasResolutionCounts = topics.some((topic) => topic.ai_resolved !== undefined)
  const hasHandoffCounts = topics.some((topic) => topic.ai_handoffs !== undefined)
  const columns: ReportSortColumn<SupportReportTopic>[] = [
    { label: 'Topic', value: (row) => row.name, firstDirection: 'ascending', className: 'text-left' },
    { label: 'New', value: (row) => row.conversations_created,
      definition: 'New conversations with this topic, and their share of all new conversations in the selected inboxes and period.' },
    { label: 'Change', value: (row) => row.conversations_created - row.previous_conversations_created },
    { label: 'AI resolved', value: (row) => hasResolutionCounts ? row.ai_resolved ?? null : row.ai_resolution_rate,
      definition: 'Conversations the AI resolved, and their share of conversations the AI joined for this topic.' },
    { label: 'Handed off', value: (row) => hasHandoffCounts ? row.ai_handoffs ?? null : row.ai_handoff_rate,
      definition: 'Conversations the AI handed to the team, and their share of conversations the AI joined for this topic.' },
    { label: 'First team response', value: (row) => row.first_human_response.median_seconds, firstDirection: 'ascending' },
    { label: 'Resolution', value: (row) => row.resolution.median_seconds, firstDirection: 'ascending' },
  ]
  if (hasRatings) columns.push({ label: 'CSAT', value: (row) => row.csat_responses ? row.csat_average : null })
  const { sortedRows, sort, onSort } = useReportTableSort(tagged, columns, 'New')
  if (topics.length === 0) {
    return (
      <p className="py-2 text-sm text-quiet-text-tertiary">
        No conversations in this period.
      </p>
    )
  }
  const visible = showAll ? sortedRows : sortedRows.slice(0, COLLAPSED_TOPICS)
  const rows = untagged ? [...visible, untagged] : visible
  const multiTagged = topics.reduce((sum, topic) => sum + topic.conversations_created, 0) > totalCreated

  return (
    <div className="space-y-2">
      <ReportTable aria-label="Conversations by tag">
        <ReportSortHeader columns={columns} sort={sort} onSort={onSort} />
        <TableBody>
          {rows.map((topic) => {
            const trend = describeReportTrend(topic.conversations_created, topic.previous_conversations_created, { better: 'up', includeCount: true })
            return (
              <TableRow key={topic.tag_id || 'untagged'}>
                <TableCell>
                  {topic.tag_id ? (
                    <Link
                      to="/w/$slug/support/search"
                      params={{ slug: workspaceSlug }}
                      search={{ tag_ids: topic.tag_id, ...searchFilters }}
                      className="inline-flex max-w-36 @2xl:max-w-[240px] items-center gap-2 hover:underline"
                    >
                      <span className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: topic.color || 'var(--muted-foreground)' }} />
                      <span className="truncate">{topic.name}</span>
                    </Link>
                  ) : (
                    <span className="text-quiet-text-tertiary">No tag</span>
                  )}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  <TopicCount count={topic.conversations_created} total={totalCreated} />
                </TableCell>
                <TableCell className="text-right text-xs tabular-nums">
                  {trend ? <ReportChange trend={trend} /> : '—'}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  <TopicCount count={topic.ai_resolved} total={topic.ai_involved} rate={topic.ai_resolution_rate} />
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  <TopicCount count={topic.ai_handoffs} total={topic.ai_involved} rate={topic.ai_handoff_rate} />
                </TableCell>
                <TableCell className="text-right tabular-nums">{formatReportDuration(topic.first_human_response.median_seconds)}</TableCell>
                <TableCell className="text-right tabular-nums">{formatReportDuration(topic.resolution.median_seconds)}</TableCell>
                {hasRatings && <TableCell className="text-right tabular-nums">
                  {topic.csat_responses ? `${formatReportRating(topic.csat_average)} (${topic.csat_responses})` : '—'}
                </TableCell>}
              </TableRow>
            )
          })}
        </TableBody>
      </ReportTable>
      {tagged.length === 0 && <p className="text-xs text-quiet-text-tertiary">None of the conversations in this period have tags.</p>}
      {tagged.length > COLLAPSED_TOPICS || multiTagged ? (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] text-quiet-text-tertiary">
          {tagged.length > COLLAPSED_TOPICS ? (
            <Button variant="link" size="sm" className="h-auto px-0" onClick={() => setShowAll((value) => !value)}>
              {showAll ? 'Show fewer' : `Show all ${tagged.length} topics`}
            </Button>
          ) : null}
          {multiTagged ? <span>Conversations with several tags count under each tag.</span> : null}
        </div>
      ) : null}
    </div>
  )
}
