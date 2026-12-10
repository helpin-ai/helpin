import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { describeReportTrend, formatReportDuration, reportChannelLabel } from '@/lib/supportReportFormat'
import type { SupportReportOverview } from '@/lib/supportReportTypes'
import { ReportDailyChart } from './ReportDailyChart'
import { MetricLabel, ReportMetric, ReportMetrics, ReportSection, ReportTable } from './ReportLayout'

export function ReportOverview({ report }: { report: SupportReportOverview }) {
  const { summary, previous, channels } = report
  return (
    <>
      <ReportSection title="Volume and speed" detail="Change from previous period">
        <ReportMetrics>
          <ReportMetric
            label="New conversations"
            value={summary.conversations_created.toLocaleString()}
            trend={describeReportTrend(summary.conversations_created, previous.conversations_created)}
          />
          <ReportMetric
            label="Resolved"
            value={summary.conversations_resolved.toLocaleString()}
            trend={describeReportTrend(summary.conversations_resolved, previous.conversations_resolved, { better: 'up' })}
          />
          <ReportMetric
            label={<MetricLabel label="First team response" definition="Median time from the customer’s first message to the first public teammate reply. Includes time outside business hours and time spent with the AI." />}
            value={formatReportDuration(summary.first_human_response.median_seconds)}
            trend={describeReportTrend(summary.first_human_response.median_seconds, previous.first_human_response.median_seconds, { better: 'down', kind: 'duration' })}
            description={durationDetail(summary.first_human_response)}
          />
          <ReportMetric
            label="Time to resolution"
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
          <ReportTable aria-label="Conversations by channel">
            <TableHeader>
              <TableRow>
                <TableHead>Channel</TableHead>
                <TableHead className="text-right">New</TableHead>
                <TableHead className="text-right">Resolved</TableHead>
                <TableHead className="text-right">Median team response</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {channels.map((channel) => (
                <TableRow key={channel.channel}>
                  <TableCell>{reportChannelLabel(channel.channel)}</TableCell>
                  <TableCell className="text-right">{channel.conversations_created.toLocaleString()}</TableCell>
                  <TableCell className="text-right">{channel.conversations_resolved.toLocaleString()}</TableCell>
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

function durationDetail({ count, p90_seconds }: SupportReportOverview['summary']['resolution']) {
  return count ? `Median · 90th percentile ${formatReportDuration(p90_seconds)}` : 'No observations'
}
