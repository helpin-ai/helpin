import { useInfiniteQuery, useQuery } from '@tanstack/react-query'

import { AdminApiError, adminApi, type AdminAuditFilter, type AdminPage, type AdminPermission } from '../lib/adminApi'

export const adminKeys = {
  all: ['admin'] as const,
  me: () => [...adminKeys.all, 'me'] as const,
  users: (q: string, status = '') => [...adminKeys.all, 'users', { q, status }] as const,
  user: (id: string) => [...adminKeys.all, 'user', id] as const,
  organizations: (q: string) => [...adminKeys.all, 'organizations', { q }] as const,
  organization: (id: string) => [...adminKeys.all, 'organization', id] as const,
  workspaces: (q: string) => [...adminKeys.all, 'workspaces', { q }] as const,
  workspace: (id: string) => [...adminKeys.all, 'workspace', id] as const,
  audit: (filter: AdminAuditFilter) => [...adminKeys.all, 'audit', filter] as const,
  impersonations: (activeOnly: boolean) => [...adminKeys.all, 'impersonations', { activeOnly }] as const,
  workspaceBilling: (id: string) => [...adminKeys.all, 'workspace-billing', id] as const,
  workspaceUsage: (id: string, period: string) => [...adminKeys.all, 'workspace-usage', id, period] as const,
  organizationBilling: (id: string) => [...adminKeys.all, 'organization-billing', id] as const,
  demos: (status: string) => [...adminKeys.all, 'demos', { status }] as const,
  demo: (id: string) => [...adminKeys.all, 'demo', id] as const,
  demosAvailable: () => [...adminKeys.all, 'demos-available'] as const,
  inboundEmails: (status: string, q: string, page: number) => [...adminKeys.all, 'inbound', { status, q, page }] as const,
  inboundEmail: (id: string) => [...adminKeys.all, 'inbound-email', id] as const,
  emailQueue: () => [...adminKeys.all, 'email-queue'] as const,
  emailPauses: () => [...adminKeys.all, 'email-pauses'] as const,
  emailDiagnostics: () => [...adminKeys.all, 'email-diagnostics'] as const,
  conversationDiagnostics: (id: string) => [...adminKeys.all, 'conversation-diagnostics', id] as const,
  webhookEvents: (page: number, provider: string, eventType: string) => [...adminKeys.all, 'webhooks', { page, provider, eventType }] as const,
  webhookEvent: (id: string) => [...adminKeys.all, 'webhook', id] as const,
}

export const adminMeQuery = { queryKey: adminKeys.me(), queryFn: adminApi.me, staleTime: 60_000, retry: false }

export function useAdminMe() {
  return useQuery(adminMeQuery)
}

/** useAdminCan reports whether the signed-in operator holds a permission. */
export function useAdminCan(): (permission: AdminPermission) => boolean {
  const { data: me } = useAdminMe()
  return (permission) => Boolean(me?.permissions.includes(permission))
}

/** Missing billing or demo features answer 404 with a feature code; treat that as "none". */
export function isUnavailable(error: unknown, code: string): boolean {
  return error instanceof AdminApiError && error.status === 404 && error.code === code
}

function usePagedList<T>(queryKey: readonly unknown[], fetchPage: (cursor?: string) => Promise<AdminPage<T>>) {
  const result = useInfiniteQuery({
    queryKey,
    queryFn: ({ pageParam }) => fetchPage(pageParam || undefined),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
  })
  return { ...result, rows: result.data?.pages.flatMap((page) => page.data) ?? [] }
}

export const useAdminUsers = (q: string, status = '') =>
  usePagedList(adminKeys.users(q, status), (cursor) => adminApi.users(q, cursor, status || undefined))
export const useAdminOrganizations = (q: string) =>
  usePagedList(adminKeys.organizations(q), (cursor) => adminApi.organizations(q, cursor))
export const useAdminWorkspaces = (q: string) => usePagedList(adminKeys.workspaces(q), (cursor) => adminApi.workspaces(q, cursor))
export const useAdminAuditEvents = (filter: AdminAuditFilter) =>
  usePagedList(adminKeys.audit(filter), (cursor) => adminApi.auditEvents(filter, cursor))

export const useAdminUser = (id: string) => useQuery({ queryKey: adminKeys.user(id), queryFn: () => adminApi.user(id) })
export const useAdminOrganization = (id: string) =>
  useQuery({ queryKey: adminKeys.organization(id), queryFn: () => adminApi.organization(id) })
export const useAdminWorkspace = (id: string) => useQuery({ queryKey: adminKeys.workspace(id), queryFn: () => adminApi.workspace(id) })
export const useAdminImpersonations = (activeOnly: boolean) =>
  usePagedList(adminKeys.impersonations(activeOnly), (cursor) => adminApi.impersonations(activeOnly, cursor))
export const useAdminDemos = (status: string) => usePagedList(adminKeys.demos(status), (cursor) => adminApi.demos(status || undefined, cursor))
export const useAdminDemo = (id: string) => useQuery({ queryKey: adminKeys.demo(id), queryFn: () => adminApi.demo(id) })

/** useDemosAvailable is false when demo provisioning is off on this server. */
export function useDemosAvailable(enabled: boolean) {
  return useQuery({
    queryKey: adminKeys.demosAvailable(),
    enabled,
    staleTime: 5 * 60_000,
    queryFn: () =>
      adminApi
        .demos(undefined, undefined)
        .then(() => true)
        .catch((error: unknown) => !isUnavailable(error, 'demos_unavailable')),
  })
}

export const useWorkspaceBilling = (id: string, enabled: boolean) =>
  useQuery({ queryKey: adminKeys.workspaceBilling(id), queryFn: () => adminApi.workspaceBilling(id), enabled, retry: false })
export const useWorkspaceUsage = (id: string, period: string, enabled: boolean) =>
  useQuery({ queryKey: adminKeys.workspaceUsage(id, period), queryFn: () => adminApi.workspaceUsage(id, period || undefined), enabled, retry: false })
export const useOrganizationBilling = (id: string, enabled: boolean) =>
  useQuery({ queryKey: adminKeys.organizationBilling(id), queryFn: () => adminApi.organizationBilling(id), enabled, retry: false })

export const useInboundEmails = (status: string, q: string, page: number) =>
  useQuery({ queryKey: adminKeys.inboundEmails(status, q, page), queryFn: () => adminApi.inboundEmails(status, q, page), refetchInterval: 10_000 })
export const useInboundEmail = (id: string) => useQuery({ queryKey: adminKeys.inboundEmail(id), queryFn: () => adminApi.inboundEmail(id), refetchInterval: (query) => query.state.data?.status === 'completed' ? false : 2_000 })
export const useEmailQueue = () => useQuery({ queryKey: adminKeys.emailQueue(), queryFn: adminApi.emailQueue, refetchInterval: 10_000 })
export const useEmailPauses = () => useQuery({ queryKey: adminKeys.emailPauses(), queryFn: adminApi.emailPauses, refetchInterval: 30_000 })
export const useEmailDiagnostics = () => useQuery({ queryKey: adminKeys.emailDiagnostics(), queryFn: adminApi.emailDiagnostics, refetchInterval: 15_000 })
export const useConversationDiagnostics = (id: string) =>
  useQuery({ queryKey: adminKeys.conversationDiagnostics(id), queryFn: () => adminApi.conversationDiagnostics(id), enabled: id !== '', refetchInterval: 15_000 })
export const useWebhookEvents = (page: number, provider: string, eventType: string) =>
  useQuery({
    queryKey: adminKeys.webhookEvents(page, provider, eventType),
    queryFn: () => adminApi.webhookEvents(page, provider || undefined, eventType || undefined),
  })
export const useWebhookEvent = (id: string) => useQuery({ queryKey: adminKeys.webhookEvent(id), queryFn: () => adminApi.webhookEvent(id) })
