import { ProposalByline } from '@/components/docs/proposals/ProposalByline'
import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowLeft02Icon,
  LayoutTwoColumnIcon,
  SourceCodeIcon,
  Link01Icon,
  Loading01Icon,
  ArrowUp02Icon,
  ArrowDown02Icon,
} from '@/lib/icons'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { PublishSlugDialog } from '@/components/docs/helpcenter/PublishSlugDialog'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { DocsChangeProposal, DocsBlock } from '@/lib/docsTypes'
import { ConfirmDialog } from '@/components/pm/ConfirmDialog'
import { ProposalComparison, Rich } from './ProposalComparison'
import { sides, reviewIssue, describe, equal, fingerprint } from './proposalCompare'
import { asProposalBlockNode, proposalDiffRows, proposalScopeLabel } from '@/components/docs/proposalPreview'

function proposalSourceHref(
  source: NonNullable<DocsChangeProposal['sources']>[number],
  workspaceSlug: string,
): string | null {
  if (source.url && /^https?:\/\//i.test(source.url)) return source.url
  if (!source.id) return null
  const id = encodeURIComponent(source.id)
  if (source.type === 'conversation') return `/w/${workspaceSlug}/support/${id}`
  if (source.type === 'document') return `/w/${workspaceSlug}/docs/documents/${id}`
  if (source.type === 'coverage_gap') return `/w/${workspaceSlug}/support/coverage?gap=${id}`
  return null
}

export function ProposalReviewView({
  proposal,
  authorNames,
  pendingProposals,
  currentText,
  blocks,
  currentContent,
  title,
  checking,
  loadFailed,
  onRetry,
  canEdit,
  applying,
  discarding,
  workspaceSlug,
  onBack,
  onApply,
  onAcceptPublish,
  initialSlug,
  publishing,
  onDiscard,
  onSelectProposal,
}: {
  proposal: DocsChangeProposal
  authorNames: ReadonlyMap<string, string>
  pendingProposals: DocsChangeProposal[]
  currentText: string
  blocks?: DocsBlock[]
  currentContent?: unknown
  title?: string
  checking?: boolean
  loadFailed?: boolean
  onRetry?: () => void
  canEdit: boolean
  applying: boolean
  discarding: boolean
  workspaceSlug: string
  onBack: () => void
  onApply: () => void
  onAcceptPublish?: (slug?: string) => void
  initialSlug?: string
  publishing?: boolean
  onDiscard: () => void
  onSelectProposal: (proposalId: string) => void
}) {
  const titleRef = useRef<HTMLHeadingElement | null>(null)

  const [mode, setMode] = useState('Changes')
  const [compact, setCompact] = useState(false)
  const [confirm, setConfirm] = useState<'Accept' | 'Reject' | 'Accept and publish' | null>(null)
  const [slug, setSlug] = useState(initialSlug ?? '')
  const publishMessage = 'This publishes the entire article, including any other unpublished edits.'
  const publishingFirst = confirm === 'Accept and publish' && initialSlug !== undefined
  const [expanded, setExpanded] = useState(false)
  const canvas = useRef<HTMLDivElement>(null)
  const cursor = useRef(-1)
  const block = blocks?.find((b) => b.id === proposal.block_id)
  const live = proposal.scope === 'document' ? currentContent : block?.content
  const pair = sides(proposal, live)
  const issue = reviewIssue(proposal, blocks, currentContent)
  const summary = describe(proposal, live)
  const pending = proposal.status === 'pending'
  const index = pendingProposals.findIndex((p) => p.id === proposal.id)
  const busy = applying || discarding || publishing
  const overlapping = pendingProposals.some(
    (p) =>
      p.id !== proposal.id &&
      (p.scope === 'document' || proposal.scope === 'document' || p.block_id === proposal.block_id),
  )
  const instruction =
    /\b(?:discard|reject|ignore|supersedes?|in place of)\b.{0,60}\b(?:proposal|suggestion)\b/i.test(
      proposal.content_markdown,
    )
  const base = proposal.base_markdown || currentText

  const structured =
    (proposal.scope === 'insert_after' || !!pair.left || (proposal.scope === 'document' && !base)) &&
    (proposal.scope === 'delete_block' || !!pair.right)
  // Source must compare like with like too. The old Markdown snapshot can
  // contain flattened table cells, so use the canonical stored JSON when available.
  const rows = useMemo(() => {
    if (!structured) return proposalDiffRows(proposal.scope, base, proposal.content_markdown ?? '')
    if (mode !== 'Source') return []
    const source = (node: unknown) => (node ? JSON.stringify(JSON.parse(fingerprint(node)), null, 2) : '')
    return proposalDiffRows(proposal.scope, source(pair.left), source(pair.right))
  }, [proposal, base, structured, mode, pair.left, pair.right])
  const unchanged = structured ? equal(pair.left, pair.right) : rows.every((r) => r.kind === 'kept')
  const previous = pendingProposals[index - 1],
    next = pendingProposals[index + 1]
  const context = asProposalBlockNode(live ?? proposal.base_content)
  const canAccept = canEdit && pending && !issue && !busy && !loadFailed && !checking && !unchanged
  const warning = loadFailed
    ? 'Could not verify the current draft.'
    : checking
      ? 'Checking the latest draft…'
      : issue ||
        (instruction
          ? 'This text may contain instructions for the reviewer. They will be saved as article content.'
          : overlapping
            ? 'Another proposal affects this location. Check both before accepting.'
            : '')
  useEffect(() => {
    titleRef.current?.focus()
  }, [proposal.id])
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (
        busy ||
        confirm ||
        e.altKey ||
        e.ctrlKey ||
        e.metaKey ||
        e.shiftKey ||
        e.defaultPrevented ||
        (e.target instanceof HTMLElement &&
          e.target.closest('input,textarea,select,[contenteditable=true],[role=dialog]'))
      )
        return
      const target = e.key === 'j' ? next : e.key === 'k' ? previous : null
      if (target) {
        e.preventDefault()
        onSelectProposal(target.id)
      }
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  }, [busy, confirm, next, previous, onSelectProposal])
  function jump(direction: number) {
    const edits = canvas.current?.querySelectorAll<HTMLElement>('[data-edit]:not([data-edit] [data-edit])')
    if (!edits?.length) return
    cursor.current =
      cursor.current < 0 && direction < 0
        ? edits.length - 1
        : (cursor.current + direction + edits.length) % edits.length
    const edit = edits[cursor.current]!
    edit.tabIndex = -1
    edit.focus({ preventScroll: true })
    edit.scrollIntoView({ block: 'center', inline: 'nearest' })
  }
  const position = blocks?.findIndex((b) => b.id === proposal.block_id) ?? -1
  const nearby = (offset: number) => asProposalBlockNode(blocks?.[position + offset]?.content)
  const showAround = position >= 0 && proposal.scope !== 'document' && !issue && !compact && mode !== 'Source'
  const before = showAround && proposal.scope !== 'insert_after' ? nearby(-1) : null
  const after = showAround ? nearby(1) : null
  return (
    <div className="@container flex min-h-0 min-w-0 flex-1 flex-col bg-background">
      <div role="status" className="sr-only">
        Reviewing proposal {proposal.summary}
      </div>
      <div className="flex min-h-0 flex-1 flex-col @[780px]:flex-row">
        <section className="flex min-h-0 min-w-0 flex-1 flex-col">
          <div className="flex shrink-0 items-center gap-1 overflow-x-auto border-b px-2 py-1">
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label="Back to document"
              disabled={busy}
              onClick={onBack}
            >
              <ArrowLeft02Icon />
            </Button>
            {['Changes', 'Current', 'Proposed', 'Side by side', 'Source'].map((m) => (
              <Button
                size="sm"
                variant="ghost"
                key={m}
                title={m === 'Current' && issue ? 'Original' : m}
                aria-label={m === 'Current' && issue ? 'Original' : m}
                className={cn(
                  'shrink-0 rounded-none border-b-2 border-transparent px-1 @[500px]:px-2 text-xs text-muted-foreground',
                  m === mode && 'border-b-foreground text-foreground',
                )}
                aria-pressed={mode === m}
                onClick={() => {
                  cursor.current = -1
                  setMode(m)
                }}
              >
                {m === 'Side by side' || m === 'Source' ? (
                  <>
                    {m === 'Source' ? <SourceCodeIcon /> : <LayoutTwoColumnIcon />}
                    <span className="hidden @[510px]:inline">{m}</span>
                  </>
                ) : m === 'Current' && issue ? (
                  'Original'
                ) : (
                  m
                )}
              </Button>
            ))}
          </div>
          <div ref={canvas} className="min-h-0 flex-1 overflow-auto">
            <div
              className={cn(
                'mx-auto max-w-3xl space-y-4 px-4 py-6 @[780px]:px-8',
                mode === 'Side by side' && 'max-w-none',
              )}
            >
              <h1 className="text-2xl font-semibold tracking-tight">
                {title || proposalScopeLabel(proposal.scope)}
              </h1>
              {mode === 'Changes' && !unchanged && structured && (
                <div className="sticky top-0 z-10 flex flex-wrap items-center gap-1 bg-background py-1 text-xs text-muted-foreground">
                  <span className="mr-auto">{summary || proposalScopeLabel(proposal.scope)}</span>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="text-xs"
                    aria-pressed={compact}
                    onClick={() => {
                      cursor.current = -1
                      setCompact(!compact)
                    }}
                  >
                    {compact ? 'Show all' : 'Changes only'}
                  </Button>
                  {[-1, 1].map((dir) => (
                    <Button
                      key={dir}
                      variant="ghost"
                      size="sm"
                      aria-label={dir < 0 ? 'Previous edit' : 'Next edit'}
                      onClick={() => jump(dir)}
                    >
                      {dir < 0 ? <ArrowUp02Icon /> : <ArrowDown02Icon />}
                    </Button>
                  ))}
                </div>
              )}
              {before && ['paragraph', 'heading'].includes(before.type ?? '') && (
                <div className="proposal-rich">
                  <Rich right={before} clean />
                </div>
              )}
              {unchanged && mode === 'Changes' && <p>No changes detected.</p>}
              {mode === 'Source' || (!structured && mode === 'Changes') ? (
                <>
                  {structured && (
                    <div className="space-y-2 text-sm">
                      <p className="font-medium">Stored document structure</p>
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
                  workspaceId={proposal.workspace_id}
                  compact={compact}
                  mode={mode}
                  context={proposal.scope === 'insert_after' ? (context ?? undefined) : undefined}
                />
              )}
              {after && ['paragraph', 'heading'].includes(after.type ?? '') && (
                <div className="proposal-rich">
                  <Rich right={after} clean />
                </div>
              )}
              {issue && context && (
                <details>
                  <summary className="cursor-pointer text-sm font-medium">Latest draft</summary>
                  <div className="proposal-rich">
                    <Rich right={context} clean />
                  </div>
                </details>
              )}
            </div>
          </div>
        </section>
        <aside className="flex max-h-[45%] shrink-0 flex-col border-t @[780px]:max-h-none @[780px]:w-[300px] @[780px]:border-l @[780px]:border-t-0">
          <header className="flex items-center gap-1 border-b px-4 py-1">
            <h2 tabIndex={-1} ref={titleRef} className="mr-auto text-sm font-semibold outline-none">
              Proposed changes{' '}
              <span className="font-normal text-muted-foreground">
                {index >= 0 ? index + 1 + ' of ' + pendingProposals.length : proposal.status}
              </span>
            </h2>
            <Button
              size="sm"
              variant="ghost"
              aria-label="Previous proposal"
              title="Previous proposal (K)"
              disabled={!previous || busy}
              onClick={() => previous && onSelectProposal(previous.id)}
            >
              <ArrowUp02Icon />
            </Button>
            <Button
              size="sm"
              variant="ghost"
              aria-label="Next proposal"
              title="Next proposal (J)"
              disabled={!next || busy}
              onClick={() => next && onSelectProposal(next.id)}
            >
              <ArrowDown02Icon />
            </Button>
          </header>
          <div className="min-h-0 flex-1 overflow-y-auto [overflow-wrap:anywhere]">
            <div className="space-y-3 p-4">
              <div className="flex flex-wrap gap-1 text-xs text-muted-foreground">
                <ProposalByline proposal={proposal} authorNames={authorNames} />
              </div>
              <p className="text-sm leading-relaxed">{proposal.summary}</p>
              {!!proposal.sources?.length && (
                <div className="flex flex-col items-start gap-1">
                  {proposal.sources.map((s, i) => {
                    const href = proposalSourceHref(s, workspaceSlug)
                    const pr = href?.match(/^https?:\/\/github\.com\/[^/]+\/[^/]+\/pull\/(\d+)/i)
                    return href ? (
                      <a
                        key={i}
                        href={href}
                        target="_blank"
                        rel="noreferrer"
                        className="text-xs font-medium text-primary hover:underline"
                      >
                        <Link01Icon className="mr-1 inline size-3" />
                        {pr
                          ? 'View PR #' + pr[1]
                          : s.label ||
                            (s.type === 'coverage_gap' ? 'View coverage gap' : 'View document')}{' '}
                        ↗
                      </a>
                    ) : (
                      <span key={i} className="text-xs">
                        {s.label}
                      </span>
                    )
                  })}
                </div>
              )}
              {warning && (
                <p
                  role="alert"
                  className="rounded border border-amber-500/40 bg-amber-500/10 p-2 text-xs leading-relaxed"
                >
                  {warning}
                  {loadFailed && (
                    <Button variant="ghost" size="sm" onClick={onRetry}>
                      Retry
                    </Button>
                  )}
                </p>
              )}
            </div>
            {pendingProposals.length > 1 && (
              <nav aria-label="Document proposals" className="border-t py-2">
                <Button
                  variant="ghost"
                  size="sm"
                  className="w-full @[780px]:hidden"
                  aria-expanded={expanded}
                  onClick={() => setExpanded(!expanded)}
                >
                  All proposals ({pendingProposals.length})
                </Button>
                <div className={cn(!expanded && 'hidden @[780px]:block')}>
                  {pendingProposals.map((p, i) => {
                    const target = blocks?.find((b) => b.id === p.block_id)
                    const kind = target?.type ?? asProposalBlockNode(p.content)?.type
                    const names: Record<string, string> = {
                      table: 'Table',
                      bulletList: 'List',
                      orderedList: 'Numbered list',
                      taskList: 'Checklist',
                      heading: 'Heading',
                      paragraph: 'Paragraph',
                      codeBlock: 'Code',
                      image: 'Image',
                      resizableImage: 'Image',
                    }
                    const active = p.id === proposal.id
                    return (
                      <button
                        key={p.id}
                        disabled={busy}
                        aria-current={active ? 'true' : undefined}
                        onClick={() => onSelectProposal(p.id)}
                        className={cn(
                          'block w-full border-l-2 border-transparent px-4 py-3 text-left text-xs hover:bg-muted',
                          active && 'border-foreground bg-muted/60',
                        )}
                      >
                        <span className="block font-medium">
                          {i + 1}.{' '}
                          {p.scope === 'block' && kind && names[kind]
                            ? names[kind]
                            : proposalScopeLabel(p.scope)}
                        </span>
                        {!active && (
                          <span className="mt-1 line-clamp-2 text-muted-foreground">{p.summary}</span>
                        )}
                      </button>
                    )
                  })}
                </div>
              </nav>
            )}
          </div>
          <footer className="shrink-0 space-y-2 border-t p-3">
            {publishing ? (
              <p role="status" className="flex items-center gap-2 text-xs">
                <Loading01Icon className="size-4 animate-spin" />
                Publishing…
              </p>
            ) : !pending || !canEdit ? (
              <p className="text-xs text-muted-foreground">{pending ? 'Read only' : proposal.status}</p>
            ) : (
              <div className="flex flex-wrap items-center justify-end gap-1">
                <Button
                  variant="ghost"
                  size="sm"
                  className="mr-auto px-2 text-xs"
                  disabled={busy}
                  onClick={() => setConfirm('Reject')}
                >
                  {discarding && <Loading01Icon className="animate-spin" />}Reject
                </Button>
                <QuickTooltip label="Save this proposal to the draft without publishing.">
                  <Button
                    variant={onAcceptPublish ? 'outline' : 'default'}
                    className="px-3 text-xs"
                    size="sm"
                    disabled={!canAccept}
                    onClick={() => setConfirm('Accept')}
                  >
                    {applying && <Loading01Icon className="animate-spin" />}Accept
                  </Button>
                </QuickTooltip>
                {onAcceptPublish && (
                  <Button
                    size="sm"
                    className="px-3 text-xs"
                    disabled={!canAccept}
                    onClick={() => setConfirm('Accept and publish')}
                  >
                    Accept and publish
                  </Button>
                )}
              </div>
            )}
          </footer>
        </aside>
      </div>
      {publishingFirst && (
        <PublishSlugDialog
          open
          onOpenChange={(open) => {
            if (!open) setConfirm(null)
          }}
          title="Accept and publish this article?"
          description={[publishMessage, 'Confirm the public URL.', warning].filter(Boolean).join(' ')}
          slug={slug}
          onSlugChange={setSlug}
          confirmLabel="Accept and publish"
          isPublishing={!canAccept}
          onConfirm={() => {
            if (canAccept && slug) {
              setConfirm(null)
              onAcceptPublish?.(slug)
            }
          }}
        />
      )}
      <ConfirmDialog
        open={!!confirm && !publishingFirst}
        onOpenChange={(open) => {
          if (!open) setConfirm(null)
        }}
        title={
          confirm === 'Accept and publish'
            ? 'Accept and publish this article?'
            : (confirm ?? 'Review') + ' this proposal?'
        }
        description={
          <>
            {proposal.summary}
            <br />
            {confirm === 'Accept and publish'
              ? publishMessage
              : confirm === 'Accept'
                ? 'This applies all changes in the proposal.'
                : 'This removes the proposal and leaves the draft unchanged.'}
            {warning && (
              <>
                <br />
                {warning}
              </>
            )}
          </>
        }
        variant={confirm === 'Reject' ? 'destructive' : 'default'}
        confirmLabel={confirm ?? 'Confirm'}
        onConfirm={() => {
          if (confirm === 'Accept' && canAccept) onApply()
          if (confirm === 'Accept and publish' && canAccept) onAcceptPublish?.()
          if (confirm === 'Reject' && pending && canEdit && !busy) onDiscard()
        }}
      />
    </div>
  )
}
