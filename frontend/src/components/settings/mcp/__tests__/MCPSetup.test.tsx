// @vitest-environment jsdom
import { renderToStaticMarkup } from 'react-dom/server';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { queryKeys } from '@/lib/queryKeys';
import type { MCPDashboard } from '@/lib/mcpTypes';
import { MCPAccessPanel } from '../MCPAccessPanel';

const scopes = ['helpin.docs.read', 'helpin.docs.publish', 'helpin.support.reply', 'helpin.agents.run'];
const dashboard: MCPDashboard = {
  policy: {
    workspace_id: 'ws', enabled: true, service_accounts_enabled: true, enforce_read_only: false,
    allowed_toolsets: ['docs', 'support', 'agents'], allowed_scopes: scopes,
  },
  connections: [], service_principals: [], available_toolsets: ['docs', 'support', 'agents'], available_scopes: scopes,
  mcp_url: '/mcp', can_manage: false, can_view_activity: false, can_use_mcp: true, platform_enabled: true,
};

function summary(data: MCPDashboard) {
  const client = new QueryClient();
  client.setQueryData(queryKeys.mcp.dashboard('ws'), data);
  const html = renderToStaticMarkup(
    <QueryClientProvider client={client}><TooltipProvider><MCPAccessPanel workspaceId="ws" workspaceName="Test" /></TooltipProvider></QueryClientProvider>,
  );
  const page = new DOMParser().parseFromString(html, 'text/html');
  client.clear();
  return (label: string) => Array.from(page.querySelectorAll('span'))
    .find(el => el.textContent === label)?.nextElementSibling?.textContent?.trim();
}

it.each([
  { enforceReadOnly: true, scope: 'helpin.docs.write', access: 'Read-only' },
  { enforceReadOnly: false, scope: 'helpin.docs.read', access: 'Read-only' },
  { enforceReadOnly: false, scope: 'helpin.crm.write', access: 'Read-only' },
  { enforceReadOnly: false, scope: 'helpin.docs.write', access: 'Read & write' },
])('shows $access for Docs with $scope and enforceReadOnly=$enforceReadOnly', ({ enforceReadOnly, scope, access }) => {
  const allowedScopes = ['helpin.docs.read', scope];
  const row = summary({ ...dashboard, available_scopes: allowedScopes, policy: { ...dashboard.policy,
    allowed_toolsets: ['docs'], allowed_scopes: allowedScopes, enforce_read_only: enforceReadOnly } });
  expect(row('Allowed access')).toBe(access);
});

it('distinguishes workspace policy from deployment and individual role restrictions', () => {
  const row = summary({ ...dashboard, service_tokens_enabled: false,
    service_account_scope_restrictions: { 'helpin.docs.publish': 'actor_access', 'helpin.agents.run': 'deployment' },
    policy: { ...dashboard.policy, allowed_toolsets: ['docs', 'agents'] } });
  expect(row('API and MCP connections')).toBe('Enabled');
  expect(row('Service accounts')).toBe('Off');
  expect(row('Reply to conversations')).toBe('Off');
  expect(row('Publish to Help Center')).toBe('Allowed');
  expect(row('Run agents')).toBe('Unavailable');
});

it('reports sensitive writes as off under read-only access or a paused connection policy', () => {
  for (const enabled of [true, false]) {
    const row = summary({ ...dashboard, can_use_mcp: enabled, policy: { ...dashboard.policy, enabled, enforce_read_only: enabled } });
    expect(row('Service accounts')).toBe(enabled ? 'Enabled' : 'Off');
    expect(row('Allowed access')).toBe(enabled ? 'Read-only' : 'Off');
    for (const action of ['Reply to conversations', 'Publish to Help Center', 'Run agents']) {
      expect(row(action)).toBe('Off');
    }
  }
});
