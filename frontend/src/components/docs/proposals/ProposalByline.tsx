import type { ReactNode } from 'react'
import { flowHref } from './proposalSources'
import { ClientSourceLabel } from '@/components/ClientSourceLabel'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { timeAgo } from '@/lib/utils'
import type { DocsChangeProposal } from '@/lib/docsTypes'

export type ProposalOrigin = {
  proposal: DocsChangeProposal
  authorNames: ReadonlyMap<string, string>
  workspaceSlug: string
}

function Origin({ proposal, authorNames, workspaceSlug }: ProposalOrigin) {
  if (proposal.flow) {
    return (
      <a
        href={flowHref(workspaceSlug, proposal.flow)}
        target="_blank"
        rel="noreferrer"
        className="min-w-0 font-medium text-quiet-text-secondary underline decoration-current/40 underline-offset-[3px] hover:text-quiet-accent focus-visible:outline-2 focus-visible:outline-quiet-field"
      >
        <span className="sr-only">Flow </span>
        <bdi>{proposal.flow.name}</bdi>
      </a>
    )
  }
  const author = authorNames.get(proposal.agent_id || proposal.created_by)
  return (
    <span>
      {author && <bdi>{author}</bdi>}
      {proposal.mcp_client_name && (
        <ClientSourceLabel className={author ? 'ml-1' : ''} name={proposal.mcp_client_name} />
      )}
    </span>
  )
}

export function ProposalByline({
  showOrigin = true,
  showTime = true,
  children,
  ...origin
}: ProposalOrigin & { showOrigin?: boolean; showTime?: boolean; children?: ReactNode }) {
  const date = new Date(origin.proposal.created_at)
  return (
    <div className="flex items-baseline justify-between gap-2 text-xs leading-5 text-quiet-text-secondary [overflow-wrap:anywhere]">
      {showOrigin && <Origin {...origin} />}
      {showTime && (
        <QuickTooltip label={date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'long' })}>
          <time
            tabIndex={0}
            dateTime={origin.proposal.created_at}
            className="shrink-0 whitespace-nowrap tabular-nums text-quiet-text-tertiary focus-visible:outline-2 focus-visible:outline-quiet-field"
          >
            {timeAgo(date)}
          </time>
        </QuickTooltip>
      )}
      {children}
    </div>
  )
}
