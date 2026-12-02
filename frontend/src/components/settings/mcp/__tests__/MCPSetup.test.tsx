// @vitest-environment jsdom
import { renderToStaticMarkup } from 'react-dom/server';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it } from 'vitest';
import { queryKeys } from '@/lib/queryKeys';
import type { MCPDashboard } from '@/lib/mcpTypes';
import { MCPAccessPanel } from '../MCPAccessPanel';

it.each([
  { enforceReadOnly: true, scope: 'helpin.docs.write', access: 'Read-only' },
  { enforceReadOnly: false, scope: 'helpin.docs.read', access: 'Read-only' },
  { enforceReadOnly: false, scope: 'helpin.crm.write', access: 'Read-only' },
  { enforceReadOnly: false, scope: 'helpin.docs.write', access: 'Read & write' },
])('shows $access for Docs with $scope and enforceReadOnly=$enforceReadOnly', ({ enforceReadOnly, scope, access }) => {
  const client = new QueryClient();
  const data: MCPDashboard = {
    policy: {
      workspace_id: 'ws', enabled: true, enforce_read_only: enforceReadOnly, service_accounts_enabled: false,
      allowed_toolsets: ['docs'], allowed_scopes: [scope],
    },
    connections: [], service_principals: [], available_toolsets: ['docs'], available_scopes: [scope],
    mcp_url: '/mcp', can_manage: false, can_view_activity: false, can_use_mcp: true, platform_enabled: true,
  };
  client.setQueryData(queryKeys.mcp.dashboard('ws'), data);
  const html = renderToStaticMarkup(
    <QueryClientProvider client={client}><MCPAccessPanel workspaceId="ws" workspaceName="Test" /></QueryClientProvider>,
  );
  const page = new DOMParser().parseFromString(html, 'text/html');
  const label = Array.from(page.querySelectorAll('span')).find(el => el.textContent === 'Allowed access');
  expect(label?.nextElementSibling?.textContent?.trim()).toBe(access);
  client.clear();
});
