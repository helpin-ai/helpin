import { flowHref } from './proposalSources'
import { ClientSourceLabel } from '@/components/ClientSourceLabel'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { timeAgo } from '@/lib/utils'
import type { DocsChangeProposal } from '@/lib/docsTypes'

export function ProposalByline({
  proposal,
  authorNames,
  workspaceSlug,
}: {
  proposal: DocsChangeProposal
  authorNames: ReadonlyMap<string, string>
  workspaceSlug: string
}) {
  const author = authorNames.get(proposal.agent_id || proposal.created_by)
  const date = new Date(proposal.created_at)
  return (
    <div className="flex items-start justify-between gap-3 text-xs leading-5 text-muted-foreground">
      <div className="min-w-0 [overflow-wrap:anywhere]">
        {author ? (
          <>
            Suggested by <bdi className="font-medium text-foreground">{author}</bdi>
          </>
        ) : (
          'Suggested'
        )}
        {proposal.flow && (
          <span className="block">
            Flow{' '}
            <a
              href={flowHref(workspaceSlug, proposal.flow)}
              target="_blank"
              rel="noreferrer"
              className="font-medium text-foreground underline decoration-current/40 underline-offset-[3px] hover:text-quiet-accent"
            >
              <bdi>{proposal.flow.name}</bdi>
            </a>
          </span>
        )}
        {proposal.mcp_client_name && <ClientSourceLabel className="block" name={proposal.mcp_client_name} />}
      </div>
      <QuickTooltip label={date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'long' })}>
        <time
          tabIndex={0}
          dateTime={proposal.created_at}
          className="shrink-0 whitespace-nowrap tabular-nums focus-visible:outline-ring"
        >
          {timeAgo(date)}
        </time>
      </QuickTooltip>
    </div>
  )
}
