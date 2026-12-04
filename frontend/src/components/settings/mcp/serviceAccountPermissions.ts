import { hasMCPWriteScope, isMCPWriteScope, MCP_DOCS_PUBLISH_SCOPE, MCP_SUPPORT_REPLY_SCOPE } from '@/lib/mcpPolicy';
import type { MCPDashboard, MCPServicePrincipal } from '@/lib/mcpTypes';

type Permission = { scope: string; label: string; sensitive?: boolean; hint?: string };
type Area = { toolset: string; label: string; permissions: Permission[] };

const areas: Area[] = [
  { toolset: 'support', label: 'Support', permissions: [
    { scope: 'helpin.support.read', label: 'Read conversations' },
    { scope: 'helpin.support.write', label: 'Organize conversations' },
    { scope: MCP_SUPPORT_REPLY_SCOPE, label: 'Reply to conversations', sensitive: true, hint: 'Reply to customers and start conversations.' },
  ] },
  { toolset: 'docs', label: 'Docs', permissions: [
    { scope: 'helpin.docs.read', label: 'Read documents' },
    { scope: 'helpin.docs.write', label: 'Edit documents' },
    { scope: MCP_DOCS_PUBLISH_SCOPE, label: 'Publish to Help Center', sensitive: true, hint: 'Publish and unpublish Help Center content.' },
  ] },
  { toolset: 'crm', label: 'CRM', permissions: [
    { scope: 'helpin.crm.read', label: 'Read records' },
    { scope: 'helpin.crm.write', label: 'Edit records', hint: 'Editing includes bulk imports and deal stage changes.' },
  ] },
  { toolset: 'pm', label: 'Projects & tasks', permissions: [
    { scope: 'helpin.pm.read', label: 'Read project work' },
    { scope: 'helpin.pm.write', label: 'Edit project work', hint: 'Editing includes assignments, status changes, and archiving.' },
  ] },
  { toolset: 'agents', label: 'Helpin Agents', permissions: [
    { scope: 'helpin.agents.read', label: 'Read agents and runs' },
    { scope: 'helpin.agents.run', label: 'Run agents', sensitive: true, hint: 'Start and cancel agent runs.' },
  ] },
  { toolset: 'context', label: 'Workspace context', permissions: [
    { scope: 'helpin.context.read', label: 'Read workspace details' },
  ] },
];

export const sensitiveActions = areas.flatMap(area => area.permissions
  .filter(permission => permission.sensitive)
  .map(permission => ({ toolset: area.toolset, scope: permission.scope, label: permission.label })));

function areaRestriction({ toolset }: Area, dashboard: MCPDashboard) {
  if (!dashboard.available_toolsets.includes(toolset)) return 'Unavailable on this deployment.';
  if (!dashboard.policy.allowed_toolsets.includes(toolset)) return 'Disabled under Permissions → Allowed product areas.';
}

function scopeRestriction(scope: string, dashboard: MCPDashboard) {
  const restriction = dashboard.service_account_scope_restrictions?.[scope];
  if (restriction === 'actor_access') return 'Your workspace role or module access restricts this action.';
  if (restriction === 'deployment' || !dashboard.available_scopes.includes(scope)) return 'Unavailable on this deployment.';
  if (dashboard.policy.enforce_read_only && isMCPWriteScope(scope)) return 'Workspace access is read-only.';
  if (!dashboard.policy.allowed_scopes.includes(scope)) return 'Disabled under Permissions → Allowed OAuth scopes.';
}

export function permissionGroups(dashboard: MCPDashboard) {
  return areas.map(area => ({
    ...area,
    permissions: area.permissions.map(permission => ({
      ...permission,
      restriction: areaRestriction(area, dashboard) || scopeRestriction(permission.scope, dashboard),
    })),
  }));
}

export type PermissionGroup = ReturnType<typeof permissionGroups>[number];

export function savedPermissions(account: MCPServicePrincipal) {
  return account.scopes.filter(scope =>
    account.toolsets.includes(scope.split('.')[1]) && !(account.read_only && isMCPWriteScope(scope)));
}

export function changePermission(current: string[], group: PermissionGroup, scope: string, checked: boolean) {
  const read = group.permissions.find(permission => !isMCPWriteScope(permission.scope) && !permission.restriction);
  if (checked) return Array.from(new Set([...current, ...(read ? [read.scope] : []), scope]));
  if (!isMCPWriteScope(scope)) return current.filter(value => !group.permissions.some(option => option.scope === value));
  return current.filter(value => value !== scope);
}

export function accessGrant(scopes: string[]) {
  return { scopes, toolsets: Array.from(new Set(scopes.map(scope => scope.split('.')[1]))), read_only: !hasMCPWriteScope(scopes) };
}
