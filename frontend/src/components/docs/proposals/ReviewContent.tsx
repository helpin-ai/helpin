import type { DocsProposalDecision } from '@/lib/docsTypes'
import { cn } from '@/lib/utils'
import { proposalDiffRows } from '../proposalPreview'
import { fingerprint } from './proposalCompare'
import { ProposalComparison } from './ProposalComparison'
import type { ReviewEntry } from './documentReview'

export function ReviewContent({
  entry,
  mode,
  onDecision,
}: {
  entry: ReviewEntry
  mode: string
  onDecision?: (d: DocsProposalDecision) => void
}) {
  const { p: proposal, unchanged, structured, pair, base, units } = entry
  const source = (node: unknown) => (node ? JSON.stringify(JSON.parse(fingerprint(node)), null, 2) : '')
  const rows =
    mode === 'Source' && structured
      ? proposalDiffRows(proposal.scope, source(pair.left), source(pair.right))
      : entry.rows
  return (
    <>
      {unchanged && mode === 'Changes' && <p>No changes detected.</p>}
      {mode === 'Source' || (!structured && mode === 'Changes') ? (
        <>
          {structured && (
            <div className="space-y-2 text-sm">
              <p className="font-medium">{entry.title} · Stored document structure</p>
              {proposal.content_markdown && (
                <details>
                  <summary className="cursor-pointer">Proposed Markdown</summary>
                  <pre className="mt-2 whitespace-pre-wrap [overflow-wrap:anywhere]">
                    {proposal.content_markdown}
                  </pre>
                </details>
              )}
            </div>
          )}
          {!structured && (
            <p className="text-xs text-muted-foreground">
              Structured comparison unavailable. Showing source text.
            </p>
          )}
          <div className="font-mono text-sm">
            {rows.map((r, i) => (
              <div
                key={i}
                className={cn(
                  'flex gap-2 whitespace-pre-wrap [overflow-wrap:anywhere]',
                  r.kind === 'added' && 'bg-emerald-500/10',
                  r.kind === 'deleted' && 'bg-rose-500/10',
                )}
              >
                <span>{r.kind === 'added' ? '+' : r.kind === 'deleted' ? '-' : ''}</span>
                <span>
                  {r.kind === 'kept'
                    ? r.text
                    : r.segments.map((v, k) =>
                        !v.changed ? (
                          v.text
                        ) : r.kind === 'added' ? (
                          <ins key={k}>{v.text}</ins>
                        ) : (
                          <del key={k}>{v.text}</del>
                        ),
                      )}
                </span>
              </div>
            ))}
          </div>
        </>
      ) : !structured ? (
        <div className="whitespace-pre-wrap">
          {mode !== 'Proposed' && <p>{proposal.scope === 'insert_after' ? '' : base}</p>}
          {mode !== 'Current' && <p>{proposal.content_markdown}</p>}
        </div>
      ) : (
        <ProposalComparison
          key={mode}
          pair={pair}
          units={units}
          onDecision={onDecision}
          workspaceId={proposal.workspace_id}
          mode={mode}
        />
      )}
    </>
  )
}
