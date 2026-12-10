import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { describeReportTrend, formatReportPercent, formatReportRating } from '@/lib/supportReportFormat'
import type { SupportReportOverview, SupportReportParams, SupportReportSLAMetric } from '@/lib/supportReportTypes'
import { SUPPORT_SLA_METRIC_LABELS } from '@/lib/supportSLA'
import { cn, timeAgo } from '@/lib/utils'
import { MetricLabel, ReportChange, ReportMetric, ReportMetrics, ReportSection } from './ReportLayout'
import { ReportSLAConversationsSheet, type ReportSLATarget } from './ReportSLAConversationsSheet'

const COLLAPSED_COMMENTS = 6

function countLabel(count: number, noun: 'rating' | 'conversation') {
  return `${count.toLocaleString()} ${noun}${count === 1 ? '' : 's'}`
}

function ratingValue(average: number | null) {
  if (average === null) return '—'
  return <>{formatReportRating(average)}<span className="text-sm font-normal tracking-normal text-quiet-text-tertiary"> / 5</span></>
}

const SLA_TARGETS: { metric: SupportReportSLAMetric; definition: string }[] = [
  {
    metric: 'first_response',
    definition:
      'From the customer’s first message to the first teammate reply. When the AI answered first, the clock starts at the handoff to the team. It follows the policy’s business hours and excludes time the AI held the conversation.',
  },
  {
    metric: 'next_response',
    definition:
      'After a teammate reply, each new customer message must get a teammate reply within the target. A conversation counts as missed if any of those replies was late.',
  },
  {
    metric: 'resolution',
    definition:
      'From the customer’s first message, or the handoff, to resolution. Time waiting on the customer or snoozed does not count when the policy pauses while waiting.',
  },
]

/** A count that opens the conversations behind it, plain text when empty. */
function SLACountButton({ count, word, label, onClick }: { count: number; word: string; label: string; onClick: () => void }) {
  if (count === 0) return <span>0 {word}</span>
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={`Show ${count} ${count === 1 ? 'conversation' : 'conversations'}: ${label}`}
      className="rounded-sm underline decoration-quiet-field underline-offset-2 hover:text-quiet-text-primary hover:decoration-current focus-visible:outline-2 focus-visible:outline-quiet-text-primary"
    >
      {count.toLocaleString()} {word}
    </button>
  )
}

const RATING_LABELS = ['Very unsatisfied', 'Unsatisfied', 'Neutral', 'Satisfied', 'Very satisfied']

function CsatDistribution({ distribution }: { distribution: SupportReportOverview['csat']['distribution'] }) {
  const total = distribution.reduce((sum, count) => sum + count, 0)
  return (
    <div className="space-y-3">
      {[...distribution].map((count, index) => ({ count, rating: index + 1 })).reverse().map(({ count, rating }) => (
        <div key={rating} className="flex items-center gap-3 text-sm">
          <span className="w-36 shrink-0 whitespace-nowrap text-quiet-text-tertiary">{rating} · {RATING_LABELS[rating - 1]}</span>
          <div className="h-2 min-w-0 flex-1 overflow-hidden rounded-full bg-quiet-divider-light">
            <div
              className={cn('h-full rounded-full', rating >= 4 ? 'bg-emerald-500/80' : rating === 3 ? 'bg-amber-400/80' : 'bg-red-500/70')}
              style={{ width: total ? `${(count / total) * 100}%` : 0 }}
            />
          </div>
          <span className="w-8 shrink-0 text-right tabular-nums text-quiet-text-secondary">{count}</span>
        </div>
      ))}
    </div>
  )
}

export function ReportQuality({ report, workspaceId, workspaceSlug, params }: {
  report: SupportReportOverview
  workspaceId: string
  workspaceSlug: string
  params: SupportReportParams
}) {
  const { summary, previous } = report
  const trend = describeReportTrend(summary.csat_average, previous.csat_average, { better: 'up', kind: 'rating' })
  const [showAllComments, setShowAllComments] = useState(false)
  // Freeze the drill-down period while the overview continues refreshing.
  const [slaTarget, setSlaTarget] = useState<(ReportSLATarget & { params: SupportReportParams }) | null>(null)

  return (
    <>
      <ReportSection title="Customer satisfaction" detail={countLabel(summary.csat_responses, 'rating')} inlineDetail>
        {summary.csat_responses === 0 ? (
          <p className="text-sm text-quiet-text-tertiary">
            No ratings in this period. Customers can rate resolved conversations when CSAT surveys are enabled in Chat widget settings.
          </p>
        ) : (
          <div className="space-y-9 pt-2">
            <ReportMetrics>
              <ReportMetric label="Average rating" value={ratingValue(summary.csat_average)}
                description={trend ? <><ReportChange trend={trend} /> <span aria-hidden="true">vs previous period</span></> : 'No previous data'} />
              <ReportMetric label="Positive ratings" value={formatReportPercent(summary.csat_positive_rate)} description="Rated 4 or 5" />
              <ReportMetric label="Resolved by AI" value={ratingValue(report.csat.ai_average)} description={countLabel(report.csat.ai_responses, 'rating')} />
              <ReportMetric label="Resolved by team" value={ratingValue(report.csat.human_average)} description={countLabel(report.csat.human_responses, 'rating')} />
            </ReportMetrics>
            <div className="grid gap-y-8 @3xl:grid-cols-2 @3xl:gap-x-12">
              <div className="min-w-0">
                <h3 className="mb-4 text-sm font-semibold text-quiet-text-primary">Rating distribution</h3>
                <CsatDistribution distribution={report.csat.distribution} />
              </div>
              <div className="min-w-0">
                <h3 className="mb-4 text-sm font-semibold text-quiet-text-primary">Recent comments</h3>
                {report.csat.recent_comments.length === 0 ? (
                  <p className="text-sm text-quiet-text-tertiary">No comments yet.</p>
                ) : (
                  <ul className="space-y-5">
                    {(showAllComments ? report.csat.recent_comments : report.csat.recent_comments.slice(0, COLLAPSED_COMMENTS)).map((comment) => (
                      <li key={comment.conversation_id}>
                        <div className="flex items-center gap-2 text-[12px] text-quiet-text-tertiary">
                          <span className={cn('font-semibold tabular-nums', comment.rating >= 4 ? 'text-emerald-600 dark:text-emerald-400' : comment.rating <= 2 ? 'text-red-600 dark:text-red-400' : 'text-amber-600')}>{comment.rating}/5</span>
                          <a
                            href={`/w/${workspaceSlug}/support/${comment.conversation_id}`}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="min-w-0 truncate rounded-sm underline decoration-quiet-field underline-offset-2 hover:text-quiet-text-primary hover:decoration-current focus-visible:outline-2"
                          >
                            #{comment.display_id} {comment.subject}<span className="sr-only"> (opens in a new tab)</span>
                          </a>
                          <span className="ml-auto shrink-0">{timeAgo(comment.submitted_at)}</span>
                        </div>
                        <p className="mt-1 text-sm leading-relaxed text-quiet-text-secondary [overflow-wrap:anywhere]">{comment.comment}</p>
                      </li>
                    ))}
                  </ul>
                )}
                {report.csat.recent_comments.length > COLLAPSED_COMMENTS ? (
                  <Button variant="link" size="sm" className="mt-4 h-auto px-0" onClick={() => setShowAllComments((value) => !value)}>
                    {showAllComments ? 'Show fewer' : `Show all ${report.csat.recent_comments.length} comments`}
                  </Button>
                ) : null}
              </div>
            </div>
          </div>
        )}
      </ReportSection>

      <ReportSection title="SLA targets" detail={countLabel(report.sla.conversations, 'conversation')} inlineDetail>
        {report.sla.conversations === 0 ? (
          <p className="text-sm text-quiet-text-tertiary">
            No conversations in this period had SLA targets. Set them up in <a className="underline hover:text-quiet-text-primary" href={`/w/${workspaceSlug}/settings/support-sla`}>SLA policies</a>.
          </p>
        ) : (
          <ReportMetrics className="@2xl:grid-cols-3">
            {SLA_TARGETS.map(({ metric, definition }) => {
              const target = report.sla[metric]
              const label = SUPPORT_SLA_METRIC_LABELS[metric]
              return (
                <ReportMetric
                  key={metric}
                  label={<MetricLabel label={label} definition={definition} />}
                  value={formatReportPercent(target.hit_rate)}
                  warning={target.hit_rate !== null && target.hit_rate < 0.8}
                  description={
                    <>
                      <SLACountButton count={target.met} word="met" label={`${label} met`} onClick={() => setSlaTarget({ metric, outcome: 'achieved', params })} />
                      {' · '}
                      <SLACountButton count={target.missed} word="missed" label={`${label} missed`} onClick={() => setSlaTarget({ metric, outcome: 'breached', params })} />
                    </>
                  }
                />
              )
            })}
          </ReportMetrics>
        )}
      </ReportSection>
      <ReportSLAConversationsSheet
        workspaceId={workspaceId}
        workspaceSlug={workspaceSlug}
        params={slaTarget?.params ?? params}
        target={slaTarget && { metric: slaTarget.metric, outcome: slaTarget.outcome }}
        onClose={() => setSlaTarget(null)}
      />
    </>
  )
}
