import { useState, type ComponentProps, type FormEvent, type ReactNode } from 'react'
import { useRouter } from '@tanstack/react-router'

import { QuietEmptyState, QuietPageHeader, QuietSearchInput } from '@/components/design-system/quiet'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { isPlainLeftClick } from '@/lib/utils'

import type { AdminAuditEvent } from '../lib/adminApi'
import { errorMessage, formatDateTime } from '../lib/format'

/** AdminAction is a visible outlined button for console actions. */
export function AdminAction(props: ComponentProps<typeof Button>) {
  return <Button variant="outline" size="sm" {...props} />
}

/** A searchable admin list: header, search box, results and "Load more". */
export function AdminListPage({
  title,
  searchPlaceholder,
  onSearch,
  isLoading,
  error,
  isEmpty,
  hasMore,
  isLoadingMore,
  onLoadMore,
  toolbar,
  children,
}: {
  title: string
  /** Filters shown next to the search box. */
  toolbar?: ReactNode
  searchPlaceholder: string
  onSearch: (query: string) => void
  isLoading: boolean
  error: unknown
  isEmpty: boolean
  hasMore: boolean
  isLoadingMore: boolean
  onLoadMore: () => void
  children: ReactNode
}) {
  const [draft, setDraft] = useState('')
  const submit = (event: FormEvent) => {
    event.preventDefault()
    onSearch(draft.trim())
  }
  return (
    <div className="space-y-5">
      <QuietPageHeader title={title} />
      <div className="flex flex-wrap items-center gap-4">
        <form onSubmit={submit} role="search" className="w-full max-w-md">
          <QuietSearchInput
            aria-label={searchPlaceholder}
            placeholder={searchPlaceholder}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
          />
        </form>
        {toolbar}
      </div>
      {error ? (
        <p role="alert" className="text-sm text-quiet-accent">
          {errorMessage(error)}
        </p>
      ) : isLoading ? (
        <p className="text-sm text-quiet-muted">Loading…</p>
      ) : isEmpty ? (
        <QuietEmptyState title="Nothing found" description="No records match this search." />
      ) : (
        <>
          {children}
          {hasMore ? (
            <AdminAction onClick={onLoadMore} disabled={isLoadingMore}>
              {isLoadingMore ? 'Loading…' : 'Load more'}
            </AdminAction>
          ) : null}
        </>
      )}
    </div>
  )
}

/** Label/value facts on detail pages. */
export function Facts({ items }: { items: Array<[string, ReactNode]> }) {
  return (
    <dl className="divide-y divide-quiet-divider-light border-y border-quiet-divider-light">
      {items.map(([label, value]) => (
        <div key={label} className="grid grid-cols-[160px_minmax(0,1fr)] gap-3 py-2 text-sm">
          <dt className="text-quiet-text-secondary">{label}</dt>
          <dd className="min-w-0 break-words text-quiet-text-primary">{value === '' || value == null ? <span className="text-quiet-muted">None</span> : value}</dd>
        </div>
      ))}
    </dl>
  )
}

export function SectionTitle({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="mb-2 mt-8 flex min-h-8 items-center gap-2">
      <h2 className="text-[12px] font-semibold uppercase tracking-[0.06em] text-quiet-muted">{children}</h2>
      {action ? <div className="ml-auto">{action}</div> : null}
    </div>
  )
}

export function AuditTable({ events, showTarget = true }: { events: AdminAuditEvent[]; showTarget?: boolean }) {
  if (events.length === 0) {
    return <p className="text-sm text-quiet-muted">No admin changes yet.</p>
  }
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>When</TableHead>
          <TableHead>Action</TableHead>
          {showTarget ? <TableHead>Target</TableHead> : null}
          <TableHead>Operator</TableHead>
          <TableHead>Reason</TableHead>
          <TableHead>Changes</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {events.map((event) => (
          <TableRow key={event.id} className="align-top">
            <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(event.created_at)}</TableCell>
            <TableCell className="font-medium">{event.action}</TableCell>
            {showTarget ? (
              <TableCell className="text-quiet-text-secondary">
                {event.target_type} <span className="font-mono text-[11.5px]">{event.target_id}</span>
              </TableCell>
            ) : null}
            <TableCell className="text-quiet-text-secondary">{event.actor_email}</TableCell>
            <TableCell className="max-w-[240px] whitespace-normal break-words">{event.reason}</TableCell>
            <TableCell className="max-w-[320px]">
              <code className="block whitespace-pre-wrap break-all font-mono text-[11.5px] text-quiet-text-tertiary">
                {JSON.stringify(event.changes)}
              </code>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

/**
 * A same-tab link inside the admin app. Plain paths keep the admin router
 * independent of the main app's registered route types.
 */
export function AdminLink({ to, className, children }: { to: string; className?: string; children: ReactNode }) {
  const router = useRouter()
  return (
    <a
      href={to}
      className={className ?? 'text-quiet-text-primary underline-offset-2 hover:underline'}
      onClick={(event) => {
        if (!isPlainLeftClick(event)) return
        event.preventDefault()
        router.history.push(to)
      }}
    >
      {children}
    </a>
  )
}

/** Plain-text filter tabs: the active one is bold, the rest are quiet. */
export function FilterTabs<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: T
  options: Array<[T, string]>
  onChange: (value: T) => void
}) {
  return (
    <div role="group" aria-label={label} className="flex items-center gap-3 text-[12.5px]">
      {options.map(([option, text]) => (
        <button
          key={option}
          type="button"
          aria-pressed={value === option}
          onClick={() => onChange(option)}
          className={value === option ? 'font-semibold text-quiet-text-primary' : 'text-quiet-text-tertiary hover:text-quiet-text-primary'}
        >
          {text}
        </button>
      ))}
    </div>
  )
}
