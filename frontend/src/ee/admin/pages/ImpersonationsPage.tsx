import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { QuietEmptyState, QuietPageHeader } from '@/components/design-system/quiet'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

import { AdminActionDialog } from '../components/AdminActionDialog'
import { AdminAction, AdminLink, FilterTabs } from '../components/AdminParts'
import { adminKeys, useAdminCan, useAdminImpersonations } from '../hooks/useAdmin'
import { adminApi, type ImpersonationSessionRow } from '../lib/adminApi'
import { errorMessage, formatDateTime } from '../lib/format'

const shortId = (id: string) => <span className="font-mono text-[12px]">{id.slice(0, 8)}</span>

function isActive(row: ImpersonationSessionRow): boolean {
  return !row.ended_at && Date.parse(row.expires_at) > Date.now()
}

export function ImpersonationsPage() {
  const queryClient = useQueryClient()
  const can = useAdminCan()
  const [filter, setFilter] = useState<'all' | 'active'>('active')
  const list = useAdminImpersonations(filter === 'active')
  const [ending, setEnding] = useState<ImpersonationSessionRow | null>(null)

  return (
    <div className="space-y-5">
      <QuietPageHeader title="View-as sessions" />
      <FilterTabs
        label="Sessions"
        value={filter}
        options={[
          ['active', 'Active only'],
          ['all', 'All'],
        ]}
        onChange={setFilter}
      />
      {list.error ? (
        <p role="alert" className="text-sm text-quiet-accent">
          {errorMessage(list.error)}
        </p>
      ) : list.isLoading ? (
        <p className="text-sm text-quiet-muted">Loading…</p>
      ) : list.rows.length === 0 ? (
        <QuietEmptyState title="No sessions" description="No view-as sessions match this filter." />
      ) : (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Operator</TableHead>
                <TableHead>User</TableHead>
                <TableHead>Reason</TableHead>
                <TableHead>Started</TableHead>
                <TableHead>Expires</TableHead>
                <TableHead>Ended</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.rows.map((row) => (
                <TableRow key={row.id} className="align-top">
                  <TableCell>
                    <AdminLink to={`/users/${row.actor_user_id}`}>{row.actor_email || shortId(row.actor_user_id)}</AdminLink>
                  </TableCell>
                  <TableCell>
                    <AdminLink to={`/users/${row.target_user_id}`}>{row.target_email || shortId(row.target_user_id)}</AdminLink>
                  </TableCell>
                  <TableCell className="max-w-[260px] whitespace-normal break-words">{row.reason}</TableCell>
                  <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(row.created_at)}</TableCell>
                  <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(row.expires_at)}</TableCell>
                  <TableCell className="text-quiet-text-secondary">
                    {row.ended_at ? `${formatDateTime(row.ended_at)} · ${row.ended_by ?? ''}` : isActive(row) ? 'Active' : 'Expired'}
                  </TableCell>
                  <TableCell>
                    {isActive(row) && can('admin.impersonate') ? (
                      <AdminAction onClick={() => setEnding(row)}>End</AdminAction>
                    ) : null}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {list.hasNextPage ? (
            <AdminAction onClick={() => void list.fetchNextPage()} disabled={list.isFetchingNextPage}>
              {list.isFetchingNextPage ? 'Loading…' : 'Load more'}
            </AdminAction>
          ) : null}
        </>
      )}
      <AdminActionDialog<void>
        open={ending !== null}
        onOpenChange={(open) => !open && setEnding(null)}
        title="End view-as session"
        description="The view-as tab stops working within 5 minutes."
        confirmLabel="End session"
        reasonOptional
        onSubmit={(reason) => adminApi.endImpersonation(ending?.id ?? '', reason)}
        onSuccess={() => {
          void queryClient.invalidateQueries({ queryKey: [...adminKeys.all, 'impersonations'] })
          void queryClient.invalidateQueries({ queryKey: [...adminKeys.all, 'audit'] })
          toast.success('Session ended')
        }}
      />
    </div>
  )
}
