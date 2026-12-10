import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { useOlderUnansweredQuestions } from '@/hooks/queries/useSupportReports'
import type { SupportReportHelpAssistant, SupportReportOverview, SupportReportParams, SupportReportUnansweredQuestion } from '@/lib/supportReportTypes'
import { timeAgo } from '@/lib/utils'
import { ReportSection } from './ReportLayout'

interface Props {
  workspaceId: string
  assistant: SupportReportHelpAssistant
  range: SupportReportOverview['range']
}

interface QuestionSnapshot {
  firstPage: SupportReportUnansweredQuestion[]
  params: SupportReportParams
  cursor: string
  olderPagesShown: number
}

export function ReportUnansweredQuestions({ workspaceId, assistant, range }: Props) {
  // Keep the first page and its time window together while the overview refreshes.
  const [snapshot, setSnapshot] = useState<QuestionSnapshot | null>(null)
  const params = { from: range.from, to: range.to, tz: range.timezone, mailboxIds: [] }
  const query = useOlderUnansweredQuestions(workspaceId, snapshot?.params ?? params, snapshot?.cursor)
  const firstPage = snapshot?.firstPage ?? assistant.unanswered
  const pages = query.data?.pages ?? []
  const older = snapshot ? pages.slice(0, snapshot.olderPagesShown).flatMap((page) => page.data) : []
  const questions = new Map<string, SupportReportUnansweredQuestion>()
  for (const item of [...firstPage, ...older]) {
    const key = item.question.trim()
    // Older overview responses returned one row per occurrence.
    const count = item.count ?? ((questions.get(key)?.count ?? 0) + 1)
    if (!questions.has(key) || item.count === undefined) {
      questions.set(key, { question: key, asked_at: questions.get(key)?.asked_at ?? item.asked_at, count })
    }
  }
  const hasMore = snapshot ? pages.length > snapshot.olderPagesShown || query.hasNextPage : Boolean(assistant.unanswered_next_cursor)
  const loading = Boolean(snapshot && query.isFetching)
  function showMore() {
    if (snapshot) {
      if (pages.length <= snapshot.olderPagesShown) void query.fetchNextPage()
      setSnapshot({ ...snapshot, olderPagesShown: snapshot.olderPagesShown + 1 })
    } else if (assistant.unanswered_next_cursor) {
      setSnapshot({ params, firstPage, cursor: assistant.unanswered_next_cursor, olderPagesShown: 1 })
    }
  }

  return (
    <ReportSection title="Unanswered questions">
      <div className="max-w-4xl">
        <ul className="space-y-0.5">
          {Array.from(questions.values(), ({ question, asked_at, count }) => (
            <li key={question} className="flex items-baseline justify-between gap-4 py-2 text-sm">
              <span className="min-w-0 break-words">{question}{count != null && count > 1 && <span className="ml-2 whitespace-nowrap text-xs text-quiet-text-tertiary">{count.toLocaleString()} times</span>}</span>
              <time dateTime={asked_at} className="shrink-0 text-xs text-quiet-text-tertiary">{timeAgo(asked_at)}</time>
            </li>
          ))}
        </ul>
        <div className="mt-2 flex items-baseline gap-4 text-xs text-quiet-text-tertiary">
          {snapshot && query.isError ? <>
            <span role="alert">Couldn’t load older questions.</span>
            <Button variant="link" size="sm" className="h-auto px-0" onClick={() => void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())}>Try again</Button>
          </> : (hasMore || loading) && (
            <Button variant="link" size="sm" className="h-auto px-0" onClick={showMore} disabled={loading}>{loading ? 'Loading…' : 'Show more'}</Button>
          )}
          {snapshot && <Button variant="link" size="sm" className="h-auto px-0" onClick={() => setSnapshot(null)}>Show fewer</Button>}
        </div>
      </div>
    </ReportSection>
  )
}
