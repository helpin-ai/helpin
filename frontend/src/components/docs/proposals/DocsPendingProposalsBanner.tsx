import type { ReactNode } from 'react'
import { QuietTextAction } from '@/components/design-system/quiet'
import { ArrowRight02Icon } from '@/lib/icons'
import type { DocsChangeProposal } from '@/lib/docsTypes'
import { timeAgo } from '@/lib/utils'
import { buildAutomationActivityPath } from '@/lib/automationUi'
import { proposalScopeLabel } from '../proposalPreview'
import { flowHref, proposalSourceHref, pullRequestNumber } from './proposalSources'

type OriginProps = {
  proposals: DocsChangeProposal[]
  authorNames: ReadonlyMap<string, string>
  workspaceSlug: string
  canViewActivity: boolean
}

function OriginLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      className="font-semibold underline decoration-current/40 underline-offset-[3px] hover:text-quiet-accent focus-visible:outline-ring"
    >
      <bdi>{children}</bdi>
    </a>
  )
}

function SuggestionOrigin({ proposals, authorNames, workspaceSlug, canViewActivity }: OriginProps) {
  const first = proposals[0]!
  const flow = proposals.find((p) => p.flow)?.flow
  if (flow) {
    const mixed = proposals.some((p) => p.flow?.id !== flow.id)
    return (
      <>
        Suggested edits from the <OriginLink href={flowHref(workspaceSlug, flow)}>{flow.name}</OriginLink>{' '}
        flow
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
    const label = pr ? 'GitHub PR #' + pr : source.label
    const context =
      source.type === 'conversation'
        ? 'the support conversation '
        : source.type === 'document'
          ? 'the article '
          : source.type === 'coverage_gap'
            ? 'the coverage gap '
            : ''
    return (
      <>
        Suggestions based on {context}
        <OriginLink href={href}>{label}</OriginLink>
      </>
    )
  }

  const id = first.agent_id || first.created_by
  const author = authorNames.get(id)
  const client = first.mcp_client_name
  if (!proposals.every((p) => (p.agent_id || p.created_by) === id && p.mcp_client_name === client)) {
    return <>Suggestions from multiple sources</>
  }
  const run = first.agent_run_id
  if (canViewActivity && run && proposals.every((p) => p.agent_run_id === run)) {
    return (
      <>
        Edits suggested by{' '}
        <OriginLink href={buildAutomationActivityPath(workspaceSlug, { run_id: run })}>
          {author || 'an agent'}
        </OriginLink>
      </>
    )
  }
  if (author || client) {
    return (
      <>
        Suggested edits
        {author && (
          <>
            {' '}
            from <bdi className="font-semibold">{author}</bdi>
          </>
        )}
        {client && (
          <>
            {' '}
            via <bdi className="font-semibold">{client}</bdi>
          </>
        )}
      </>
    )
  }
  return (
    <>{proposals.length === 1 ? proposalScopeLabel(first.scope) + ' ready' : 'Suggested edits available'}</>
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
  return (
    <div className="max-h-[35dvh] shrink-0 overflow-y-auto border-b border-quiet-accent/15 bg-quiet-accent/[0.04] px-3 py-1.5 text-center text-sm text-quiet-text-primary">
      <div className="flex flex-wrap items-center justify-center gap-x-4">
        <div className="flex min-w-0 items-center gap-2 py-1">
          <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-quiet-accent" />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            <SuggestionOrigin {...origin} />
            {single && (
              <time
                dateTime={single.created_at}
                className="ml-2 whitespace-nowrap text-xs text-muted-foreground"
              >
                {timeAgo(single.created_at)}
              </time>
            )}
          </span>
        </div>
        <QuietTextAction
          onClick={onReview}
          disabled={saving}
          className="min-h-8 gap-1.5 font-semibold text-quiet-accent hover:text-quiet-accent-hover hover:underline underline-offset-4"
        >
          {saving ? (
            'Saving…'
          ) : (
            <>
              Review changes <ArrowRight02Icon aria-hidden className="size-3.5" />
            </>
          )}
        </QuietTextAction>
      </div>
      {single?.summary && (
        <p className="mx-auto max-w-2xl pb-1.5 text-xs leading-5 text-quiet-text-secondary [overflow-wrap:anywhere]">
          {single.summary}
        </p>
      )}
    </div>
  )
}
