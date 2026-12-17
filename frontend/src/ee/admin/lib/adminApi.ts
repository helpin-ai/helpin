// Admin console API client. The admin host serves /api itself, so every call
// is same-origin and the HttpOnly admin cookies travel automatically.

const ADMIN_API_BASE = '/api/admin'

export class AdminApiError extends Error {
  readonly status: number
  readonly code?: string

  constructor(status: number, message: string, code?: string) {
    super(message)
    this.name = 'AdminApiError'
    this.status = status
    this.code = code
  }
}

export interface AdminPage<T> {
  data: T[]
  next_cursor?: string
}

export interface AdminMe {
  default_workspace_id?: string
  user_id: string
  email: string
  full_name: string
  role: string
  permissions: string[]
  auth_time: string
  step_up_expires_at: string
  session_expires_at: string
}

export interface AdminUserRow {
  id: string
  email: string
  full_name: string
  email_verified_at: string | null
  is_platform_admin: boolean
  two_factor_enabled: boolean
  google_linked: boolean
  suspended_at?: string | null
  created_at: string
}

interface AdminMembership {
  id: string
  name: string
  slug: string
  workspace_key?: string
  organization_id?: string | null
  role?: string
  status?: string
}

export interface BillingEmailSyncResult {
  customer_id: string
  status: 'updated' | 'skipped' | 'failed'
  detail?: string
}

interface BillingEmailSyncStatus {
  at: string
  results: BillingEmailSyncResult[]
  has_failures: boolean
}

export interface AdminUserView extends AdminUserRow {
  passkey_count: number
  sessions_revoked_at: string | null
  organizations: AdminMembership[]
  workspaces: AdminMembership[]
  billing_email_sync_pending?: boolean
  last_billing_email_sync: BillingEmailSyncStatus | null
}

export type AdminDelivery = 'sent' | 'not_needed' | 'failed'

export interface AdminEmailChangeResult {
  user: AdminUserView
  billing_email_sync: BillingEmailSyncResult[]
  verification_email: AdminDelivery
  notifications: AdminDelivery
}

export interface AdminMember {
  user_id: string | null
  email: string
  full_name: string
  role: string
  status?: string
}

export interface AdminOrganizationRow {
  id: string
  name: string
  slug: string
  owner_id: string
  owner_email: string
  member_count: number
  workspace_count: number
  created_at: string
}

export interface AdminOrganizationDetail extends AdminOrganizationRow {
  stripe_customer_id: string | null
  founder_plan_enabled: boolean
  members: AdminMember[]
  workspaces: AdminMembership[]
}

export interface AdminWorkspaceRow {
  id: string
  name: string
  slug: string
  workspace_key: string
  organization_id: string | null
  organization_name: string | null
  owner_id: string
  owner_email: string
  member_count: number
  plan: string | null
  billing_status: string | null
  created_at: string
}

export interface AdminWorkspaceDetail extends AdminWorkspaceRow {
  stripe_customer_id: string | null
  stripe_subscription_id: string | null
  trial_ends_at: string | null
  current_period_end: string | null
  members: AdminMember[]
}

export interface AdminAuditEvent {
  id: string
  actor_user_id: string
  actor_email: string
  action: string
  target_type: string
  target_id: string
  reason: string
  changes: Record<string, unknown>
  request_id?: string
  ip?: string
  user_agent?: string
  created_at: string
}

/** Admin console permissions; /me lists the operator's. */
export type AdminPermission =
  | 'admin.playground.use'
  | 'admin.users.read'
  | 'admin.users.write'
  | 'admin.users.password_reset'
  | 'admin.users.suspend'
  | 'admin.impersonate'
  | 'admin.orgs.read'
  | 'admin.audit.read'
  | 'admin.email_ops.read'
  | 'admin.email_ops.write'
  | 'admin.billing.read'
  | 'admin.demos.read'
  | 'admin.demos.write'

export interface ImpersonationStart {
  session_id: string
  expires_at: string
  app_url: string
}

export interface ImpersonationSessionRow {
  id: string
  actor_user_id: string
  target_user_id: string
  actor_email?: string
  target_email?: string
  reason: string
  code_used_at: string | null
  expires_at: string
  ended_at: string | null
  ended_by: string | null
  created_at: string
}

interface WorkspaceBillingRecord {
  plan: string
  status: string
  billing_interval: string
  included_credits: number
  credits_used: number
  on_demand_enabled: boolean
  current_period_start: string
  current_period_end: string
  trial_ends_at?: string | null
  pending_plan?: string | null
  pending_change_at?: string | null
  cancel_at_period_end: boolean
  canceled_at?: string | null
  billing_notice_message?: string | null
  payment_failed_at?: string | null
  stripe_customer_id?: string | null
  stripe_subscription_id?: string | null
}

export interface AdminWorkspaceBilling {
  workspace_id: string
  billing: WorkspaceBillingRecord | null
}

export interface AdminWorkspaceUsage {
  period: string
  period_start: string
  period_end: string
  ai_usage_allowance_microusd: number
  ai_usage_used_microusd: number
  ai_usage_reserved_microusd: number
  ai_usage_overage_microusd: number
  features: Array<{ feature_key: string; label: string; action_count: number; charged_microusd: number }>
}

export interface AdminOrganizationBilling {
  organization_id: string
  billing: { stripe_customer_id?: string | null; founder_plan_enabled: boolean } | null
  payment_methods: Array<{ id: string; brand: string; last4: string; exp_month: number; exp_year: number; is_org_default: boolean }>
  invoices: Array<{ id: string; number: string; status: string; amount_due_cents: number; currency: string; created: number; hosted_invoice_url?: string }>
  stripe_error?: string
  workspaces: Array<{ workspace_id: string; workspace_name: string; workspace_slug: string; plan: string; status: string }>
}

export interface AdminDemo {
  id: string
  status: string
  step: string
  error?: string
  company_name: string
  domain?: string
  help_center_url: string
  demo_url?: string
  workspace_id?: string
  home_workspace_id: string
  report: Record<string, unknown>
  created_at: string
  completed_at?: string | null
}

interface InboundEmail {
  id: string
  status: string
  workspace_id?: string
  workspace_name?: string
  conversation_id?: string
  subject: string
  sender_email: string
  sender_name: string
  recipient: string
  received_at: string
  updated_at: string
  attempts: number
  requires_destination: boolean
  recovery_requested_at?: string
  recovery_actor_name?: string
}

export interface InboundEmailList {
  entries: InboundEmail[]
  total: number
  attention_count: number
  page: number
  per_page: number
}

export interface InboundConversation {
  id: string
  display_id: number
  subject: string
  workspace_id: string
  workspace_name: string
  inbox_name: string
  customer_name: string
  customer_email: string
}

export interface InboundEmailDetail extends InboundEmail {
  body: string
  provider_id: string
  in_reply_to?: string
  last_error?: string
  not_delivered_reason?: string
  attachments: Array<{ id: string; name: string; content_type: string; size: number }>
  destination?: InboundConversation
}

export interface EmailQueue {
  entries: Array<{
    conversation_id: string
    workspace_id: string
    fire_at: string
    customer_email: string
    subject: string
    status: string
    customer_name?: string
    delay_remaining_secs: number
    messages: Array<{ id: string; created_at: string; sender_display_name?: string; content: string }>
    message_count: number
  }>
  total: number
}

export interface EmailWebhookEvent {
  reactivation_address?: string
  id: string
  workspace_id?: string
  conversation_id?: string
  provider: string
  event_type: string
  postmark_message_id?: string
  message_stream?: string
  raw_payload: string
  received_at?: string
  created_at: string
}

export interface EmailWebhookEventList {
  data: EmailWebhookEvent[]
  page: number
  per_page: number
  total: number
  total_pages: number
}

export interface EmailDiagnostics {
  config: Record<string, string | boolean>
  queue: EmailQueue | null
  inbound_backlog?: { waiting: number; retrying: number; oldest_waiting_since?: string; delayed: boolean }
  recent_logs: Array<{ id: string; conversation_id: string; direction: string; status?: string; to_email: string; subject: string; created_at?: string }>
  log_counts: Array<{ direction: string; status: string; count: number }>
  recent_webhooks: EmailWebhookEvent[]
}

export interface AdminAuditFilter {
  action?: string
  target_type?: string
  target_id?: string
  actor_id?: string
}

let refreshing: Promise<boolean> | null = null

/** Rotates the admin session once; concurrent callers share one request. */
function refreshAdminSession(): Promise<boolean> {
  refreshing ??= send('POST', '/auth/refresh', {})
    .then((response) => response.ok)
    .catch(() => false)
    .finally(() => {
      refreshing = null
    })
  return refreshing
}

function send(method: string, path: string, body?: unknown): Promise<Response> {
  const init: RequestInit = { method, credentials: 'same-origin', headers: { Accept: 'application/json' } }
  if (method !== 'GET') {
    // The API refuses admin writes that are not JSON.
    init.headers = { Accept: 'application/json', 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body ?? {})
  }
  return fetch(`${ADMIN_API_BASE}${path}`, init)
}

export async function adminRequest<T>(method: 'GET' | 'POST' | 'PATCH' | 'DELETE', path: string, body?: unknown): Promise<T> {
  let response = await send(method, path, body)
  if (response.status === 401 && !path.startsWith('/auth/') && (await refreshAdminSession())) {
    response = await send(method, path, body)
  }
  if (response.status === 204) return undefined as T
  const data = await response.json().catch(() => null)
  if (!response.ok) {
    throw new AdminApiError(response.status, data?.error || `Request failed (${response.status})`, data?.code)
  }
  return data as T
}

function query(params: Record<string, string | undefined>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value) search.set(key, value)
  }
  const text = search.toString()
  return text ? `?${text}` : ''
}

const enc = encodeURIComponent

export type EmailPause = {
  id: string
  workspace_id: string
  workspace_name: string
  reason: 'burst' | 'rate'
  created_at: string
  burst: number
  sent: number
  bounced: number
}

export const adminApi = {
  emailPauses: () => adminRequest<EmailPause[]>('GET', '/email-pauses'),
  restoreEmail: (id: string, reason: string) =>
    adminRequest<{ status: string }>('POST', `/email-pauses/${enc(id)}/restore`, { reason }),
  me: () => adminRequest<AdminMe>('GET', '/me'),
  signIn: (email: string, password: string, totpCode: string) =>
    adminRequest<AdminMe>('POST', '/auth/signin', { email, password, totp_code: totpCode }),
  signOut: () => adminRequest<void>('POST', '/auth/signout'),
  stepUp: (totpCode: string) => adminRequest<AdminMe>('POST', '/auth/step-up', { totp_code: totpCode }),

  users: (q: string, cursor?: string, status?: string) =>
    adminRequest<AdminPage<AdminUserRow>>('GET', `/users${query({ q, status, cursor })}`),
  user: (id: string) => adminRequest<AdminUserView>('GET', `/users/${enc(id)}`),
  changeEmail: (id: string, body: { email: string; mark_verified: boolean; reason: string }) =>
    adminRequest<AdminEmailChangeResult>('PATCH', `/users/${enc(id)}/email`, body),
  retryBillingEmailSync: (id: string, reason: string) =>
    adminRequest<{ results: BillingEmailSyncResult[] }>('POST', `/users/${enc(id)}/billing-email-sync`, { reason }),
  revokeSessions: (id: string, reason: string) => adminRequest<AdminUserView>('POST', `/users/${enc(id)}/sessions/revoke`, { reason }),
  sendPasswordReset: (id: string, reason: string) => adminRequest<AdminUserView>('POST', `/users/${enc(id)}/password-reset`, { reason }),
  resetTwoFactor: (id: string, reason: string) => adminRequest<AdminUserView>('POST', `/users/${enc(id)}/2fa/reset`, { reason }),
  removePasskeys: (id: string, reason: string) => adminRequest<AdminUserView>('POST', `/users/${enc(id)}/passkeys/remove`, { reason }),
  suspend: (id: string, reason: string) => adminRequest<AdminUserView>('POST', `/users/${enc(id)}/suspend`, { reason }),
  unsuspend: (id: string, reason: string) => adminRequest<AdminUserView>('POST', `/users/${enc(id)}/unsuspend`, { reason }),
  startImpersonation: (id: string, reason: string, durationMinutes?: number) =>
    adminRequest<ImpersonationStart>('POST', `/users/${enc(id)}/impersonation`, { reason, duration_minutes: durationMinutes || 0 }),
  impersonations: (activeOnly: boolean, cursor?: string) =>
    adminRequest<AdminPage<ImpersonationSessionRow>>('GET', `/impersonations${query({ active: activeOnly ? 'true' : undefined, cursor })}`),
  endImpersonation: (id: string, reason: string) => adminRequest<void>('POST', `/impersonations/${enc(id)}/end`, { reason }),

  organizations: (q: string, cursor?: string) =>
    adminRequest<AdminPage<AdminOrganizationRow>>('GET', `/organizations${query({ q, cursor })}`),
  organization: (id: string) => adminRequest<AdminOrganizationDetail>('GET', `/organizations/${enc(id)}`),
  workspaces: (q: string, cursor?: string) => adminRequest<AdminPage<AdminWorkspaceRow>>('GET', `/workspaces${query({ q, cursor })}`),
  workspace: (id: string) => adminRequest<AdminWorkspaceDetail>('GET', `/workspaces/${enc(id)}`),
  auditEvents: (filter: AdminAuditFilter, cursor?: string) =>
    adminRequest<AdminPage<AdminAuditEvent>>('GET', `/audit-events${query({ ...filter, cursor })}`),

  workspaceBilling: (id: string) => adminRequest<AdminWorkspaceBilling>('GET', `/workspaces/${enc(id)}/billing`),
  workspaceUsage: (id: string, period?: string) => adminRequest<AdminWorkspaceUsage>('GET', `/workspaces/${enc(id)}/usage${query({ period })}`),
  organizationBilling: (id: string) => adminRequest<AdminOrganizationBilling>('GET', `/organizations/${enc(id)}/billing`),

  demos: (status?: string, cursor?: string) => adminRequest<AdminPage<AdminDemo>>('GET', `/demos${query({ status, cursor })}`),
  demo: (id: string) => adminRequest<AdminDemo>('GET', `/demos/${enc(id)}`),
  refreshDemo: (id: string, reason: string) => adminRequest<AdminDemo>('POST', `/demos/${enc(id)}/refresh`, { reason }),

  inboundEmails: (status: string, q: string, page: number) =>
    adminRequest<InboundEmailList>('GET', `/inbound-emails${query({ status, q, page: String(page) })}`),
  inboundEmail: (id: string) => adminRequest<InboundEmailDetail>('GET', `/inbound-emails/${enc(id)}`),
  inboundConversations: (id: string, q: string) =>
    adminRequest<InboundConversation[]>('GET', `/inbound-emails/${enc(id)}/conversations${query({ q })}`),
  reactivateBounce: (id: string, reason: string, address: string) =>
    adminRequest<{ status: string }>('POST', `/webhook-events/${enc(id)}/reactivate`, { reason, address }),
  recoverInbound: (id: string, reason: string, conversationId?: string) =>
    adminRequest<{ status: string }>('POST', `/inbound-emails/${enc(id)}/recover`, { reason, conversation_id: conversationId || '' }),
  inboundAttachmentUrl: (id: string, attachmentId: string) => `${ADMIN_API_BASE}/inbound-emails/${enc(id)}/attachments/${enc(attachmentId)}`,
  emailQueue: () => adminRequest<EmailQueue>('GET', '/email-queue'),
  emailDiagnostics: () => adminRequest<EmailDiagnostics>('GET', '/email-diagnostics'),
  conversationDiagnostics: (conversationId: string) =>
    adminRequest<Record<string, unknown>>('GET', `/email-diagnostics/conversations/${enc(conversationId)}`),
  webhookEvents: (page: number, provider?: string, eventType?: string) =>
    adminRequest<EmailWebhookEventList>('GET', `/webhook-events${query({ page: String(page), per_page: '25', provider, event_type: eventType })}`),
  webhookEvent: (id: string) => adminRequest<EmailWebhookEvent>('GET', `/webhook-events/${enc(id)}`),
}
