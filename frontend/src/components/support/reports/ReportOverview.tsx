import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { describeReportTrend, formatReportDuration, reportChannelLabel } from '@/lib/supportReportFormat'
import type { SupportReportOverview } from '@/lib/supportReportTypes'
import { ReportDailyChart } from './ReportDailyChart'
import { MetricLabel, ReportMetric, ReportMetrics, ReportSection, ReportShareCell, ReportShareHead, ReportTable } from './ReportLayout'

const FIRST_TEAM_RESPONSE = 'The median wait from a customer’s first message to a team reply. Of those who received a reply from the team, half heard back within this time. Includes time outside business hours and time spent with AI.'

export function ReportOverview({ report }: { report: SupportReportOverview }) {
  const { summary, previous, channels } = report
  return (
    <>
      <ReportSection title="Volume and speed">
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
          <ReportTable aria-label="Conversations by channel" className="@max-2xl:[&_tr>:first-child]:whitespace-normal [&_tr>:last-child]:pr-0">
            <TableHeader>
              <TableRow>
                <TableHead scope="col">Channel</TableHead>
                <TableHead scope="col">New</TableHead>
                <ReportShareHead of="all new conversations" />
                <TableHead scope="col" className="@2xl:min-w-28">Resolved</TableHead>
                <ReportShareHead of="all resolved conversations" />
                <TableHead scope="col" className="@max-2xl:whitespace-normal @max-2xl:[&_button]:max-w-20"><MetricLabel label="First team response" definition={FIRST_TEAM_RESPONSE} /></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {channels.map((channel) => (
                <TableRow key={channel.channel}>
                  <TableCell>{reportChannelLabel(channel.channel)}</TableCell>
                  <TableCell>{channel.conversations_created.toLocaleString()}</TableCell>
                  <ReportShareCell count={channel.conversations_created} total={summary.conversations_created} />
                  <TableCell>{channel.conversations_resolved.toLocaleString()}</TableCell>
                  <ReportShareCell count={channel.conversations_resolved} total={summary.conversations_resolved} />
                  <TableCell>{formatReportDuration(channel.first_human_response.median_seconds)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </ReportTable>
        )}
      </ReportSection>
    </>
  )
}

function durationDetail({ count, p90_seconds }: SupportReportOverview['summary']['resolution']) {
  return count && p90_seconds != null ? `90% within ${formatReportDuration(p90_seconds)}` : 'No observations'
}
