import { ProposalByline } from '@/components/docs/proposals/ProposalByline'
import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowLeft02Icon,
  LayoutTwoColumnIcon,
  SourceCodeIcon,
  Link01Icon,
  Loading01Icon,
  ArrowUp02Icon,
  ArrowDown01Icon,
  ArrowDown02Icon,
} from '@/lib/icons'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { Input } from '@/components/ui/input'
import { sanitizeDocsSlugInput } from '@/lib/docsSlugs'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { DocsChangeProposal, DocsBlock, DocsProposalDecision } from '@/lib/docsTypes'
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from '@/components/ui/dropdown-menu'
import { ProposalComparison, Rich } from './ProposalComparison'
import { sides, reviewIssue, describe, equal, fingerprint, reviewUnits } from './proposalCompare'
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
  onDecision,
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
  onDecision?: (decision: DocsProposalDecision) => void
  onAcceptPublish?: (slug?: string) => void
  initialSlug?: string
  publishing?: boolean
  onDiscard: () => void
  onSelectProposal: (proposalId: string) => void
}) {
  const titleRef = useRef<HTMLHeadingElement | null>(null)

  const [mode, setMode] = useState('Changes')
  const [compact, setCompact] = useState(false)

  const [menuOpen, setMenuOpen] = useState(false)
  const [slug, setSlug] = useState(initialSlug ?? '')
  const publishMessage = 'This publishes the entire article, including any other unpublished edits.'

  const [expanded, setExpanded] = useState(false)
  const canvas = useRef<HTMLDivElement>(null)
  const [cursor, setCursor] = useState(-1)
  const block = blocks?.find((b) => b.id === proposal.block_id)
  const live = proposal.scope === 'document' ? currentContent : block?.content
  const pair = sides(proposal, live)
  const units = useMemo(
    () => reviewUnits({ left: pair.left, right: pair.right }, proposal.scope),
    [pair.left, pair.right, proposal.scope],
  )
  const issue = reviewIssue(proposal, blocks, currentContent)
  const summary =
    describe(proposal, live) ||
    (units.size ? units.size + ' ' + (units.size === 1 ? 'change' : 'changes') + ' remaining' : '')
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
        menuOpen ||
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
  }, [busy, menuOpen, next, previous, onSelectProposal])
  function jump(direction: number) {
    const edits = canvas.current?.querySelectorAll<HTMLElement>(
      '[data-review-change]:not([data-review-change] [data-review-change])',
    )
    if (!edits?.length) return
    const position =
      cursor < 0 && direction < 0 ? edits.length - 1 : (cursor + direction + edits.length) % edits.length
    setCursor(position)
    const edit = edits[position]!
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
      <div className="flex min-h-0 flex-1 flex-col @[710px]:flex-row">
        <section className="@container flex min-h-0 min-w-0 flex-1 flex-col">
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
                  setCursor(-1)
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
                'mx-auto max-w-3xl space-y-4 px-4 py-6 @[710px]:px-8',
                mode === 'Side by side' && 'max-w-none',
              )}
            >
              <h1 className="text-2xl font-semibold tracking-tight">
                {title || proposalScopeLabel(proposal.scope)}
              </h1>
              {mode === 'Changes' && !unchanged && structured && (
                <div className="sticky top-0 z-10 flex flex-wrap items-center gap-1 bg-background py-1 text-xs text-muted-foreground">
                  <span className="mr-auto tabular-nums" aria-live="polite">
                    {cursor >= 0 ? (
                      'Change ' + (cursor + 1) + ' of ' + units.size
                    ) : units.size ? (
                      <>
                        <span className="@[460px]:hidden">
                          {units.size} {units.size === 1 ? 'change' : 'changes'}
                        </span>
                        <span className="hidden @[460px]:inline">{summary}</span>
                      </>
                    ) : (
                      summary || proposalScopeLabel(proposal.scope)
                    )}
                  </span>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="px-1 text-xs @[460px]:px-3"
                    aria-pressed={compact}
                    onClick={() => {
                      setCursor(-1)
                      setCompact(!compact)
                    }}
                  >
                    {compact ? 'Show all' : 'Changes only'}
                  </Button>
                  {units.size > 0 && (
                    <div
                      role="group"
                      aria-label="Changes in this proposal"
                      className="flex items-center border-l pl-1 ml-auto"
                    >
                      {units.size > 1 && (
                        <QuickTooltip label="Previous change">
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label="Previous change"
                            onClick={() => jump(-1)}
                          >
                            <ArrowUp02Icon />
                          </Button>
                        </QuickTooltip>
                      )}
                      <Button
                        variant="ghost"
                        size="sm"
                        className="px-2 text-xs text-foreground"
                        onClick={() => jump(1)}
                      >
                        {units.size === 1 ? 'Find change' : 'Next change'}
                        <ArrowDown02Icon />
                      </Button>
                    </div>
                  )}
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
                  units={units}
                  onDecision={
                    canAccept && onDecision
                      ? (d) => {
                          if (!d.before.length) {
                            if (d.action === 'accept') onApply()
                            else onDiscard()
                          } else onDecision(d)
                        }
                      : undefined
                  }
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
        <aside className="flex max-h-[45%] shrink-0 flex-col border-t @[710px]:max-h-none @[710px]:w-[266px] @[900px]:w-[300px] @[710px]:border-l @[710px]:border-t-0">
          <header className="flex min-h-10 items-center gap-1 border-b px-4 py-1">
            <h2 tabIndex={-1} ref={titleRef} className="mr-auto text-sm font-semibold outline-none">
              {index >= 0
                ? 'Proposal ' + (index + 1) + ' of ' + pendingProposals.length
                : 'Proposal · ' + proposal.status}
            </h2>
            {pendingProposals.length > 1 && (
              <Button
                variant="ghost"
                size="sm"
                className="px-1 text-xs @[710px]:hidden"
                aria-expanded={expanded}
                onClick={() => setExpanded(!expanded)}
              >
                {expanded ? 'Close list' : 'Switch proposal'}
              </Button>
            )}
          </header>
          <div className="min-h-0 flex-1 overflow-y-auto [overflow-wrap:anywhere]">
            <div className={cn('space-y-3 p-4', expanded && 'hidden @[710px]:block')}>
              <div className="flex flex-wrap gap-1 text-xs text-muted-foreground">
                <ProposalByline proposal={proposal} authorNames={authorNames} />
              </div>
              {/* Keep the description with its row when the queue is visible. */}
              <p
                className={cn(
                  'text-sm leading-relaxed',
                  pendingProposals.length > 1 && index >= 0 && (expanded ? 'hidden' : '@[710px]:hidden'),
                )}
              >
                {proposal.summary}
              </p>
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
                <div className={cn(!expanded && 'hidden @[710px]:block')}>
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
                        onClick={() => {
                          setExpanded(false)
                          onSelectProposal(p.id)
                        }}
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
                        <span className="mt-1 block text-muted-foreground leading-relaxed">{p.summary}</span>
                      </button>
                    )
                  })}
                </div>
              </nav>
            )}
          </div>
          <footer className="shrink-0 border-t px-4 pt-4 pb-[calc(1.5rem+env(safe-area-inset-bottom))]">
            {publishing ? (
              <p role="status" className="flex items-center gap-2 text-xs">
                <Loading01Icon className="size-4 animate-spin" />
                Publishing…
              </p>
            ) : !pending || !canEdit ? (
              <p className="text-xs text-muted-foreground">{pending ? 'Read only' : proposal.status}</p>
            ) : (
              <div className="flex items-center justify-between gap-2">
                <Button
                  variant="ghost"
                  size="sm"
                  className="px-2 text-xs"
                  disabled={busy}
                  onClick={() => onDiscard()}
                >
                  {discarding && <Loading01Icon className="animate-spin" />}Reject all
                </Button>
                <div className="inline-flex items-center">
                  <QuickTooltip label="Accept all remaining changes in this proposal without publishing.">
                    <Button
                      size="sm"
                      className={cn('px-4 text-xs', onAcceptPublish && 'rounded-r-none pr-3')}
                      disabled={!canAccept}
                      onClick={() => onApply()}
                    >
                      {applying && <Loading01Icon className="animate-spin" />}Accept all
                    </Button>
                  </QuickTooltip>
                  {onAcceptPublish && (
                    <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
                      <DropdownMenuTrigger asChild>
                        <Button
                          size="icon-sm"
                          className="rounded-l-none border-l-primary-foreground/30"
                          aria-label="More acceptance options"
                          disabled={!canAccept}
                        >
                          <ArrowDown01Icon />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" side="top" className="w-60">
                        {initialSlug !== undefined && (
                          <label className="block p-2 text-xs">
                            Public article URL
                            <Input
                              className="mt-1"
                              value={slug}
                              onChange={(event) => setSlug(sanitizeDocsSlugInput(event.target.value))}
                              onKeyDown={(event) => {
                                if (event.key !== 'Escape' && event.key !== 'ArrowDown')
                                  event.stopPropagation()
                              }}
                            />
                          </label>
                        )}
                        <DropdownMenuItem
                          disabled={!canAccept || (initialSlug !== undefined && !slug)}
                          onSelect={() => onAcceptPublish(initialSlug === undefined ? undefined : slug)}
                          className="flex-col items-start gap-1"
                        >
                          <span className="font-medium">Accept all &amp; publish</span>
                          <span className="text-xs text-muted-foreground">{publishMessage}</span>
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  )}
                </div>
              </div>
            )}
          </footer>
        </aside>
      </div>
    </div>
  )
}
