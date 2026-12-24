import { ProposalReviewItem } from './ProposalReviewItem'
import { ProposalByline } from '@/components/docs/proposals/ProposalByline'
import { Fragment, useLayoutEffect, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowLeft02Icon,
  LayoutTwoColumnIcon,
  SourceCodeIcon,
  Loading01Icon,
  ArrowUp02Icon,
  ArrowDown01Icon,
  ArrowDown02Icon,
} from '@/lib/icons'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import {
  QuietIconAction,
  QuietMetaLine,
  QuietPrimaryAction,
  QuietTextAction,
  QuietUnderlineInput,
} from '@/components/design-system/quiet'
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
  // The flow is the origin of an automated edit, even when it delegates
  // different sections to different agents. Keep separate dates per run.
  const commonOrigin = entries.every(({ p }) =>
    proposal.flow
      ? p.flow?.id === proposal.flow.id
      : !p.flow &&
        (p.agent_id || p.created_by) === (proposal.agent_id || proposal.created_by) &&
        p.mcp_client_name === proposal.mcp_client_name,
  )
  const commonTime = commonOrigin && entries.every(({ p }) => p.created_at === proposal.created_at)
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
            className="mb-2 flex flex-wrap items-center gap-2 border-y border-quiet-divider-strong py-2 text-sm text-quiet-accent"
          >
            <div className="min-w-32 flex-1">
              <strong className="block">{version}</strong>
              {warn}
            </div>
            {pending && canEdit && (issue || overlap) && (
              <QuietTextAction
                disabled={!editable}
                className="min-h-8 underline"
                onClick={() => single('reject')}
              >
                Reject this version
              </QuietTextAction>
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
              <div className="mt-2 flex justify-end gap-4">
                <QuietTextAction
                  className="min-h-8 hover:underline focus-visible:underline"
                  onClick={() => single('reject')}
                >
                  Reject
                </QuietTextAction>
                {!unchanged && (
                  <QuietTextAction
                    className="min-h-8 font-medium text-quiet-text-primary hover:underline focus-visible:underline"
                    onClick={() => single('accept')}
                  >
                    Accept
                  </QuietTextAction>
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
                  <div className="sticky top-0 z-10 flex min-h-10 items-center gap-1 border-y bg-background py-1 text-xs text-quiet-text-secondary">
                    <QuietMetaLine
                      items={summary}
                      className="mr-auto hidden text-xs text-quiet-text-secondary @[470px]:inline-flex"
                    />
                    <div
                      role="group"
                      aria-label="Article changes"
                      className="ml-auto flex shrink-0 items-center gap-1"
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
                          <QuietIconAction aria-label="Previous change" onClick={() => jump(-1)}>
                            <ArrowUp02Icon />
                          </QuietIconAction>
                        </QuickTooltip>
                      )}
                      <QuickTooltip label={count === 1 ? 'Find change' : 'Next change'} shortcut="J">
                        <QuietTextAction
                          className="min-h-8 px-2 focus-visible:underline"
                          onClick={() => jump(1)}
                        >
                          {count === 1 ? 'Find change' : 'Next change'}
                          <ArrowDown02Icon />
                        </QuietTextAction>
                      </QuickTooltip>
                    </div>
                  </div>
                )}
                {(checking || loadFailed) && (
                  <div role="alert" className="text-sm">
                    {loadFailed ? (
                      <>
                        Could not verify the latest article.{' '}
                        <QuietTextAction onClick={onRetry} className="underline">
                          Retry
                        </QuietTextAction>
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
              className="review-card flex shrink-0 flex-col overflow-hidden rounded-xl border border-quiet-divider-strong bg-card text-quiet-text-primary"
            >
              <header
                className={cn(
                  'flex min-h-10 shrink-0 flex-wrap items-center gap-x-2 px-4 py-2',
                  !commonOrigin && 'border-b border-quiet-divider-strong',
                )}
              >
                <h2
                  tabIndex={-1}
                  ref={titleRef}
                  className="mr-auto text-article font-semibold tracking-tight outline-none"
                >
                  Review changes
                </h2>
                {entries.length > 1 && count > 0 && (
                  <span className="shrink-0 text-xs tabular-nums text-quiet-text-secondary">
                    {count} total
                  </span>
                )}
                {canExpand && (
                  <QuietTextAction
                    className="min-h-8 px-1 focus-visible:underline @[710px]:hidden"
                    aria-expanded={expanded}
                    onClick={() => setExpanded(!expanded)}
                  >
                    {expanded ? 'Close' : 'All sections'}{' '}
                    <ArrowDown01Icon className={expanded ? 'rotate-180' : ''} />
                  </QuietTextAction>
                )}
              </header>
              <div
                ref={queue}
                className="min-h-0 overflow-y-auto overscroll-contain [overflow-wrap:anywhere]"
              >
                {commonOrigin && (
                  <div className="border-b border-quiet-divider-strong px-4 pb-3">
                    <ProposalByline
                      proposal={proposal}
                      showTime={commonTime}
                      authorNames={authorNames}
                      workspaceSlug={workspaceSlug}
                    />
                  </div>
                )}
                <nav aria-label="Changes by section" className="divide-y divide-quiet-divider-light">
                  {entries.map((entry, i) => {
                    const { p, kind } = entry
                    const selected = entry === active
                    const variants = entry.block ? byBlock.get(entry.block.id) : undefined
                    const version =
                      variants && variants.length > 1 ? 'Version ' + (variants.indexOf(entry) + 1) : null
                    const shared = entries[i - 1]?.section === entry.section
                    const label =
                      version ??
                      (shared
                        ? (kind === 'table' ? 'Table' : kind?.endsWith('List') ? 'List' : 'Edit') +
                          ' ' +
                          (entry.start + 1)
                        : null)
                    return (
                      <div
                        key={p.id}
                        className={cn(
                          'relative',
                          selected &&
                            !showOutline &&
                            'bg-quiet-row-selected before:absolute before:inset-y-0 before:left-0 before:w-[3px] before:bg-quiet-text-primary',
                          !expanded && !selected && 'hidden @[710px]:block',
                        )}
                      >
                        <ProposalReviewItem
                          entry={entry}
                          label={label}
                          current={selected && !showOutline}
                          disabled={busy}
                          onSelect={() => goTo(entry)}
                          showOrigin={!commonOrigin}
                          showTime={!commonTime}
                          authorNames={authorNames}
                          workspaceSlug={workspaceSlug}
                          canViewActivity={canViewActivity}
                        />
                      </div>
                    )
                  })}
                  {showOutline && (
                    <div className={cn('py-2', !expanded && 'hidden @[710px]:block')}>
                      {outline.map((item) => (
                        <button
                          type="button"
                          key={item.start}
                          aria-current={
                            cursor >= item.start && cursor < item.start + item.size ? 'location' : undefined
                          }
                          className="flex w-full items-center gap-2 px-4 py-2 text-left text-sm hover:bg-quiet-row-hover focus-visible:bg-quiet-hover aria-current:bg-quiet-row-selected"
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
                          <span className="text-xs tabular-nums text-quiet-text-secondary">{item.size}</span>
                        </button>
                      ))}
                    </div>
                  )}
                </nav>
              </div>
              <footer className="shrink-0 border-t border-quiet-divider-strong px-4 pt-3 pb-4">
                {publishing ? (
                  <p role="status" className="flex items-center gap-2 text-xs">
                    <Loading01Icon className="size-4 animate-spin" />
                    Publishing…
                  </p>
                ) : !pending || !canEdit ? (
                  <p className="text-xs text-quiet-text-secondary">
                    {pending ? 'Read only' : proposal.status}
                  </p>
                ) : (
                  <>
                    {(blocked || entries.some((e) => e.unchanged)) && (
                      <p className="mb-2 text-xs text-quiet-text-secondary">
                        {blocked
                          ? 'Resolve the flagged changes before accepting all.'
                          : 'Reject unchanged suggestions before accepting all.'}
                      </p>
                    )}
                    <div className="flex items-center justify-between gap-2">
                      <QuickTooltip label="Reject all remaining changes in this article.">
                        <QuietTextAction
                          className="relative min-h-8 hover:underline focus-visible:underline"
                          aria-label={discarding ? 'Rejecting all' : undefined}
                          aria-busy={discarding}
                          disabled={busy || checking || loadFailed}
                          onClick={() => onDiscard(ids)}
                        >
                          {discarding && <Loading01Icon className="absolute animate-spin" />}
                          <span className={cn(discarding && 'invisible')}>Reject all</span>
                        </QuietTextAction>
                      </QuickTooltip>
                      <div className="inline-flex items-center">
                        <QuickTooltip label="Accept all remaining changes in this article without publishing.">
                          <QuietPrimaryAction
                            aria-label={applying ? 'Accepting all' : undefined}
                            aria-busy={applying}
                            className={cn('relative', onAcceptPublish && 'rounded-r-none')}
                            disabled={!canAccept}
                            onClick={() => onApply(ids)}
                          >
                            {applying && <Loading01Icon className="absolute animate-spin" />}
                            <span className={cn(applying && 'invisible')}>Accept all</span>
                          </QuietPrimaryAction>
                        </QuickTooltip>
                        {onAcceptPublish && (
                          <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
                            <DropdownMenuTrigger asChild>
                              <QuietPrimaryAction
                                size="icon-sm"
                                className="rounded-l-none border-l border-quiet-action-ink/30"
                                aria-label="More acceptance options"
                                disabled={!canAccept}
                              >
                                <ArrowDown01Icon />
                              </QuietPrimaryAction>
                            </DropdownMenuTrigger>
                            <DropdownMenuContent align="end" className="w-60">
                              {initialSlug !== undefined && (
                                <label className="block p-2 text-xs">
                                  Public article URL
                                  <QuietUnderlineInput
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
                                <span className="text-xs text-quiet-text-secondary">{publishMessage}</span>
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
