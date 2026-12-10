import { MetricLabel, ReportMetric, ReportMetrics, ReportSection } from './ReportLayout'
import type { SupportReportPortalIntake } from '@/lib/supportReportTypes'

const plural = (count: number, one: string, many: string) => `${count} ${count === 1 ? one : many}`

/**
 * ReportPortalIntake shows what customers did with the help center articles
 * suggested while they wrote portal requests: how often an article likely
 * answered them, and how often they found nothing and asked the team.
 */
export function ReportPortalIntake({ intake, workspaceSlug }: { intake: SupportReportPortalIntake; workspaceSlug: string }) {
  return (
    <ReportSection title="Portal self-service">
      <ReportMetrics>
        <ReportMetric
          label={<MetricLabel label="Likely answered by an article" definition="A customer opened a suggested article and left the request unsubmitted for at least 30 minutes." />}
          value={String(intake.likely_deflected)}
        />
        <ReportMetric
          label="Opened an article"
          value={String(intake.opened)}
          description={`Of ${plural(intake.with_suggestions, 'form', 'forms')} that showed suggestions`}
        />
        <ReportMetric
          label={<MetricLabel label="Asked after reading" definition="A customer submitted a request after opening a suggested article." />}
          value={String(intake.submitted_after_opening)}
        />
        <ReportMetric
          label={<MetricLabel label="Nothing to suggest" definition="Requests customers submitted when no suggested article matched." />}
          value={String(intake.submitted_without_suggestions)}
          description={<a className="underline hover:text-quiet-text-primary" href={`/w/${workspaceSlug}/support/coverage`}>View coverage gaps</a>}
        />
      </ReportMetrics>
    </ReportSection>
  )
}
