import { useState } from 'react'
import { QuietTextAction } from '@/components/design-system/quiet'
import { coverageSuggestionPreview } from '@/components/support/coverage/coverageUi'
import type {
  SupportGapSuggestion,
  SupportImprovementWork,
} from '@/lib/supportCoverageTypes'
import { truncateText } from '@/lib/utils'
import { RecordLink } from './ImprovementEvidence'
import { Stamp } from './ImprovementTime'

const documentStatuses: Record<string, string> = {
  draft: 'Draft',
  published: 'Published',
  archived: 'Archived',
  unpublished_changes: 'Unpublished changes',
}

export function ImprovementWork({
  items,
  slug,
  suggestions,
}: {
  items: SupportImprovementWork[]
  slug: string
  suggestions: SupportGapSuggestion[]
}) {
  const [expanded, setExpanded] = useState(false)
  if (!items.length) return null
  return (
    <section aria-label="Related work" className="mb-5 min-w-0 border-t pt-4">
      <h3 className="mb-2 text-sm font-semibold">Related work</h3>
      <ul className="space-y-3">
        {(expanded ? items : items.slice(0, 4)).map((item) => {
          const task = item.kind === 'task'
          const path = task ? 'pm/tasks' : 'docs/documents'
          const url = `/w/${slug}/${path}/${item.id}`
          const proposals = item.proposal_ids ?? []
          const status = task ? item.status : documentStatuses[item.status]
          const saved =
            !task &&
            suggestions.find(
              (s) => s.status === 'applied' && s.result_document_id === item.id,
            )
          const excerpt =
            saved && saved.content && coverageSuggestionPreview(saved).trim()
          return (
            <li
              key={item.kind + item.id}
              className="min-w-0 break-words text-sm leading-6"
            >
              <div className="flex flex-wrap items-baseline gap-x-2">
                <RecordLink href={url}>
                  {item.title || (task ? 'Untitled task' : 'Untitled document')}
                </RecordLink>
                {status && (
                  <span className="text-xs text-muted-foreground">
                    {status}
                  </span>
                )}
                {proposals.map((id, i) => (
                  <RecordLink
                    key={id}
                    href={`${url}?proposal=${encodeURIComponent(id)}`}
                  >
                    {proposals.length === 1
                      ? 'Review changes'
                      : `Review proposal ${i + 1}`}
                  </RecordLink>
                ))}
              </div>
              {task && (item.owners?.length || item.team) ? (
                <p className="text-xs text-muted-foreground">
                  {item.owners?.length
                    ? 'Owned by ' + item.owners.join(', ')
                    : item.team}
                </p>
              ) : null}
              {saved && typeof excerpt === 'string' && excerpt && (
                <p className="text-xs leading-5 text-muted-foreground">
                  {saved.suggestion_type === 'replace_block'
                    ? 'Corrected'
                    : 'Saved'}
                  {saved.applied_at && (
                    <>
                      {' '}
                      <Stamp at={saved.applied_at} />
                    </>
                  )}{' '}
                  · <q>{truncateText(excerpt, 220)}</q>
                </p>
              )}
            </li>
          )
        })}
      </ul>
      {items.length > 4 && (
        <QuietTextAction
          className="mt-2"
          onClick={() => setExpanded(!expanded)}
        >
          {expanded ? 'Show less' : `Show all ${items.length} items`}
        </QuietTextAction>
      )}
    </section>
  )
}
