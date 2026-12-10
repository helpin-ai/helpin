import { ReportMetric, ReportMetrics, ReportSection } from './ReportLayout'
import type { SupportReportHelpAssistant } from '@/lib/supportReportTypes'
import { timeAgo } from '@/lib/utils'

const plural = (count: number, one: string, many: string) => `${count} ${count === 1 ? one : many}`
const percent = (part: number, whole: number) => (whole > 0 ? `${Math.round((part / whole) * 100)}%` : '—')

/**
 * ReportHelpAssistant shows how the Ask AI help assistant did: how many
 * questions the help articles answered, how many needed the team, and which
 * questions went unanswered, so the articles can be improved.
 */
export function ReportHelpAssistant({ assistant, workspaceSlug }: { assistant: SupportReportHelpAssistant; workspaceSlug: string }) {
  const votes = assistant.helpful + assistant.not_helpful
  // Group repeats within the recent sample, keeping the newest question first.
  const recent = new Map<string, { askedAt: string; count: number }>()
  for (const item of assistant.unanswered) {
    const key = item.question.trim()
    const previous = recent.get(key)
    recent.set(key, { askedAt: previous?.askedAt ?? item.asked_at, count: (previous?.count ?? 0) + 1 })
  }
  return (
    <ReportSection title="Help assistant" detail={plural(assistant.conversations, 'conversation', 'conversations')}>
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
          label="Could not answer"
          value={String(assistant.failed)}
          description="Questions the assistant failed to finish"
        />
      </ReportMetrics>
      {assistant.unanswered.length > 0 ? (
        <div className="mt-7 max-w-4xl">
          <h3 className="text-sm font-semibold">Recent unanswered questions</h3>
          <ul className="mt-2 space-y-0.5">
            {Array.from(recent, ([question, { askedAt, count }]) => (
              <li key={question} className="flex items-baseline justify-between gap-4 py-2 text-sm">
                <span className="min-w-0 break-words">{question}{count > 1 && <span className="ml-2 whitespace-nowrap text-xs text-quiet-text-tertiary">{count} times</span>}</span>
                <span className="flex-none text-[12px] text-quiet-text-tertiary">{timeAgo(askedAt)}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </ReportSection>
  )
}
