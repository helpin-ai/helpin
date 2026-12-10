import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { describeReportTrend, formatReportDuration, formatReportPercent, reportChannelLabel } from '@/lib/supportReportFormat'
import type { SupportReportOverview } from '@/lib/supportReportTypes'
import { ReportDailyChart } from './ReportDailyChart'
import { MetricLabel, ReportMetric, ReportMetrics, ReportSection, ReportTable } from './ReportLayout'

const FIRST_TEAM_RESPONSE = 'The median wait from a customer’s first message to a team reply. Of those who received a reply from the team, half heard back within this time. Includes time outside business hours and time spent with AI.'

export function ReportOverview({ report }: { report: SupportReportOverview }) {
  const { summary, previous, channels, range } = report
  const dates = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric', timeZone: range.timezone })
  // The previous period ends just before the current period's first day.
  const comparison = dates.formatRange(new Date(range.previous_from), new Date(Date.parse(range.previous_to) - 1))
  return (
    <>
      <ReportSection title="Volume and speed" detail={`Compared with ${comparison}`} inlineDetail>
        <ReportMetrics>
          <ReportMetric
            label="New conversations"
            value={summary.conversations_created.toLocaleString()}
            trend={describeReportTrend(summary.conversations_created, previous.conversations_created, { better: 'up' })}
          />
          <ReportMetric
            label="Resolved"
            value={summary.conversations_resolved.toLocaleString()}
            trend={describeReportTrend(summary.conversations_resolved, previous.conversations_resolved, { better: 'up' })}
          />
          <ReportMetric
            label={<MetricLabel label="First team response" definition={FIRST_TEAM_RESPONSE} />}
            value={formatReportDuration(summary.first_human_response.median_seconds)}
            trend={describeReportTrend(summary.first_human_response.median_seconds, previous.first_human_response.median_seconds, { better: 'down', kind: 'duration' })}
            description={durationDetail(summary.first_human_response)}
          />
          <ReportMetric
            label={<MetricLabel label="Time to resolution" definition="The median time from opening to resolution. Half of the conversations resolved in this period were resolved within this time." />}
            value={formatReportDuration(summary.resolution.median_seconds)}
            trend={describeReportTrend(summary.resolution.median_seconds, previous.resolution.median_seconds, { better: 'down', kind: 'duration' })}
            description={durationDetail(summary.resolution)}
          />
        </ReportMetrics>
      </ReportSection>

      <ReportDailyChart days={report.daily} />

      <ReportSection title="Channels">
        {channels.length === 0 ? (
          <p className="text-sm text-quiet-text-tertiary">No conversations in this period.</p>
        ) : (
          <ReportTable aria-label="Conversations by channel" className="min-w-[31rem] max-w-4xl table-fixed [&_th]:whitespace-normal">
            <colgroup>
              <col className="w-1/4" />
              <col />
              <col className="w-12" />
              <col />
              <col className="w-12" />
              <col className="w-1/4" />
            </colgroup>
            <TableHeader>
              <TableRow>
                <TableHead>Channel</TableHead>
                <TableHead scope="col" className="pr-0 text-right">New</TableHead>
                <TableHead scope="col" className="pr-0 pl-2" title="Share of all new conversations">%<span className="sr-only"> of all new conversations</span></TableHead>
                <TableHead scope="col" className="pr-0 text-right">Resolved</TableHead>
                <TableHead scope="col" className="pr-0 pl-2" title="Share of all resolved conversations">%<span className="sr-only"> of all resolved conversations</span></TableHead>
                <TableHead className="text-right"><MetricLabel label="First team response" definition={FIRST_TEAM_RESPONSE} /></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {channels.map((channel) => (
                <TableRow key={channel.channel}>
                  <TableCell>{reportChannelLabel(channel.channel)}</TableCell>
                  <TableCell className="pr-0 text-right">{channel.conversations_created.toLocaleString()}</TableCell>
                  <TableCell className="pr-0 pl-2 text-xs text-quiet-text-tertiary">{channelShare(channel.conversations_created, summary.conversations_created)}</TableCell>
                  <TableCell className="pr-0 text-right">{channel.conversations_resolved.toLocaleString()}</TableCell>
                  <TableCell className="pr-0 pl-2 text-xs text-quiet-text-tertiary">{channelShare(channel.conversations_resolved, summary.conversations_resolved)}</TableCell>
                  <TableCell className="text-right">{formatReportDuration(channel.first_human_response.median_seconds)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </ReportTable>
        )}
      </ReportSection>
    </>
  )
}

function channelShare(count: number, total: number) {
  if (total === 0) return '—'
  const share = count / total
  if (share > 0 && share < 0.01) return '<1%'
  if (share > 0.99 && share < 1) return '>99%'
  return formatReportPercent(share)
}

function durationDetail({ count, p90_seconds }: SupportReportOverview['summary']['resolution']) {
  return count && p90_seconds != null ? `90% within ${formatReportDuration(p90_seconds)}` : 'No observations'
}
