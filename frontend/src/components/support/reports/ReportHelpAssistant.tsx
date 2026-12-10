import { MetricLabel, ReportMetric, ReportMetrics, ReportSection } from './ReportLayout'
import type { SupportReportHelpAssistant } from '@/lib/supportReportTypes'

const plural = (count: number, one: string, many: string) => `${count} ${count === 1 ? one : many}`
const percent = (part: number, whole: number) => (whole > 0 ? `${Math.round((part / whole) * 100)}%` : '—')

export function ReportHelpAssistant({ assistant, workspaceSlug }: { assistant: SupportReportHelpAssistant; workspaceSlug: string }) {
  const votes = assistant.helpful + assistant.not_helpful
  return (
    <ReportSection title="Help center AI agent" detail={plural(assistant.conversations, 'conversation', 'conversations')} inlineDetail>
      <ReportMetrics>
        <ReportMetric
          label="Answered from the articles"
          value={percent(assistant.answered, assistant.questions)}
          description={`${assistant.answered} of ${plural(assistant.questions, 'question', 'questions')}`}
        />
        <ReportMetric
          label="Offered support"
          value={String(assistant.handed_off)}
          description={<a className="underline hover:text-quiet-text-primary" href={`/w/${workspaceSlug}/support/coverage`}>View coverage gaps</a>}
        />
        <ReportMetric
          label="Rated helpful"
          value={percent(assistant.helpful, votes)}
          description={votes ? `${plural(votes, 'rating', 'ratings')}` : 'No ratings yet'}
        />
        <ReportMetric
          label={<MetricLabel label="Could not answer" definition="Questions the help center AI agent failed to finish answering." />}
          value={String(assistant.failed)}
        />
      </ReportMetrics>
    </ReportSection>
  )
}
