import { describeReportTrend, formatReportDuration, formatReportPercent } from '@/lib/supportReportFormat'
import type { SupportReportOverview } from '@/lib/supportReportTypes'
import { ReportHelpAssistant } from './ReportHelpAssistant'
import { ReportUnansweredQuestions } from './ReportUnansweredQuestions'
import { ReportPortalIntake } from './ReportPortalIntake'
import { MetricLabel, ReportChange, ReportMetric, ReportMetrics, ReportSection } from './ReportLayout'

export function ReportAI({ report, workspaceId, workspaceSlug, filteredInbox }: { report: SupportReportOverview; workspaceId: string; workspaceSlug: string; filteredInbox: boolean }) {
  const { summary, previous } = report
  const involved = summary.ai_involved.toLocaleString()
  const resolutionDefinition = 'Share of conversations the inbox AI joined that it resolved.' + (summary.ai_resolved > 0
    ? ` This period includes ${summary.ai_resolved_confirmed.toLocaleString()} confirmed and ${summary.ai_resolved_assumed.toLocaleString()} assumed resolutions.`
    : '')
  const resolutionTrend = describeReportTrend(summary.ai_resolution_rate, previous.ai_resolution_rate, { better: 'up', kind: 'rate' })

  return (
    <>
      <ReportSection title="Inbox AI agent">
        <ReportMetrics>
          <ReportMetric
            label="AI involvement"
            value={formatReportPercent(summary.ai_involvement_rate)}
            description={`${involved} of ${summary.conversations_created.toLocaleString()} new conversations`}
          />
          <ReportMetric
            label={<MetricLabel label="AI resolution rate" definition={resolutionDefinition} />}
            value={formatReportPercent(summary.ai_resolution_rate)}
            description={<>
              {summary.ai_resolved.toLocaleString()} of {involved} AI conversations
              {resolutionTrend && <span className="block"><ReportChange trend={resolutionTrend} /> <span aria-hidden="true">vs previous period</span></span>}
            </>}
          />
          <ReportMetric
            label="Handed to the team"
            value={formatReportPercent(summary.ai_handoff_rate)}
            description={`${summary.ai_handoffs.toLocaleString()} of ${involved} AI conversations`}
          />
          <ReportMetric
            label={<MetricLabel label="First response" definition="The median wait for a first reply. Of the customers who received an AI or team reply, half heard back within this time." />}
            value={formatReportDuration(summary.first_response.median_seconds)}
          />
        </ReportMetrics>
      </ReportSection>
      {report.help_assistant && <ReportHelpAssistant assistant={report.help_assistant} workspaceSlug={workspaceSlug} />}
      {report.portal_intake && <ReportPortalIntake intake={report.portal_intake} workspaceSlug={workspaceSlug} />}
      {filteredInbox && <p className="text-sm text-quiet-text-tertiary">Select All inboxes to include the help center AI agent and portal activity.</p>}
      {!filteredInbox && !!report.help_assistant?.unanswered.length && (
        <ReportUnansweredQuestions key={`${workspaceId}:${report.range.from}`} workspaceId={workspaceId} assistant={report.help_assistant} range={report.range} />
      )}
    </>
  )
}
