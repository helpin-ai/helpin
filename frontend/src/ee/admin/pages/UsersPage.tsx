import { useState } from 'react'

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

import { AdminLink, AdminListPage, FilterTabs } from '../components/AdminParts'
import { formatDateTime, yesNo } from '../lib/format'
import { useAdminUsers } from '../hooks/useAdmin'

export function UsersPage() {
  const [query, setQuery] = useState('')
  const [status, setStatus] = useState<'' | 'suspended'>('')
  const list = useAdminUsers(query, status)
  return (
    <AdminListPage
      title="Users"
      searchPlaceholder="Search by email, name or id"
      onSearch={setQuery}
      isLoading={list.isLoading}
      error={list.error}
      isEmpty={list.rows.length === 0}
      hasMore={Boolean(list.hasNextPage)}
      isLoadingMore={list.isFetchingNextPage}
      onLoadMore={() => void list.fetchNextPage()}
      toolbar={
        <FilterTabs
          label="Account status"
          value={status}
          options={[
            ['', 'All'],
            ['suspended', 'Suspended'],
          ]}
          onChange={setStatus}
        />
      }
    >
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Email</TableHead>
            <TableHead>Name</TableHead>
            <TableHead>Verified</TableHead>
            <TableHead>2FA</TableHead>
            <TableHead>Platform admin</TableHead>
            <TableHead>Suspended</TableHead>
            <TableHead>Created</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {list.rows.map((user) => (
            <TableRow key={user.id}>
              <TableCell className="font-medium">
                <AdminLink to={`/users/${user.id}`}>{user.email}</AdminLink>
              </TableCell>
              <TableCell>{user.full_name}</TableCell>
              <TableCell>{yesNo(Boolean(user.email_verified_at))}</TableCell>
              <TableCell>{yesNo(user.two_factor_enabled)}</TableCell>
              <TableCell>{yesNo(user.is_platform_admin)}</TableCell>
              <TableCell className={user.suspended_at ? 'text-quiet-accent' : undefined}>
                {user.suspended_at ? formatDateTime(user.suspended_at) : 'No'}
              </TableCell>
              <TableCell className="text-quiet-text-secondary">{formatDateTime(user.created_at)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </AdminListPage>
  )
}
