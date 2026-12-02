import { ClientSourceLabel } from '@/components/ClientSourceLabel'
import { timeAgo } from '@/lib/utils'
import type { DocsChangeProposal } from '@/lib/docsTypes'

export function ProposalByline({ proposal, authorNames }: {
  proposal: DocsChangeProposal
  authorNames: ReadonlyMap<string, string>
}) {
  const author = authorNames.get(proposal.agent_id || proposal.created_by)
  return (
    <>
      <span>{author ? `${author} proposed an update` : 'Proposed update'}</span>
      <span>·</span>
      <span>
        {timeAgo(proposal.created_at)}
        {proposal.mcp_client_name && <> <ClientSourceLabel name={proposal.mcp_client_name} /></>}
      </span>
    </>
  )
}
