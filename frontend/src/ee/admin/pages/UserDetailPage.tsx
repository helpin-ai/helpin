import { useId, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { QuietPageHeader, QuietUnderlineInput } from '@/components/design-system/quiet'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

import { AdminActionDialog } from '../components/AdminActionDialog'
import { AdminAction, AdminLink, AuditTable, Facts, SectionTitle } from '../components/AdminParts'
import { errorMessage, formatDateTime, yesNo } from '../lib/format'
import { adminKeys, useAdminAuditEvents, useAdminCan, useAdminMe, useAdminUser } from '../hooks/useAdmin'
import {
  adminApi,
  type AdminDelivery,
  type AdminEmailChangeResult,
  type AdminUserView,
  type BillingEmailSyncResult,
  type ImpersonationStart,
} from '../lib/adminApi'

type Action = 'email' | 'sessions' | 'password' | 'twoFactor' | 'passkeys' | 'billing' | 'suspend' | 'unsuspend' | 'viewAs'

const deliveryText: Record<AdminDelivery, string> = {
  sent: 'Sent',
  not_needed: 'Not needed',
  failed: 'Failed to send',
}

export function UserDetailPage({ userId }: { userId: string }) {
  const id = useId()
  const queryClient = useQueryClient()
  const { data: me } = useAdminMe()
  const can = useAdminCan()
  const { data: user, isLoading, error } = useAdminUser(userId)
  const history = useAdminAuditEvents({ target_type: 'user', target_id: userId })
  const [action, setAction] = useState<Action | null>(null)
  const [newEmail, setNewEmail] = useState('')
  const [markVerified, setMarkVerified] = useState(false)
  const [emailResult, setEmailResult] = useState<AdminEmailChangeResult | null>(null)
  const [viewAsMinutes, setViewAsMinutes] = useState('')
  const [viewAs, setViewAs] = useState<ImpersonationStart | null>(null)

  if (isLoading) return <p className="text-sm text-quiet-muted">Loading…</p>
  if (error || !user) {
    return (
      <p role="alert" className="text-sm text-quiet-accent">
        {error ? errorMessage(error) : 'User not found.'}
      </p>
    )
  }

  const self = me?.user_id === user.id
  const suspended = Boolean(user.suspended_at)
  // Another platform admin's email, 2FA and passkeys can't be changed (that's
  // an account takeover) and they can't be viewed as; suspending them is how
  // a rogue operator is stopped. The API enforces the same rules.
  const protectedUser = self || user.is_platform_admin
  const anyAction = can('admin.users.write') || can('admin.users.password_reset') || can('admin.users.suspend') || can('admin.impersonate')
  const refresh = (updated?: AdminUserView) => {
    if (updated) queryClient.setQueryData(adminKeys.user(userId), updated)
    void queryClient.invalidateQueries({ queryKey: adminKeys.user(userId) })
    void queryClient.invalidateQueries({ queryKey: [...adminKeys.all, 'audit'] })
    void queryClient.invalidateQueries({ queryKey: [...adminKeys.all, 'users'] })
  }
  const open = (next: Action) => () => setAction(next)
  const dialogProps = (key: Action) => ({ open: action === key, onOpenChange: (next: boolean) => setAction(next ? key : null) })
  const lastSync = user.last_billing_email_sync

  return (
    <div>
      <QuietPageHeader
        navigation={<AdminLink to="/users" className="text-[12.5px] text-quiet-text-tertiary hover:text-quiet-text-primary">← Users</AdminLink>}
        title={user.email}
        description={user.full_name}
      />
      {/* Actions get their own wrapping row; an operator can have seven. */}
      <div className="mt-4 flex flex-wrap items-center gap-2">
        {self ? (
          <span className="text-[12.5px] text-quiet-text-tertiary">Your own account</span>
        ) : anyAction ? (
          <>
            {can('admin.impersonate') && !protectedUser && !suspended ? (
              <AdminAction onClick={open('viewAs')}>View as user</AdminAction>
            ) : null}
            {can('admin.users.write') && !protectedUser ? <AdminAction onClick={open('email')}>Change email</AdminAction> : null}
            {can('admin.users.password_reset') ? <AdminAction onClick={open('password')}>Send password reset</AdminAction> : null}
            {can('admin.users.write') ? <AdminAction onClick={open('sessions')}>Revoke sessions</AdminAction> : null}
            {can('admin.users.write') && !protectedUser ? (
              <AdminAction onClick={open('twoFactor')} disabled={!user.two_factor_enabled}>
                Reset 2FA
              </AdminAction>
            ) : null}
            {can('admin.users.write') && !protectedUser ? (
              <AdminAction onClick={open('passkeys')} disabled={user.passkey_count === 0}>
                Remove passkeys
              </AdminAction>
            ) : null}
            {can('admin.users.suspend') ? (
              suspended ? (
                <AdminAction onClick={open('unsuspend')}>Unsuspend</AdminAction>
              ) : (
                <AdminAction variant="destructive" onClick={open('suspend')}>
                  Suspend
                </AdminAction>
              )
            ) : null}
          </>
        ) : null}
      </div>

      {suspended ? (
        <div role="status" className="mt-6 border-y border-quiet-accent/40 py-3 text-sm text-quiet-accent">
          Suspended {formatDateTime(user.suspended_at)}. This account can't sign in or use any token until it's unsuspended.
        </div>
      ) : null}

      {viewAs ? (
        <div role="status" className="mt-6 border-y border-quiet-divider-strong py-3 text-sm">
          View-as session started; it ends {formatDateTime(viewAs.expires_at)}.{' '}
          <a href={viewAs.app_url} target="_blank" rel="noopener noreferrer" className="font-medium underline underline-offset-2">
            Open the app as this user
          </a>{' '}
          if the tab didn't open.
        </div>
      ) : null}

      {emailResult ? <EmailChangeResult result={emailResult} onDismiss={() => setEmailResult(null)} /> : null}

      <SectionTitle>Profile</SectionTitle>
      <Facts
        items={[
          ['Email', user.email],
          ['Name', user.full_name],
          ['Email verified', user.email_verified_at ? formatDateTime(user.email_verified_at) : 'No'],
          ['Platform admin', yesNo(user.is_platform_admin)],
          ['Created', formatDateTime(user.created_at)],
          ['User id', <span className="font-mono text-[12px]">{user.id}</span>],
        ]}
      />

      <SectionTitle>Sign-in</SectionTitle>
      <Facts
        items={[
          ['Google linked', yesNo(user.google_linked)],
          ['Two-factor', user.two_factor_enabled ? 'On' : 'Off'],
          ['Passkeys', String(user.passkey_count)],
          ['Sessions revoked', formatDateTime(user.sessions_revoked_at)],
          ['Suspended', user.suspended_at ? formatDateTime(user.suspended_at) : 'No'],
        ]}
      />

      <SectionTitle>Organizations</SectionTitle>
      <MembershipTable rows={user.organizations} basePath="/organizations" />

      <SectionTitle>Workspaces</SectionTitle>
      <MembershipTable rows={user.workspaces} basePath="/workspaces" showStatus />

      <SectionTitle
        action={
          (user.billing_email_sync_pending || lastSync?.has_failures) && !self && can('admin.users.write') ? (
            <AdminAction onClick={open('billing')}>Retry Stripe sync</AdminAction>
          ) : undefined
        }
      >
        Stripe email sync
      </SectionTitle>
      {lastSync ? (
        <>
          <p className="mb-2 text-[12.5px] text-quiet-text-tertiary">Last run {formatDateTime(lastSync.at)}</p>
          <SyncResults results={lastSync.results} />
        </>
      ) : (
        <p className="text-sm text-quiet-muted">No email change has been synced to Stripe for this user.</p>
      )}

      <SectionTitle>History</SectionTitle>
      <AuditTable events={history.rows} showTarget={false} />
      {history.hasNextPage ? (
        <AdminAction className="mt-3" onClick={() => void history.fetchNextPage()} disabled={history.isFetchingNextPage}>
          Load more
        </AdminAction>
      ) : null}

      <AdminActionDialog<AdminEmailChangeResult>
        {...dialogProps('email')}
        title="Change sign-in email"
        description={
          <ul className="list-disc space-y-1 pl-5">
            <li>Moves {user.email} to the new address and signs the user out everywhere.</li>
            <li>Unlinks Google sign-in; the user can link the new address's Google account later.</li>
            <li>Emails the old and new addresses, and syncs Stripe customers that still use the old address.</li>
          </ul>
        }
        confirmLabel="Change email"
        canSubmit={newEmail.trim() !== ''}
        onSubmit={(reason) => adminApi.changeEmail(user.id, { email: newEmail.trim(), mark_verified: markVerified, reason })}
        onSuccess={(result) => {
          setEmailResult(result)
          setNewEmail('')
          setMarkVerified(false)
          refresh(result.user)
          toast.success('Email changed')
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor={`${id}-email`} className="text-sm text-quiet-text-secondary">
            New email
          </Label>
          <QuietUnderlineInput id={`${id}-email`} type="email" value={newEmail} onChange={(event) => setNewEmail(event.target.value)} />
        </div>
        <div className="flex items-start gap-2">
          <Checkbox id={`${id}-verified`} checked={markVerified} onCheckedChange={(checked) => setMarkVerified(checked === true)} />
          <Label htmlFor={`${id}-verified`} className="text-sm leading-5 text-quiet-text-secondary">
            Mark as verified. Only tick this after confirming the user owns the address another way; otherwise a verification email is
            sent.
          </Label>
        </div>
      </AdminActionDialog>

      <AdminActionDialog<AdminUserView>
        {...dialogProps('sessions')}
        title="Revoke sessions"
        description="Signs the user out of every device. Their current access may last up to 15 minutes."
        confirmLabel="Revoke sessions"
        onSubmit={(reason) => adminApi.revokeSessions(user.id, reason)}
        onSuccess={(updated) => {
          refresh(updated)
          toast.success('Sessions revoked')
        }}
      />

      <AdminActionDialog<AdminUserView>
        {...dialogProps('password')}
        title="Send password reset"
        description={`Emails a password reset link to ${user.email}. You never see or set the password.`}
        confirmLabel="Send reset link"
        onSubmit={(reason) => adminApi.sendPasswordReset(user.id, reason)}
        onSuccess={(updated) => {
          refresh(updated)
          toast.success('Password reset email sent')
        }}
      />

      <AdminActionDialog<AdminUserView>
        {...dialogProps('twoFactor')}
        title="Reset two-factor authentication"
        description="Removes the user's authenticator and recovery codes and signs them out everywhere. They can turn 2FA on again after signing in."
        confirmLabel="Reset 2FA"
        onSubmit={(reason) => adminApi.resetTwoFactor(user.id, reason)}
        onSuccess={(updated) => {
          refresh(updated)
          toast.success('Two-factor authentication reset')
        }}
      />

      <AdminActionDialog<AdminUserView>
        {...dialogProps('passkeys')}
        title="Remove passkeys"
        description={`Deletes all ${user.passkey_count} passkeys on this account, so one an attacker added can't sign them back in. The user can add new ones after signing in.`}
        confirmLabel="Remove passkeys"
        onSubmit={(reason) => adminApi.removePasskeys(user.id, reason)}
        onSuccess={(updated) => {
          refresh(updated)
          toast.success('Passkeys removed')
        }}
      />

      <AdminActionDialog<AdminUserView>
        {...dialogProps('suspend')}
        title="Suspend account"
        description={user.is_platform_admin
          ? 'Stops this platform admin at once: blocks the admin console, every sign-in and token, and signs them out. Use this for a compromised or rogue operator. Nothing is deleted.'
          : 'Blocks every sign-in, refresh, CLI and MCP token for this user and signs them out within seconds. Nothing is deleted.'}
        confirmLabel="Suspend"
        onSubmit={(reason) => adminApi.suspend(user.id, reason)}
        onSuccess={(updated) => {
          refresh(updated)
          toast.success('Account suspended')
        }}
      />

      <AdminActionDialog<AdminUserView>
        {...dialogProps('unsuspend')}
        title="Unsuspend account"
        description="Lets the user sign in again."
        confirmLabel="Unsuspend"
        onSubmit={(reason) => adminApi.unsuspend(user.id, reason)}
        onSuccess={(updated) => {
          refresh(updated)
          toast.success('Account unsuspended')
        }}
      />

      <AdminActionDialog<ImpersonationStart>
        {...dialogProps('viewAs')}
        title="View as user"
        description={
          <ul className="list-disc space-y-1 pl-5">
            <li>Opens the app as {user.email} in a new tab. Everything is read-only.</li>
            <li>The session lasts at most 30 minutes and every page you open is logged.</li>
          </ul>
        }
        confirmLabel="Open view-as tab"
        canSubmit={viewAsMinutes === '' || (Number(viewAsMinutes) >= 1 && Number(viewAsMinutes) <= 30)}
        onSubmit={(reason) => adminApi.startImpersonation(user.id, reason, viewAsMinutes ? Number(viewAsMinutes) : undefined)}
        onSuccess={(start) => {
          setViewAs(start)
          setViewAsMinutes('')
          // noopener: the app tab gets no handle back to the admin console.
          window.open(start.app_url, '_blank', 'noopener,noreferrer')
          void queryClient.invalidateQueries({ queryKey: [...adminKeys.all, 'impersonations'] })
          refresh()
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor={`${id}-minutes`} className="text-sm text-quiet-text-secondary">
            Duration in minutes (optional, 30 at most)
          </Label>
          <QuietUnderlineInput
            id={`${id}-minutes`}
            type="number"
            min={1}
            max={30}
            inputMode="numeric"
            value={viewAsMinutes}
            onChange={(event) => setViewAsMinutes(event.target.value)}
          />
        </div>
      </AdminActionDialog>

      <AdminActionDialog<{ results: BillingEmailSyncResult[] }>
        {...dialogProps('billing')}
        title="Retry Stripe sync"
        description={`Moves the user's Stripe customers that still use the previous address to ${user.email}. Customers with a different email are left alone.`}
        confirmLabel="Retry sync"
        onSubmit={(reason) => adminApi.retryBillingEmailSync(user.id, reason)}
        onSuccess={(result) => {
          refresh()
          const failed = result.results.some((entry) => entry.status === 'failed')
          if (failed) toast.error('Some Stripe customers still failed to sync')
          else toast.success('Stripe sync finished')
        }}
      />
    </div>
  )
}

function MembershipTable({ rows, basePath, showStatus = false }: { rows: AdminUserView['organizations']; basePath: string; showStatus?: boolean }) {
  if (rows.length === 0) return <p className="text-sm text-quiet-muted">None.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <TableHead>Role</TableHead>
          {showStatus ? <TableHead>Status</TableHead> : null}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((row) => (
          <TableRow key={row.id}>
            <TableCell className="font-medium">
              <AdminLink to={`${basePath}/${row.id}`}>{row.name}</AdminLink>
              {row.workspace_key ? <span className="ml-2 text-[12px] text-quiet-muted">{row.workspace_key}</span> : null}
            </TableCell>
            <TableCell>{row.role}</TableCell>
            {showStatus ? <TableCell>{row.status}</TableCell> : null}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function SyncResults({ results }: { results: BillingEmailSyncResult[] }) {
  if (results.length === 0) return <p className="text-sm text-quiet-muted">The user owns no Stripe customers.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Stripe customer</TableHead>
          <TableHead>Result</TableHead>
          <TableHead>Detail</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {results.map((result, index) => (
          <TableRow key={`${result.customer_id}-${index}`}>
            <TableCell className="font-mono text-[12px]">{result.customer_id || '—'}</TableCell>
            <TableCell className={result.status === 'failed' ? 'text-quiet-accent' : undefined}>{result.status}</TableCell>
            <TableCell className="whitespace-normal text-quiet-text-secondary">{result.detail}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function EmailChangeResult({ result, onDismiss }: { result: AdminEmailChangeResult; onDismiss: () => void }) {
  return (
    <section aria-label="Email change result" className="mt-6 border-y border-quiet-divider-strong py-4">
      <div className="flex items-center gap-2">
        <h2 className="text-[14px] font-medium">Email changed to {result.user.email}</h2>
        <AdminAction className="ml-auto" onClick={onDismiss}>
          Dismiss
        </AdminAction>
      </div>
      <Facts
        items={[
          ['Verification email', deliveryText[result.verification_email]],
          ['Change notices', deliveryText[result.notifications]],
        ]}
      />
      <p className="mb-2 mt-4 text-[12.5px] text-quiet-text-tertiary">Stripe customers</p>
      <SyncResults results={result.billing_email_sync} />
    </section>
  )
}
