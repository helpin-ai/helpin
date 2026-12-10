import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { TableBody, TableCell, TableRow } from '@/components/ui/table'
import { formatReportDuration, formatReportRating, reportShare } from '@/lib/supportReportFormat'
import type { SupportReportTopic } from '@/lib/supportReportTypes'
import { ReportChange, ReportShareCell, ReportTable } from './ReportLayout'
import { ReportSortHeader } from './ReportSortHeader'
import { useReportTableSort, type ReportSortColumn } from './useReportTableSort'

const COLLAPSED_TOPICS = 8

const percentColumn = { shortLabel: '%', className: 'w-12 pr-0 pl-2 text-left', showSortTooltip: false }
const volumeChange = (row: SupportReportTopic) => row.conversations_created - row.previous_conversations_created
const percentChange = (row: SupportReportTopic) => reportShare(volumeChange(row), row.previous_conversations_created)

function TopicChangeCells({ topic }: { topic: SupportReportTopic }) {
  const delta = volumeChange(topic)
  const rate = percentChange(topic)
  const tone = delta > 0 ? 'positive' : delta < 0 ? 'negative' : 'neutral'
  const sign = delta > 0 ? '+' : delta < 0 ? '−' : ''
  const percent = rate === null ? null : Math.abs(rate * 100)
  const percentLabel = percent === null ? null : `${sign}${percent.toLocaleString(undefined,
    percent > 0 && percent < 1 ? { maximumSignificantDigits: 1 } : { maximumFractionDigits: 0 })}%`
  return (
    <>
      <TableCell className="pr-0 text-right"><ReportChange trend={{ label: sign + Math.abs(delta).toLocaleString(), tone }} /></TableCell>
      <TableCell className="pr-0 pl-2 text-xs text-quiet-text-tertiary">
        {percentLabel === null ? '—' : <ReportChange trend={{ label: percentLabel, tone }} />}
      </TableCell>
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
  const columns: ReportSortColumn<SupportReportTopic>[] = [
    { label: 'Topic', value: (row) => row.name, firstDirection: 'ascending', className: 'text-left' },
    { label: 'New', value: (row) => row.conversations_created, className: 'pr-0', showSortTooltip: false },
    { ...percentColumn, label: 'Share of all new conversations', value: (row) => reportShare(row.conversations_created, totalCreated) },
    { label: 'Change', value: volumeChange, className: 'pr-0' },
    { ...percentColumn, label: 'Percentage change from the previous period', value: percentChange },
    { label: 'AI resolved', value: (row) => row.ai_resolved ?? null, className: 'pr-0', showSortTooltip: false },
    { ...percentColumn, label: 'AI resolution rate', value: (row) => reportShare(row.ai_resolved, row.ai_involved, row.ai_resolution_rate) },
    { label: 'Handed off', value: (row) => row.ai_handoffs ?? null, className: 'pr-0', showSortTooltip: false },
    { ...percentColumn, label: 'AI handoff rate', value: (row) => reportShare(row.ai_handoffs, row.ai_involved, row.ai_handoff_rate) },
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
          {rows.map((topic) => (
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
              <TableCell className="pr-0 text-right">{topic.conversations_created.toLocaleString()}</TableCell>
              <ReportShareCell count={topic.conversations_created} total={totalCreated} />
              <TopicChangeCells topic={topic} />
              <TableCell className="pr-0 text-right">{topic.ai_resolved?.toLocaleString() ?? '—'}</TableCell>
              <ReportShareCell count={topic.ai_resolved} total={topic.ai_involved} fallbackRate={topic.ai_resolution_rate} />
              <TableCell className="pr-0 text-right">{topic.ai_handoffs?.toLocaleString() ?? '—'}</TableCell>
              <ReportShareCell count={topic.ai_handoffs} total={topic.ai_involved} fallbackRate={topic.ai_handoff_rate} />
              <TableCell className="text-right tabular-nums">{formatReportDuration(topic.first_human_response.median_seconds)}</TableCell>
              <TableCell className="text-right tabular-nums">{formatReportDuration(topic.resolution.median_seconds)}</TableCell>
              {hasRatings && <TableCell className="text-right tabular-nums">
                {topic.csat_responses ? `${formatReportRating(topic.csat_average)} (${topic.csat_responses})` : '—'}
              </TableCell>}
            </TableRow>
          ))}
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
