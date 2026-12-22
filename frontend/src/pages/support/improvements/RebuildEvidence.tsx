import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { QuietTextAction } from '@/components/design-system/quiet'
import { ArrowDown01Icon } from '@/lib/icons'
import {
  supportImprovementsService as service,
  type RebuildPreview,
  type RebuildRun,
} from '@/lib/services/supportImprovementsService'
import { RecordLink } from './ImprovementEvidence'

export function RebuildEvidence({
  wsId,
  userId,
  slug,
  run,
  item,
}: {
  wsId: string
  userId: string
  slug: string
  run: RebuildRun
  item: RebuildPreview['items'][number]
}) {
  const panel = useId()
  const [expanded, setExpanded] = useState(false)
  const [page, setPage] = useState(1)
  const sources = useQuery({
    queryKey: [
      'improvement-rebuild-sources',
      wsId,
      userId,
      run.id,
      run.generation,
      item.id,
      page,
    ],
    queryFn: () => service.rebuildSources(wsId, run, item.id, page),
    enabled: expanded,
    gcTime: 0,
    retry: false,
  })
  const pages = Math.ceil(item.conversations / 20)
  if (!item.conversations) return null
  return (
    <div className="mt-1.5 text-xs">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <QuietTextAction
          aria-controls={panel}
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
        >
          {item.conversations.toLocaleString()}{' '}
          {item.conversations === 1 ? 'conversation' : 'conversations'}
          <ArrowDown01Icon
            aria-hidden="true"
            className={expanded ? 'rotate-180' : undefined}
          />
        </QuietTextAction>
        {!!item.human_after_ai && (
          <span className="text-quiet-text-secondary">
            {item.conversations === 1
              ? 'A teammate replied after AI'
              : `A teammate replied after AI in ${item.human_after_ai.toLocaleString()} ${item.human_after_ai === 1 ? 'conversation' : 'conversations'}`}
          </span>
        )}
      </div>
      <div id={panel} hidden={!expanded}>
        {expanded && (
          <div className="mt-2 border-l pl-3">
            {sources.isPending ? (
              <span role="status">Loading conversations…</span>
            ) : sources.isError ? (
              <div role="alert" className="flex flex-wrap items-center gap-2">
                <span>Couldn’t load conversations.</span>
                <QuietTextAction onClick={() => void sources.refetch()}>
                  Retry
                </QuietTextAction>
              </div>
            ) : sources.data.length ? (
              <ul
                className="space-y-1 leading-5"
                aria-label="Source conversations"
              >
                {sources.data.map((source) => (
                  <li key={source.id} className="[overflow-wrap:anywhere]">
                    <RecordLink href={`/w/${slug}/support/${source.id}`}>
                      #{source.number} ·{' '}
                      {source.subject.trim() || 'Untitled conversation'}
                    </RecordLink>
                  </li>
                ))}
              </ul>
            ) : (
              <span role="status">No conversations available.</span>
            )}
            {pages > 1 && (
              <div className="mt-2 flex flex-wrap items-center gap-3">
                <QuietTextAction
                  disabled={page === 1 || sources.isFetching}
                  onClick={() => setPage(page - 1)}
                >
                  Previous conversations
                </QuietTextAction>
                <span aria-live="polite">
                  {page} / {pages}
                </span>
                <QuietTextAction
                  disabled={page >= pages || sources.isFetching}
                  onClick={() => setPage(page + 1)}
                >
                  Next conversations
                </QuietTextAction>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
