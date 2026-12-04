import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { QuietEmptyState, QuietPageHeader } from '@/components/design-system/quiet'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

import { AdminActionDialog } from '../components/AdminActionDialog'
import { AdminAction, AdminLink, Facts, FilterTabs, SectionTitle } from '../components/AdminParts'
import { adminKeys, isUnavailable, useAdminCan, useAdminDemo, useAdminDemos } from '../hooks/useAdmin'
import { adminApi, type AdminDemo } from '../lib/adminApi'
import { errorMessage, formatDateTime } from '../lib/format'

type DemoStatus = '' | 'queued' | 'building' | 'ready' | 'ready_with_issues' | 'failed'

export function DemosPage() {
  const [status, setStatus] = useState<DemoStatus>('')
  const list = useAdminDemos(status)
  const unavailable = isUnavailable(list.error, 'demos_unavailable')
  return (
    <div className="space-y-5">
      <QuietPageHeader title="Demos" />
      <FilterTabs
        label="Demo status"
        value={status}
        options={[
          ['', 'All'],
          ['queued', 'Queued'],
          ['building', 'Building'],
          ['ready', 'Ready'],
          ['ready_with_issues', 'Ready with issues'],
          ['failed', 'Failed'],
        ]}
        onChange={setStatus}
      />
      {unavailable ? (
        <QuietEmptyState title="Demo provisioning is off" description="This server doesn't build demo workspaces." />
      ) : list.error ? (
        <p role="alert" className="text-sm text-quiet-accent">
          {errorMessage(list.error)}
        </p>
      ) : list.isLoading ? (
        <p className="text-sm text-quiet-muted">Loading…</p>
      ) : list.rows.length === 0 ? (
        <QuietEmptyState title="No demos" description="No demos match this filter." />
      ) : (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Company</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>Step</TableHead>
                <TableHead>Created</TableHead>
                <TableHead>Finished</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.rows.map((demo) => (
                <TableRow key={demo.id}>
                  <TableCell className="font-medium">
                    <AdminLink to={`/demos/${demo.id}`}>{demo.company_name}</AdminLink>
                    {demo.domain ? <span className="ml-2 text-[12px] text-quiet-muted">{demo.domain}</span> : null}
                  </TableCell>
                  <TableCell className={demo.status === 'failed' ? 'text-quiet-accent' : undefined}>{demo.status}</TableCell>
                  <TableCell>{demo.step}</TableCell>
                  <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(demo.created_at)}</TableCell>
                  <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(demo.completed_at)}</TableCell>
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
    </div>
  )
}

export function DemoDetailPage({ demoId }: { demoId: string }) {
  const queryClient = useQueryClient()
  const can = useAdminCan()
  const { data: demo, isLoading, error } = useAdminDemo(demoId)
  const [refreshing, setRefreshing] = useState(false)
  if (isLoading) return <p className="text-sm text-quiet-muted">Loading…</p>
  if (error || !demo) return <p role="alert" className="text-sm text-quiet-accent">{error ? errorMessage(error) : 'Demo not found.'}</p>
  const finished = demo.status === 'ready' || demo.status === 'ready_with_issues'
  return (
    <div>
      <QuietPageHeader
        navigation={<AdminLink to="/demos" className="text-[12.5px] text-quiet-text-tertiary hover:text-quiet-text-primary">← Demos</AdminLink>}
        title={demo.company_name}
        description={demo.domain}
        actions={can('admin.demos.write') && finished ? <AdminAction onClick={() => setRefreshing(true)}>Refresh</AdminAction> : null}
      />
      <SectionTitle>Details</SectionTitle>
      <Facts
        items={[
          ['Status', demo.status],
          ['Step', demo.step],
          ['Error', demo.error],
          [
            'Demo',
            demo.demo_url ? (
              <a href={demo.demo_url} target="_blank" rel="noopener noreferrer" className="underline-offset-2 hover:underline">
                {demo.demo_url}
              </a>
            ) : null,
          ],
          ['Help center', demo.help_center_url],
          ['Workspace', demo.workspace_id ? <AdminLink to={`/workspaces/${demo.workspace_id}`}>{demo.workspace_id}</AdminLink> : null],
          ['Home workspace', <AdminLink to={`/workspaces/${demo.home_workspace_id}`}>{demo.home_workspace_id}</AdminLink>],
          ['Created', formatDateTime(demo.created_at)],
          ['Finished', formatDateTime(demo.completed_at)],
        ]}
      />
      <SectionTitle>Report</SectionTitle>
      <pre className="max-h-[480px] overflow-auto whitespace-pre-wrap break-all border-y border-quiet-divider-light py-3 font-mono text-[11.5px] text-quiet-text-secondary">
        {JSON.stringify(demo.report, null, 2)}
      </pre>
      <AdminActionDialog<AdminDemo>
        open={refreshing}
        onOpenChange={setRefreshing}
        title="Refresh demo"
        description="Runs the demo again from its website step: relinks the website, reindexes and asks the check questions again. The help center isn't imported again."
        confirmLabel="Refresh"
        onSubmit={(reason) => adminApi.refreshDemo(demo.id, reason)}
        onSuccess={(updated) => {
          queryClient.setQueryData(adminKeys.demo(demoId), updated)
          void queryClient.invalidateQueries({ queryKey: [...adminKeys.all, 'demos'] })
          toast.success('Demo refresh queued')
        }}
      />
    </div>
  )
}
