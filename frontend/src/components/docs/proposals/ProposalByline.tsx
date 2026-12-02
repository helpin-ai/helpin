import { ClientSourceLabel } from '@/components/ClientSourceLabel'
import type { DocsChangeProposal } from '@/lib/docsTypes'

export function ProposalByline({ proposal, authorNames }: {
  proposal: DocsChangeProposal
  authorNames: ReadonlyMap<string, string>
}) {
  const author = authorNames.get(proposal.agent_id || proposal.created_by)
  return (
    <span>
      {author ? `${author} proposed an update` : 'Proposed update'}
      {proposal.mcp_client_name && <> <ClientSourceLabel name={proposal.mcp_client_name} /></>}
    </span>
  )
}
