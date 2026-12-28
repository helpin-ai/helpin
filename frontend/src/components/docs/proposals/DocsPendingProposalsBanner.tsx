import { QuietMetaLine, QuietTextAction } from '@/components/design-system/quiet'
import { ArrowRight02Icon } from '@/lib/icons'
import type { DocsChangeProposal } from '@/lib/docsTypes'
import { timeAgo } from '@/lib/utils'
import { buildAutomationActivityPath } from '@/lib/automationUi'
import { ProposalSource } from './ProposalByline'
import { ProposalReviewBar } from './ProposalReviewBar'
import { flowHref, proposalSourceHref, pullRequestNumber, sourceKinds } from './proposalSources'

type OriginProps = {
  proposals: DocsChangeProposal[]
  authorNames: ReadonlyMap<string, string>
  workspaceSlug: string
  canViewActivity: boolean
}

function suggestionOrigin({ proposals, authorNames, workspaceSlug, canViewActivity }: OriginProps) {
  const first = proposals[0]!
  const flow = proposals.find((p) => p.flow)?.flow
  if (flow) {
    const mixed = proposals.some((p) => p.flow?.id !== flow.id)
    return (
      <>
        Proposed by flow <ProposalSource name={flow.name} href={flowHref(workspaceSlug, flow)} />
        {mixed && ' and other sources'}
      </>
    )
  }

  // Citations explain the evidence for an edit. Only use one for the whole
  // article if every proposal points to that same, single source.
  const source = first.sources?.[0]
  const href = source && proposalSourceHref(source, workspaceSlug, canViewActivity)
  if (
    source &&
    href &&
    proposals.every(
      (p) =>
        p.sources?.length === 1 && proposalSourceHref(p.sources[0]!, workspaceSlug, canViewActivity) === href,
    )
  ) {
    const pr = pullRequestNumber(href)
    return (
      <ProposalSource
        kind={pr ? undefined : sourceKinds[source.type]}
        name={pr ? 'GitHub PR #' + pr : source.label}
        href={href}
      />
    )
  }

  const id = first.agent_id || first.created_by
  const client = first.mcp_client_name
  if (!proposals.every((p) => (p.agent_id || p.created_by) === id && p.mcp_client_name === client)) {
    return 'Multiple sources'
  }
  const author = authorNames.get(id)
  const byline = first.agent_id ? 'Proposed by agent' : 'Proposed by'
  const run = first.agent_run_id
  if (canViewActivity && run && proposals.every((p) => p.agent_run_id === run)) {
    return (
      <ProposalSource
        kind={author ? byline : undefined}
        name={author || 'Agent run'}
        href={buildAutomationActivityPath(workspaceSlug, { run_id: run })}
      />
    )
  }
  if (!author && !client) return null
  return (
    <>
      {author && <ProposalSource kind={byline} name={author} />}
      {client && (
        <>
          {author ? ' via ' : 'Proposed via '}
          <bdi>{client}</bdi>
        </>
      )}
    </>
  )
}

export function DocsPendingProposalsBanner({
  saving,
  onReview,
  ...origin
}: OriginProps & {
  saving: boolean
  onReview: () => void
}) {
  if (!origin.proposals.length) return null
  const single = origin.proposals.length === 1 ? origin.proposals[0] : undefined
  const source = suggestionOrigin(origin)
  const when = single && (
    <time dateTime={single.created_at} className="whitespace-nowrap">
      {timeAgo(single.created_at)}
    </time>
  )

  return (
    <div className="@container mx-auto w-full max-w-3xl shrink-0 px-3 sm:px-4">
      <ProposalReviewBar className="max-w-full flex-col items-start gap-x-6 gap-y-1 px-4 py-3 text-left sm:max-w-full @[600px]:flex-row @[600px]:items-center">
        <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
          <p className="line-clamp-3 text-article font-medium @[600px]:line-clamp-2">
            {single?.summary?.trim() || 'Suggested edits'}
          </p>
          {(source || when) && (
            <QuietMetaLine
              className="flex flex-nowrap text-sm leading-5 text-quiet-text-secondary [&>span+span]:shrink-0"
              items={[source && <span className="line-clamp-2">{source}</span>, when]}
            />
          )}
        </div>
        <QuietTextAction
          onClick={onReview}
          disabled={saving}
          className="min-h-8 gap-1.5 text-body font-semibold text-quiet-accent underline-offset-4 hover:text-quiet-accent-hover hover:underline focus-visible:text-quiet-accent focus-visible:underline"
        >
          {saving ? (
            'Saving…'
          ) : (
            <>
              Review changes <ArrowRight02Icon aria-hidden className="size-4" />
            </>
          )}
        </QuietTextAction>
      </ProposalReviewBar>
    </div>
  )
}
