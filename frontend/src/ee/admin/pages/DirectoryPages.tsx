import { useState } from 'react'

import { QuietPageHeader } from '@/components/design-system/quiet'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

import { AdminLink, AdminListPage, Facts, FilterTabs, SectionTitle } from '../components/AdminParts'
import { errorMessage, formatDateTime, yesNo } from '../lib/format'
import {
  isUnavailable,
  useAdminCan,
  useAdminOrganization,
  useAdminOrganizations,
  useAdminWorkspace,
  useAdminWorkspaces,
  useOrganizationBilling,
  useWorkspaceBilling,
  useWorkspaceUsage,
} from '../hooks/useAdmin'
import type { AdminMember } from '../lib/adminApi'

const mono = (value: string | null | undefined) => (value ? <span className="font-mono text-[12px]">{value}</span> : null)

/** A Stripe id linked to the Stripe dashboard. */
function stripeLink(kind: 'customers' | 'subscriptions', id: string | null | undefined) {
  if (!id) return null
  return (
    <a href={`https://dashboard.stripe.com/${kind}/${encodeURIComponent(id)}`} target="_blank" rel="noopener noreferrer" className="font-mono text-[12px] underline-offset-2 hover:underline">
      {id}
    </a>
  )
}

function previousMonth(): string {
  const now = new Date()
  const date = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, 1))
  return date.toISOString().slice(0, 7)
}

const usd = (microusd: number) => `$${(microusd / 1_000_000).toFixed(2)}`
const money = (cents: number, currency: string) => `${(cents / 100).toFixed(2)} ${currency.toUpperCase()}`

export function OrganizationsPage() {
  const [query, setQuery] = useState('')
  const list = useAdminOrganizations(query)
  return (
    <AdminListPage
      title="Organizations"
      searchPlaceholder="Search by name, slug, owner email or id"
      onSearch={setQuery}
      isLoading={list.isLoading}
      error={list.error}
      isEmpty={list.rows.length === 0}
      hasMore={Boolean(list.hasNextPage)}
      isLoadingMore={list.isFetchingNextPage}
      onLoadMore={() => void list.fetchNextPage()}
    >
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Owner</TableHead>
            <TableHead>Members</TableHead>
            <TableHead>Workspaces</TableHead>
            <TableHead>Created</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {list.rows.map((org) => (
            <TableRow key={org.id}>
              <TableCell className="font-medium">
                <AdminLink to={`/organizations/${org.id}`}>{org.name}</AdminLink>
                <span className="ml-2 text-[12px] text-quiet-muted">{org.slug}</span>
              </TableCell>
              <TableCell>{org.owner_email}</TableCell>
              <TableCell className="tabular-nums">{org.member_count}</TableCell>
              <TableCell className="tabular-nums">{org.workspace_count}</TableCell>
              <TableCell className="text-quiet-text-secondary">{formatDateTime(org.created_at)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </AdminListPage>
  )
}

export function OrganizationDetailPage({ orgId }: { orgId: string }) {
  const { data: org, isLoading, error } = useAdminOrganization(orgId)
  if (isLoading) return <p className="text-sm text-quiet-muted">Loading…</p>
  if (error || !org) return <p role="alert" className="text-sm text-quiet-accent">{error ? errorMessage(error) : 'Organization not found.'}</p>
  return (
    <div>
      <QuietPageHeader
        navigation={<AdminLink to="/organizations" className="text-[12.5px] text-quiet-text-tertiary hover:text-quiet-text-primary">← Organizations</AdminLink>}
        title={org.name}
        description={org.slug}
      />
      <SectionTitle>Details</SectionTitle>
      <Facts
        items={[
          ['Owner', org.owner_email ? <AdminLink to={`/users/${org.owner_id}`}>{org.owner_email}</AdminLink> : null],
          ['Created', formatDateTime(org.created_at)],
          ['Stripe customer', stripeLink('customers', org.stripe_customer_id)],
          ['Founder plan', yesNo(org.founder_plan_enabled)],
          ['Organization id', mono(org.id)],
        ]}
      />
      <OrganizationBillingSection orgId={org.id} />
      <SectionTitle>Members</SectionTitle>
      <MembersTable members={org.members} />
      <SectionTitle>Workspaces</SectionTitle>
      {org.workspaces.length === 0 ? (
        <p className="text-sm text-quiet-muted">None.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Key</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {org.workspaces.map((workspace) => (
              <TableRow key={workspace.id}>
                <TableCell className="font-medium">
                  <AdminLink to={`/workspaces/${workspace.id}`}>{workspace.name}</AdminLink>
                </TableCell>
                <TableCell>{workspace.workspace_key}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  )
}

export function WorkspacesPage() {
  const [query, setQuery] = useState('')
  const list = useAdminWorkspaces(query)
  return (
    <AdminListPage
      title="Workspaces"
      searchPlaceholder="Search by name, slug, key, owner email, organization or id"
      onSearch={setQuery}
      isLoading={list.isLoading}
      error={list.error}
      isEmpty={list.rows.length === 0}
      hasMore={Boolean(list.hasNextPage)}
      isLoadingMore={list.isFetchingNextPage}
      onLoadMore={() => void list.fetchNextPage()}
    >
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Organization</TableHead>
            <TableHead>Owner</TableHead>
            <TableHead>Members</TableHead>
            <TableHead>Plan</TableHead>
            <TableHead>Created</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {list.rows.map((workspace) => (
            <TableRow key={workspace.id}>
              <TableCell className="font-medium">
                <AdminLink to={`/workspaces/${workspace.id}`}>{workspace.name}</AdminLink>
                <span className="ml-2 text-[12px] text-quiet-muted">{workspace.workspace_key}</span>
              </TableCell>
              <TableCell>{workspace.organization_name}</TableCell>
              <TableCell>{workspace.owner_email}</TableCell>
              <TableCell className="tabular-nums">{workspace.member_count}</TableCell>
              <TableCell>{[workspace.plan, workspace.billing_status].filter(Boolean).join(' · ')}</TableCell>
              <TableCell className="text-quiet-text-secondary">{formatDateTime(workspace.created_at)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </AdminListPage>
  )
}

export function WorkspaceDetailPage({ workspaceId }: { workspaceId: string }) {
  const { data: workspace, isLoading, error } = useAdminWorkspace(workspaceId)
  if (isLoading) return <p className="text-sm text-quiet-muted">Loading…</p>
  if (error || !workspace) {
    return <p role="alert" className="text-sm text-quiet-accent">{error ? errorMessage(error) : 'Workspace not found.'}</p>
  }
  return (
    <div>
      <QuietPageHeader
        navigation={<AdminLink to="/workspaces" className="text-[12.5px] text-quiet-text-tertiary hover:text-quiet-text-primary">← Workspaces</AdminLink>}
        title={workspace.name}
        description={`${workspace.workspace_key} · ${workspace.slug}`}
      />
      <SectionTitle>Details</SectionTitle>
      <Facts
        items={[
          [
            'Organization',
            workspace.organization_id ? (
              <AdminLink to={`/organizations/${workspace.organization_id}`}>{workspace.organization_name ?? workspace.organization_id}</AdminLink>
            ) : null,
          ],
          ['Owner', workspace.owner_email ? <AdminLink to={`/users/${workspace.owner_id}`}>{workspace.owner_email}</AdminLink> : null],
          ['Plan', workspace.plan],
          ['Billing status', workspace.billing_status],
          ['Stripe customer', stripeLink('customers', workspace.stripe_customer_id)],
          ['Stripe subscription', stripeLink('subscriptions', workspace.stripe_subscription_id)],
          ['Trial ends', formatDateTime(workspace.trial_ends_at)],
          ['Current period ends', formatDateTime(workspace.current_period_end)],
          ['Created', formatDateTime(workspace.created_at)],
          ['Workspace id', mono(workspace.id)],
        ]}
      />
      <WorkspaceBillingSection workspaceId={workspace.id} />
      <SectionTitle>Members</SectionTitle>
      <MembersTable members={workspace.members} showStatus />
    </div>
  )
}

function MembersTable({ members, showStatus = false }: { members: AdminMember[]; showStatus?: boolean }) {
  if (members.length === 0) return <p className="text-sm text-quiet-muted">None.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Email</TableHead>
          <TableHead>Name</TableHead>
          <TableHead>Role</TableHead>
          {showStatus ? <TableHead>Status</TableHead> : null}
        </TableRow>
      </TableHeader>
      <TableBody>
        {members.map((member, index) => (
          <TableRow key={`${member.user_id ?? member.email}-${index}`}>
            <TableCell className="font-medium">
              {member.user_id ? <AdminLink to={`/users/${member.user_id}`}>{member.email}</AdminLink> : member.email}
            </TableCell>
            <TableCell>{member.full_name}</TableCell>
            <TableCell>{member.role}</TableCell>
            {showStatus ? <TableCell>{member.status}</TableCell> : null}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function WorkspaceBillingSection({ workspaceId }: { workspaceId: string }) {
  const can = useAdminCan()
  const allowed = can('admin.billing.read')
  const [period, setPeriod] = useState<'current' | 'previous'>('current')
  const billing = useWorkspaceBilling(workspaceId, allowed)
  // The usage API takes a calendar month (YYYY-MM); empty means this month.
  const usage = useWorkspaceUsage(workspaceId, period === 'previous' ? previousMonth() : '', allowed)
  if (!allowed || isUnavailable(billing.error, 'billing_unavailable')) return null
  const record = billing.data?.billing
  return (
    <>
      <SectionTitle>Billing</SectionTitle>
      {billing.error ? (
        <p role="alert" className="text-sm text-quiet-accent">{errorMessage(billing.error)}</p>
      ) : billing.isLoading ? (
        <p className="text-sm text-quiet-muted">Loading…</p>
      ) : !record ? (
        <p className="text-sm text-quiet-muted">This workspace has no billing record.</p>
      ) : (
        <Facts
          items={[
            ['Plan', `${record.plan} · ${record.billing_interval}`],
            ['Status', record.status],
            ['Credits', `${record.credits_used} of ${record.included_credits} used`],
            ['On-demand usage', yesNo(record.on_demand_enabled)],
            ['Current period', `${formatDateTime(record.current_period_start)} – ${formatDateTime(record.current_period_end)}`],
            ['Trial ends', formatDateTime(record.trial_ends_at)],
            ['Pending change', record.pending_plan ? `${record.pending_plan} on ${formatDateTime(record.pending_change_at)}` : null],
            ['Cancels at period end', yesNo(record.cancel_at_period_end)],
            ['Payment failed', formatDateTime(record.payment_failed_at)],
            ['Notice', record.billing_notice_message],
            ['Stripe customer', stripeLink('customers', record.stripe_customer_id)],
            ['Stripe subscription', stripeLink('subscriptions', record.stripe_subscription_id)],
          ]}
        />
      )}
      <SectionTitle
        action={
          <FilterTabs
            label="Usage period"
            value={period}
            options={[
              ['current', 'This month'],
              ['previous', 'Last month'],
            ]}
            onChange={setPeriod}
          />
        }
      >
        AI usage
      </SectionTitle>
      {usage.error ? (
        <p role="alert" className="text-sm text-quiet-accent">{errorMessage(usage.error)}</p>
      ) : usage.isLoading || !usage.data ? (
        <p className="text-sm text-quiet-muted">Loading…</p>
      ) : (
        <>
          <Facts
            items={[
              ['Period', `${formatDateTime(usage.data.period_start)} – ${formatDateTime(usage.data.period_end)}`],
              ['Allowance', usd(usage.data.ai_usage_allowance_microusd)],
              ['Used', usd(usage.data.ai_usage_used_microusd)],
              ['Reserved', usd(usage.data.ai_usage_reserved_microusd)],
              ['Overage', usd(usage.data.ai_usage_overage_microusd)],
            ]}
          />
          {usage.data.features.length > 0 ? (
            <Table className="mt-3">
              <TableHeader>
                <TableRow>
                  <TableHead>Feature</TableHead>
                  <TableHead>Actions</TableHead>
                  <TableHead>Charged</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {usage.data.features.map((feature) => (
                  <TableRow key={feature.feature_key}>
                    <TableCell>{feature.label || feature.feature_key}</TableCell>
                    <TableCell className="tabular-nums">{feature.action_count}</TableCell>
                    <TableCell className="tabular-nums">{usd(feature.charged_microusd)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : null}
        </>
      )}
    </>
  )
}

function OrganizationBillingSection({ orgId }: { orgId: string }) {
  const can = useAdminCan()
  const allowed = can('admin.billing.read')
  const { data, isLoading, error } = useOrganizationBilling(orgId, allowed)
  if (!allowed || isUnavailable(error, 'billing_unavailable')) return null
  return (
    <>
      <SectionTitle>Billing</SectionTitle>
      {error ? (
        <p role="alert" className="text-sm text-quiet-accent">{errorMessage(error)}</p>
      ) : isLoading || !data ? (
        <p className="text-sm text-quiet-muted">Loading…</p>
      ) : (
        <>
          <Facts
            items={[
              ['Stripe customer', stripeLink('customers', data.billing?.stripe_customer_id)],
              ['Founder plan', yesNo(Boolean(data.billing?.founder_plan_enabled))],
              [
                'Cards',
                data.payment_methods.length === 0
                  ? null
                  : data.payment_methods
                      .map((card) => `${card.brand} •••• ${card.last4} (${card.exp_month}/${card.exp_year})${card.is_org_default ? ' · default' : ''}`)
                      .join(', '),
              ],
            ]}
          />
          {data.stripe_error ? <p className="mt-2 text-[12.5px] text-quiet-accent">{data.stripe_error}</p> : null}
          <p className="mb-2 mt-4 text-[12.5px] text-quiet-text-tertiary">Workspace plans</p>
          {data.workspaces.length === 0 ? (
            <p className="text-sm text-quiet-muted">None.</p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Workspace</TableHead>
                  <TableHead>Plan</TableHead>
                  <TableHead>Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.workspaces.map((row) => (
                  <TableRow key={row.workspace_id}>
                    <TableCell className="font-medium">
                      <AdminLink to={`/workspaces/${row.workspace_id}`}>{row.workspace_name}</AdminLink>
                    </TableCell>
                    <TableCell>{row.plan}</TableCell>
                    <TableCell>{row.status}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          <p className="mb-2 mt-4 text-[12.5px] text-quiet-text-tertiary">Invoices</p>
          {data.invoices.length === 0 ? (
            <p className="text-sm text-quiet-muted">None.</p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Number</TableHead>
                  <TableHead>Date</TableHead>
                  <TableHead>Amount due</TableHead>
                  <TableHead>Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.invoices.map((invoice) => (
                  <TableRow key={invoice.id}>
                    <TableCell>
                      {invoice.hosted_invoice_url ? (
                        <a href={invoice.hosted_invoice_url} target="_blank" rel="noopener noreferrer" className="underline-offset-2 hover:underline">
                          {invoice.number || invoice.id}
                        </a>
                      ) : (
                        invoice.number || invoice.id
                      )}
                    </TableCell>
                    <TableCell className="text-quiet-text-secondary">{formatDateTime(new Date(invoice.created * 1000).toISOString())}</TableCell>
                    <TableCell className="tabular-nums">{money(invoice.amount_due_cents, invoice.currency)}</TableCell>
                    <TableCell>{invoice.status}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </>
      )}
    </>
  )
}
