import { useId, useLayoutEffect, useRef, useState } from 'react'
import { QuietTextAction } from '@/components/design-system/quiet'
import { ArrowDown01Icon } from '@/lib/icons'
import { cn } from '@/lib/utils'
import type { ReviewEntry } from './documentReview'
import { ProposalByline, type ProposalOrigin } from './ProposalByline'
import { proposalSourceHref, pullRequestNumber } from './proposalSources'

type Props = Omit<ProposalOrigin, 'proposal'> & {
  entry: ReviewEntry
  label: string | null
  current: boolean
  disabled?: boolean
  onSelect: () => void
  showOrigin: boolean
  showTime: boolean
  canViewActivity: boolean
}

export function ProposalReviewItem({
  entry,
  label,
  current,
  disabled,
  onSelect,
  showOrigin,
  showTime,
  authorNames,
  workspaceSlug,
  canViewActivity,
}: Props) {
  const { p, size, title } = entry
  const id = useId()
  const summary = useRef<HTMLSpanElement>(null)
  const [open, setOpen] = useState(false)
  const [clipped, setClipped] = useState(false)
  useLayoutEffect(() => {
    const node = summary.current
    if (!node || open) return
    const measure = () => setClipped(node.scrollHeight > node.clientHeight + 1)
    measure()
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    observer?.observe(node)
    return () => observer?.disconnect()
  }, [open, p.summary])

  const sources = (p.sources ?? [])
    .filter((s) => !(s.type === 'document' && s.id?.trim() === p.document_id))
    .map((s) => ({ ...s, href: proposalSourceHref(s, workspaceSlug, canViewActivity) }))
    .filter((s) => s.href || s.label?.trim())
  const expandable = clipped || sources.length > 1 || (sources.length === 1 && !sources[0]?.href)
  const flag = entry.issue
    ? 'Out of date'
    : entry.overlap
      ? 'Competing edit'
      : entry.unchanged
        ? 'No difference'
        : ''
  const disclosure = expandable ? (
    <QuietTextAction
      type="button"
      className="min-h-6 shrink-0 gap-1 hover:underline focus-visible:underline"
      aria-expanded={open}
      aria-controls={[clipped && id, sources.length > 0 && id + '-sources'].filter(Boolean).join(' ')}
      onClick={() => setOpen(!open)}
    >
      {clipped || sources.length < 2 ? 'Details' : sources.length + ' sources'}
      <span className="sr-only">
        {' '}
        for {title} {label}
      </span>
      <ArrowDown01Icon aria-hidden className={cn('size-3', open && 'rotate-180')} />
    </QuietTextAction>
  ) : undefined
  return (
    <>
      <button
        type="button"
        disabled={disabled}
        aria-current={current ? 'location' : undefined}
        aria-labelledby={flag ? `${id}-title ${id}-flag` : id + '-title'}
        aria-describedby={p.summary ? id : undefined}
        onClick={onSelect}
        className="block w-full px-4 pt-3 pb-1 text-left hover:bg-quiet-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-quiet-field"
      >
        <span
          id={id + '-title'}
          className="flex items-baseline gap-2 text-[13.5px] font-semibold leading-5 tracking-[-0.008em]"
        >
          <span className="min-w-0 flex-1">
            {title}
            {label && (
              <span className="ml-2 inline-block text-xs font-medium text-quiet-text-secondary">
                {' '}
                {label}
              </span>
            )}
          </span>
          <span className="text-xs font-medium tabular-nums text-quiet-text-secondary">
            {size}
            <span className="sr-only"> {size === 1 ? 'change' : 'changes'}</span>
          </span>
        </span>
        {p.summary && (
          <span
            id={id}
            ref={summary}
            className={cn(
              'mt-1 text-sm leading-5',
              open ? 'block' : 'line-clamp-3',
              !current && 'text-quiet-text-secondary',
            )}
          >
            {p.summary}
          </span>
        )}
        {flag && (
          <span id={id + '-flag'} className="mt-1 block text-xs font-medium text-quiet-accent">
            {flag}
          </span>
        )}
      </button>
      <div className="space-y-1 px-4 pb-3">
        {(showOrigin || showTime || disclosure) && (
          <ProposalByline
            proposal={p}
            authorNames={authorNames}
            workspaceSlug={workspaceSlug}
            showOrigin={showOrigin}
            showTime={showTime && (!showOrigin || !disclosure || open)}
          >
            {disclosure}
          </ProposalByline>
        )}
        {sources.length > 0 && (
          <div
            id={id + '-sources'}
            hidden={expandable && !open}
            className="flex flex-col items-start gap-1 text-quiet-text-secondary"
          >
            {sources.map(({ href, ...s }, i) => {
              const pr = href && pullRequestNumber(href)
              return href ? (
                <a
                  key={i}
                  href={href}
                  target="_blank"
                  rel="noreferrer"
                  className="text-xs font-medium text-quiet-text-secondary underline decoration-current/40 underline-offset-[3px] hover:text-quiet-accent focus-visible:outline-2 focus-visible:outline-quiet-field"
                >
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
      </div>
    </>
  )
}
