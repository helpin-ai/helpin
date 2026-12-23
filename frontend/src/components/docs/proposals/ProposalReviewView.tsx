import { proposalSourceHref, pullRequestNumber } from './proposalSources'
import { ProposalByline } from '@/components/docs/proposals/ProposalByline'
import { Fragment, useLayoutEffect, useEffect, useMemo, useRef, useState } from 'react'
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
import { ProposalReviewBar } from './ProposalReviewBar'
import { ReviewContent } from './ReviewContent'
import { documentReview, type ReviewEntry } from './documentReview'
import { ProposalComparison } from './ProposalComparison'
import { asProposalBlockNode, proposalScopeLabel } from '@/components/docs/proposalPreview'

function Attribution({
  proposal,
  authorNames,
  workspaceSlug,
  canViewActivity = false,
  showAuthor = true,
}: {
  proposal: DocsChangeProposal
  authorNames: ReadonlyMap<string, string>
  workspaceSlug: string
  canViewActivity?: boolean
  showAuthor?: boolean
}) {
  return (
    <>
      {showAuthor && (
        <ProposalByline proposal={proposal} authorNames={authorNames} workspaceSlug={workspaceSlug} />
      )}
      {!!proposal.sources?.length && (
        <div className="flex flex-col items-start gap-1">
          {proposal.sources.map((s, i) => {
            const href = proposalSourceHref(s, workspaceSlug, canViewActivity)
            const pr = href && pullRequestNumber(href)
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
                  ? 'View PR #' + pr
                  : s.label ||
                    (s.type === 'coverage_gap'
                      ? 'View coverage gap'
                      : s.type === 'conversation'
                        ? 'View conversation'
                        : s.type === 'document'
                          ? 'View document'
                          : 'View source')}{' '}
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
    </>
  )
}

export type ReviewPosition = { index: number; proposalId: string }

function editsIn(canvas: HTMLElement | null) {
  return canvas?.querySelectorAll<HTMLElement>(
    '[data-review-change]:not([data-review-change] [data-review-change])',
  )
}

function focusEdit(edit: HTMLElement) {
  edit.tabIndex = -1
  edit.focus({ preventScroll: true })
  edit.scrollIntoView?.({ block: 'center', inline: 'nearest' })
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
  canViewActivity = false,
  onBack,
  onApply,
  resume,
  onDecision,
  onAcceptPublish,
  initialSlug,
  publishing,
  onDiscard,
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
  canViewActivity?: boolean
  onBack: () => void
  onApply: (ids: string[]) => void
  resume?: ReviewPosition
  onDecision?: (decision: DocsProposalDecision, position: ReviewPosition) => void
  onAcceptPublish?: (ids: string[], slug?: string) => void
  initialSlug?: string
  publishing?: boolean
  onDiscard: (ids: string[]) => void
}) {
  const titleRef = useRef<HTMLHeadingElement | null>(null)

  const [requestedMode, setMode] = useState('Changes')

  const [menuOpen, setMenuOpen] = useState(false)
  const [slug, setSlug] = useState(initialSlug ?? '')
  const publishMessage = 'This publishes the entire article, including any other unpublished edits.'

  const [expanded, setExpanded] = useState(false)
  const queue = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLDivElement>(null)
  const [cursor, setCursor] = useState(-1)

  const { entries, byBlock, summary, count, hasDocument, outline } = useMemo(
    () => documentReview(proposal, pendingProposals, blocks, currentContent, currentText),
    [proposal, pendingProposals, blocks, currentContent, currentText],
  )
  const ids = entries.map((e) => e.p.id)
  const pending = proposal.status === 'pending'
  const busy = applying || discarding || publishing
  const editable = canEdit && pending && !busy && !checking && !loadFailed
  const conflict = entries.some((e) => e.overlap)
  const blocked = conflict || entries.some((e) => e.issue)
  const mode = blocked && requestedMode === 'Proposed' ? 'Changes' : requestedMode
  const showOutline = outline.length > 1
  const canExpand = entries.length > 1 || showOutline
  const canAccept = editable && !blocked && entries.every((e) => !e.unchanged)
  const [activeId, setActive] = useState(proposal.id)
  const active = entries.find((e) => e.p.id === activeId) ?? entries[0]!
  const commonAuthor = entries.every(
    ({ p }) =>
      (p.agent_id || p.created_by) === (proposal.agent_id || proposal.created_by) &&
      p.flow?.id === proposal.flow?.id &&
      p.mcp_client_name === proposal.mcp_client_name &&
      p.created_at === proposal.created_at,
  )
  const switchTo = useRef<string | null>(null)
  const initial = useRef(true)
  function select(index: number) {
    const changes = editsIn(canvas.current)
    if (!changes?.length) return
    const position = (index + changes.length) % changes.length
    const target = changes[position]!
    setCursor(position)
    setActive(target.closest<HTMLElement>('[data-review-entry]')?.dataset.reviewEntry ?? proposal.id)
    focusEdit(target)
  }
  function jump(direction: number) {
    select(cursor < 0 ? (direction < 0 ? -1 : 0) : cursor + direction)
  }
  function goTo(entry: ReviewEntry) {
    setExpanded(false)
    setActive(entry.p.id)
    if (mode !== 'Changes') {
      switchTo.current = entry.p.id
      setCursor(entry.start)
      setMode('Changes')
    } else if (entry.size) select(entry.start)
    else scrollSection(entry.p.id)
  }
  function scrollSection(id: string) {
    const section = Array.from(
      canvas.current?.querySelectorAll<HTMLElement>('[data-review-entry]') ?? [],
    ).find((el) => el.dataset.reviewEntry === id)
    section?.scrollIntoView?.({ block: 'center', inline: 'nearest' })
  }
  useLayoutEffect(() => {
    if (checking || loadFailed) return
    if (initial.current) {
      initial.current = false
      titleRef.current?.focus({ preventScroll: true })
      const start = entries.find((e) => e.p.id === proposal.id)?.start ?? 0
      if (resume && resume.proposalId === proposal.id) {
        select(start + Math.min(resume.index, Math.max(0, active.size - 1)))
      } else {
        const target = editsIn(canvas.current)?.[start]
        const viewport = canvas.current?.getBoundingClientRect()
        const body = canvas.current?.querySelector('section')?.getBoundingClientRect()
        const bottom = viewport && body ? Math.min(viewport.bottom, body.bottom) : undefined
        if (
          target &&
          bottom !== undefined &&
          (start > 0 || target.getBoundingClientRect().top > bottom - 48)
        ) {
          select(start)
        }
      }
    } else if (switchTo.current) {
      const id = switchTo.current
      switchTo.current = null
      const entry = entries.find((e) => e.p.id === id)
      if (mode === 'Changes' && entry?.size)
        select(cursor >= entry.start && cursor < entry.start + entry.size ? cursor : entry.start)
      else scrollSection(id)
    }
  })
  useLayoutEffect(() => {
    const current = queue.current?.querySelector<HTMLElement>(
      showOutline ? 'nav > div:last-child [aria-current]' : '[aria-current]',
    )
    current?.scrollIntoView?.({ block: 'nearest' })
  }, [activeId, expanded, showOutline, cursor])
  function trackSection(event: React.UIEvent<HTMLElement>) {
    const area = event.currentTarget
    if (mode !== 'Changes' || !area.clientHeight || busy) return
    const bounds = area.getBoundingClientRect()
    const edits = editsIn(area)
    const current = edits?.[cursor]?.getBoundingClientRect()
    if (current && current.bottom > bounds.top + 76 && current.top < bounds.bottom) return
    const visible = Array.from(edits ?? []).findIndex((el) => {
      const rect = el.getBoundingClientRect()
      return rect.bottom > bounds.top + 76 && rect.top < bounds.bottom
    })
    if (visible < 0) return
    const id = edits?.[visible]?.closest<HTMLElement>('[data-review-entry]')?.dataset.reviewEntry
    if (id) setActive(id)
    setCursor(visible)
  }
  useEffect(() => {
    if (mode !== 'Changes' || menuOpen || busy) return
    function key(e: KeyboardEvent) {
      if (
        e.defaultPrevented ||
        e.metaKey ||
        e.ctrlKey ||
        e.altKey ||
        e.shiftKey ||
        e.repeat ||
        (e.target instanceof HTMLElement &&
          e.target.closest(
            'input,textarea,select,[contenteditable=true],[role=dialog],[role=menu],[role=listbox]',
          ))
      )
        return
      if (e.key === 'j' || e.key === 'k') {
        e.preventDefault()
        jump(e.key === 'j' ? 1 : -1)
      }
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  })
  function renderEntry(entry: ReviewEntry) {
    const { p, issue, overlap, structured, units, unchanged } = entry
    const fallback = !structured || !units.size
    const canDecide = editable && !issue && !overlap && !unchanged
    const warn =
      issue ||
      (overlap
        ? 'Competing edit. Reject the version you don’t want before accepting.'
        : entry.instruction
          ? 'Reviewer instructions may be saved as article text. Check the wording before accepting.'
          : '')
    const single = (action: string) => (action === 'accept' ? onApply([p.id]) : onDiscard([p.id]))
    const variants = entry.block ? byBlock.get(entry.block.id) : undefined
    const version =
      variants && variants.length > 1
        ? 'Version ' + (variants.indexOf(entry) + 1) + ' of ' + variants.length
        : entry.title
    return (
      <div key={p.id} data-review-entry={p.id} className="min-w-0 scroll-mt-14">
        {warn && mode !== 'Current' && (
          <div
            role="alert"
            className="mb-2 flex flex-wrap items-center gap-2 rounded border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs"
          >
            <div className="min-w-32 flex-1">
              <strong className="block">{version}</strong>
              {warn}
            </div>
            {pending && canEdit && (issue || overlap) && (
              <Button disabled={!editable} variant="outline" size="sm" onClick={() => single('reject')}>
                Reject this version
              </Button>
            )}
          </div>
        )}
        <div
          data-review-change={mode === 'Changes' && fallback && !unchanged ? '' : undefined}
          className="focus-visible:outline-ring"
        >
          <ReviewContent
            entry={entry}
            mode={mode}
            onDecision={
              canDecide && onDecision
                ? (d) => {
                    if (!d.before.length) single(d.action)
                    else
                      onDecision(d, {
                        proposalId: p.id,
                        index: Math.max(
                          0,
                          [...units.values()].findIndex((u) => u.before === d.before),
                        ),
                      })
                  }
                : undefined
            }
          />
          {mode === 'Changes' &&
            entries.length > 1 &&
            editable &&
            !issue &&
            !overlap &&
            (fallback || unchanged) && (
              <div className="mt-2 flex justify-end gap-2">
                <Button variant="ghost" size="sm" onClick={() => single('reject')}>
                  Reject
                </Button>
                {!unchanged && (
                  <Button variant="outline" size="sm" onClick={() => single('accept')}>
                    Accept
                  </Button>
                )}
              </div>
            )}
        </div>
      </div>
    )
  }
  function renderBlock(block: DocsBlock) {
    const items = byBlock.get(block.id) ?? []
    const live = asProposalBlockNode(block.content)
    const clean = live?.type ? (
      <ProposalComparison pair={{ right: live }} mode="Proposed" workspaceId={proposal.workspace_id} />
    ) : (
      <p>{block.content_text}</p>
    )
    if (mode === 'Current')
      return (
        <div key={block.id} data-review-entry={items[0]?.p.id}>
          {clean}
        </div>
      )
    if (!items.length) return mode === 'Source' ? null : <Fragment key={block.id}>{clean}</Fragment>
    return (
      <Fragment key={block.id}>
        {items.every((e) => e.p.scope === 'insert_after') && mode !== 'Source' && clean}
        {items.map((e) =>
          mode === 'Proposed' && e.p.scope === 'delete_block' ? (
            <span data-review-entry={e.p.id} key={e.p.id} />
          ) : (
            renderEntry(e)
          ),
        )}
      </Fragment>
    )
  }
  const whole = hasDocument || !blocks || !pending

  return (
    <div className="@container flex min-h-0 min-w-0 flex-1 flex-col bg-background">
      <div role="status" className="sr-only">
        Reviewing changes to {title}
      </div>
      <ProposalReviewBar
        role="group"
        aria-label="Review views"
        className="gap-0 overflow-x-auto px-1 py-2 @[350px]:px-1.5 @[400px]:gap-0.5 @[600px]:gap-1"
      >
        <QuickTooltip label="Back to document" side="bottom">
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Back to document"
            disabled={busy}
            onClick={onBack}
            className="w-7 rounded-lg text-quiet-text-secondary @[350px]:w-8 hover:bg-quiet-hover hover:text-quiet-text-primary"
          >
            <ArrowLeft02Icon aria-hidden />
          </Button>
        </QuickTooltip>
        <span aria-hidden className="mx-1 hidden h-5 w-px shrink-0 bg-border @[350px]:block" />
        {['Changes', 'Current', 'Proposed', 'Side by side', 'Source'].map((m) => (
          <Button
            size="sm"
            variant="ghost"
            key={m}
            title={m}
            aria-label={m}
            className={cn(
              'rounded-lg px-1 text-quiet-text-secondary hover:bg-quiet-hover hover:text-quiet-text-primary @[360px]:px-1.5 @[390px]:text-body @[600px]:gap-1.5 @[600px]:px-3',
              (m === 'Side by side' || m === 'Source') && 'min-w-7 @[350px]:min-w-8',
              m === mode &&
                'bg-quiet-row-selected font-semibold text-quiet-text-primary hover:bg-quiet-row-selected',
            )}
            aria-pressed={mode === m}
            disabled={m === 'Proposed' && blocked}
            onClick={() => {
              if (mode !== m) {
                switchTo.current = activeId
                setMode(m)
              }
            }}
          >
            {m === 'Side by side' || m === 'Source' ? (
              <>
                {m === 'Source' ? <SourceCodeIcon aria-hidden /> : <LayoutTwoColumnIcon aria-hidden />}
                <span className="hidden @[600px]:inline">{m}</span>
              </>
            ) : (
              m
            )}
          </Button>
        ))}
      </ProposalReviewBar>
      <div className="min-h-0 flex-1 [container-type:size]">
        <div ref={canvas} onScroll={trackSection} className="review-scroll">
          <div className={cn('review-body', mode !== 'Side by side' && 'max-w-[1160px]')}>
            <section onScroll={trackSection} className="@container min-h-0 min-w-0 flex-1">
              <div
                className={cn(
                  'space-y-3 pt-4 pb-8',
                  mode === 'Changes' && count > 0 && '[--review-toolbar-height:2.625rem]',
                )}
              >
                <h1 className="text-2xl font-semibold tracking-tight">
                  {title || proposalScopeLabel(proposal.scope)}
                </h1>
                {mode === 'Changes' && count > 0 && (
                  <div className="sticky top-0 z-10 flex min-h-10 items-center gap-1 border-y bg-background py-1 text-xs text-muted-foreground">
                    <span className="mr-auto hidden @[470px]:inline">{summary}</span>
                    <div
                      role="group"
                      aria-label="Article changes"
                      className="ml-auto flex items-center gap-1"
                    >
                      <span
                        aria-live="polite"
                        className={cn('pr-1 tabular-nums', cursor < 0 && '@[470px]:sr-only')}
                      >
                        {cursor >= 0 && count > 1
                          ? 'Change ' + (cursor + 1) + ' of ' + count
                          : count + ' ' + (count === 1 ? 'change' : 'changes')}
                      </span>
                      {count > 1 && (
                        <QuickTooltip label="Previous change" shortcut="K">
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
                      <QuickTooltip label={count === 1 ? 'Find change' : 'Next change'} shortcut="J">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="px-2 text-xs text-foreground"
                          onClick={() => jump(1)}
                        >
                          {count === 1 ? 'Find change' : 'Next change'}
                          <ArrowDown02Icon />
                        </Button>
                      </QuickTooltip>
                    </div>
                  </div>
                )}
                {(checking || loadFailed) && (
                  <div role="alert" className="text-sm">
                    {loadFailed ? (
                      <>
                        Could not verify the latest article.{' '}
                        <Button variant="ghost" size="sm" onClick={onRetry}>
                          Retry
                        </Button>
                      </>
                    ) : (
                      'Checking the latest article…'
                    )}
                  </div>
                )}
                {whole ? (
                  mode === 'Current' && hasDocument && pending && blocks?.length ? (
                    blocks.map(renderBlock)
                  ) : (
                    entries.map(renderEntry)
                  )
                ) : (
                  <>
                    {blocks.map(renderBlock)}
                    {mode !== 'Current' && entries.filter((e) => !e.block).map(renderEntry)}
                  </>
                )}
              </div>
            </section>
            <aside
              aria-label="Review changes"
              className="review-card flex shrink-0 flex-col overflow-hidden rounded-xl border bg-background shadow-sm"
            >
              <header
                className={cn(
                  'flex min-h-10 shrink-0 items-center gap-1 px-4 pt-2 pb-1',
                  !commonAuthor && 'border-b',
                )}
              >
                <h2
                  tabIndex={-1}
                  ref={titleRef}
                  className="mr-auto text-[15px] font-semibold tracking-tight outline-none"
                >
                  Review changes
                </h2>
                {canExpand && (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="px-1 text-xs @[710px]:hidden"
                    aria-expanded={expanded}
                    onClick={() => setExpanded(!expanded)}
                  >
                    {expanded ? 'Close' : 'All sections'}{' '}
                    <ArrowDown01Icon className={expanded ? 'rotate-180' : ''} />
                  </Button>
                )}
              </header>
              <div
                ref={queue}
                className="min-h-0 overflow-y-auto overscroll-contain [overflow-wrap:anywhere]"
              >
                {commonAuthor && (
                  <div className="border-b px-4 pb-3">
                    <ProposalByline
                      proposal={proposal}
                      authorNames={authorNames}
                      workspaceSlug={workspaceSlug}
                    />
                  </div>
                )}
                <nav aria-label="Changes by section" className="py-1">
                  {entries.map((entry, i) => {
                    const { p, kind, size, title } = entry
                    const selected = entry === active
                    const variants = entry.block ? byBlock.get(entry.block.id) : undefined
                    const version =
                      variants && variants.length > 1 ? 'Version ' + (variants.indexOf(entry) + 1) : null
                    const shared = entries[i - 1]?.section === entry.section
                    const label =
                      version ??
                      (shared
                        ? (kind === 'table' ? 'Table' : kind?.endsWith('List') ? 'List' : 'Edit') +
                          ' · ' +
                          (entry.start + 1)
                        : null)
                    return (
                      <div
                        key={p.id}
                        className={cn(
                          'border-l-2 border-transparent',
                          selected && 'border-foreground bg-muted/50',
                          !expanded && !selected && 'hidden @[710px]:block',
                        )}
                      >
                        <button
                          type="button"
                          disabled={busy}
                          aria-current={selected && !showOutline ? 'location' : undefined}
                          onClick={() => goTo(entry)}
                          className="block w-full px-4 py-3 text-left hover:bg-muted focus-visible:outline-ring"
                        >
                          <span className="flex items-center gap-2 text-sm font-semibold">
                            <span className="min-w-0 flex-1">{label ? title + ' · ' + label : title}</span>
                            <span className="text-xs font-medium tabular-nums text-muted-foreground">
                              {size}
                              <span className="sr-only"> {size === 1 ? 'change' : 'changes'}</span>
                            </span>
                          </span>
                          <span
                            className={cn(
                              'mt-1.5 block text-sm leading-relaxed',
                              !selected && 'text-muted-foreground',
                            )}
                          >
                            {p.summary}
                          </span>
                          {(entry.issue || entry.overlap || entry.unchanged) && (
                            <span className="mt-1 block text-xs font-medium text-amber-700 dark:text-amber-400">
                              {entry.issue
                                ? 'Out of date'
                                : entry.overlap
                                  ? 'Competing edit'
                                  : 'No difference'}
                            </span>
                          )}
                        </button>
                        {(!commonAuthor || !!p.sources?.length) && (
                          <div className="space-y-2 px-4 pb-3">
                            <Attribution
                              proposal={p}
                              authorNames={authorNames}
                              workspaceSlug={workspaceSlug}
                              canViewActivity={canViewActivity}
                              showAuthor={!commonAuthor}
                            />
                          </div>
                        )}
                      </div>
                    )
                  })}
                  {showOutline && (
                    <div className={cn('border-t py-2', !expanded && 'hidden @[710px]:block')}>
                      {outline.map((item) => (
                        <button
                          type="button"
                          key={item.start}
                          aria-current={
                            cursor >= item.start && cursor < item.start + item.size ? 'location' : undefined
                          }
                          className="flex w-full items-center gap-2 px-4 py-2 text-left text-sm hover:bg-muted aria-current:bg-muted aria-current:font-medium"
                          onClick={() => {
                            setExpanded(false)
                            if (mode === 'Changes') select(item.start)
                            else {
                              switchTo.current = proposal.id
                              setCursor(item.start)
                              setMode('Changes')
                            }
                          }}
                        >
                          <span className="flex-1">{item.title}</span>
                          <span className="text-xs tabular-nums text-muted-foreground">{item.size}</span>
                        </button>
                      ))}
                    </div>
                  )}
                </nav>
              </div>
              <footer className="shrink-0 border-t px-4 pt-3 pb-4">
                {publishing ? (
                  <p role="status" className="flex items-center gap-2 text-xs">
                    <Loading01Icon className="size-4 animate-spin" />
                    Publishing…
                  </p>
                ) : !pending || !canEdit ? (
                  <p className="text-xs text-muted-foreground">{pending ? 'Read only' : proposal.status}</p>
                ) : (
                  <>
                    <p className="mb-2 text-xs text-muted-foreground">
                      {blocked
                        ? 'Resolve the flagged changes before accepting all.'
                        : entries.some((e) => e.unchanged)
                          ? 'Reject unchanged suggestions before accepting all.'
                          : count + ' ' + (count === 1 ? 'change' : 'changes') + ' remaining in this article'}
                    </p>
                    <div className="flex items-center justify-between gap-2">
                      <QuickTooltip label="Reject all remaining changes in this article.">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="px-2 text-xs"
                          disabled={busy || checking || loadFailed}
                          onClick={() => onDiscard(ids)}
                        >
                          {discarding && <Loading01Icon className="animate-spin" />}Reject all
                        </Button>
                      </QuickTooltip>
                      <div className="inline-flex items-center">
                        <QuickTooltip label="Accept all remaining changes in this article without publishing.">
                          <Button
                            size="sm"
                            className={cn('px-4 text-xs', onAcceptPublish && 'rounded-r-none pr-3')}
                            disabled={!canAccept}
                            onClick={() => onApply(ids)}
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
                            <DropdownMenuContent align="end" className="w-60">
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
                                onSelect={() =>
                                  onAcceptPublish(ids, initialSlug === undefined ? undefined : slug)
                                }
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
                  </>
                )}
              </footer>
            </aside>
          </div>
        </div>
      </div>
    </div>
  )
}
