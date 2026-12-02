import { useId, useState, type FormEvent } from 'react'

import { QuietPageHeader, QuietUnderlineInput } from '@/components/design-system/quiet'
import { Label } from '@/components/ui/label'

import { AdminAction, AuditTable } from '../components/AdminParts'
import { errorMessage } from '../lib/format'
import { useAdminAuditEvents } from '../hooks/useAdmin'
import type { AdminAuditFilter } from '../lib/adminApi'

const fields: Array<{ key: keyof AdminAuditFilter; label: string; placeholder: string }> = [
  { key: 'action', label: 'Action', placeholder: 'user.email.change' },
  { key: 'target_type', label: 'Target type', placeholder: 'user' },
  { key: 'target_id', label: 'Target id', placeholder: 'id' },
  { key: 'actor_id', label: 'Operator id', placeholder: 'user id' },
]

export function AuditPage() {
  const id = useId()
  const [draft, setDraft] = useState<AdminAuditFilter>({})
  const [filter, setFilter] = useState<AdminAuditFilter>({})
  const list = useAdminAuditEvents(filter)

  const apply = (event: FormEvent) => {
    event.preventDefault()
    setFilter(Object.fromEntries(Object.entries(draft).map(([key, value]) => [key, value?.trim() || undefined])))
  }

  return (
    <div className="space-y-5">
      <QuietPageHeader title="Audit log" />
      <form onSubmit={apply} className="grid gap-4 sm:grid-cols-4" aria-label="Filter audit log">
        {fields.map((field) => (
          <div key={field.key} className="space-y-1">
            <Label htmlFor={`${id}-${field.key}`} className="text-[12.5px] text-quiet-text-secondary">
              {field.label}
            </Label>
            <QuietUnderlineInput
              id={`${id}-${field.key}`}
              placeholder={field.placeholder}
              value={draft[field.key] ?? ''}
              onChange={(event) => setDraft({ ...draft, [field.key]: event.target.value })}
            />
          </div>
        ))}
        <div className="sm:col-span-4">
          <AdminAction type="submit">Apply filters</AdminAction>
        </div>
      </form>
      {list.error ? (
        <p role="alert" className="text-sm text-quiet-accent">
          {errorMessage(list.error)}
        </p>
      ) : list.isLoading ? (
        <p className="text-sm text-quiet-muted">Loading…</p>
      ) : (
        <>
          <AuditTable events={list.rows} />
          {list.hasNextPage ? (
            <AdminAction onClick={() => void list.fetchNextPage()} disabled={list.isFetchingNextPage}>
              {list.isFetchingNextPage ? 'Loading…' : 'Load more'}
            </AdminAction>
          ) : null}
        </>
      )}
    </div>
  )
}
