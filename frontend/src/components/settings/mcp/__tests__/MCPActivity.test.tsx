// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import { MCPAccessPanel } from '../MCPAccessPanel';
import { mcpService } from '@/lib/services/mcpService';
import { queryKeys } from '@/lib/queryKeys';
import type { MCPAuditEvent, MCPDashboard } from '@/lib/mcpTypes';

it('shows route and actor independently and refreshes usage on opening Service accounts', async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const client = new QueryClient();
  const data: MCPDashboard = {
    policy: { workspace_id: 'ws', enabled: true, service_accounts_enabled: true, enforce_read_only: true, allowed_scopes: [], allowed_toolsets: [] },
    connections: [], service_principals: [], available_scopes: [], available_toolsets: [],
    mcp_url: '/mcp', can_manage: true, can_view_activity: true, can_use_mcp: true, platform_enabled: true,
  };
  const time = new Date().toISOString();
  const base: MCPAuditEvent = {
    id: 'tool', workspace_id: 'ws', service_principal_id: 'account', client_name: 'Reporting',
    event_type: 'tool.call', tool_name: 'get_current_context', used_by: 'Reporting', outcome: 'success', created_at: time,
  };
  client.setQueryData(queryKeys.mcp.dashboard('ws'), data);
  client.setQueryData(queryKeys.mcp.activity('ws'), [
    { ...base, access_route: 'rest', request_client: 'CLI' },
    { ...base, id: 'mcp', access_route: 'mcp' },
    { ...base, id: 'legacy' },
    { ...base, id: 'refresh', service_principal_id: undefined, tool_name: undefined, event_type: 'token.refreshed', client_name: 'ChatGPT', used_by: 'Alex' },
  ]);
  const refresh = vi.spyOn(mcpService, 'getDashboard').mockResolvedValue({ data, error: null });
  const container = document.createElement('div');
  document.body.appendChild(container);
  const root = createRoot(container);
  function openTab(name: string) {
    const tab = Array.from(container.querySelectorAll('button[role=tab]')).find(el => el.textContent === name);
    expect(tab).toBeDefined();
    act(() => { tab!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true })); });
  }
  try {
    act(() => root.render(<QueryClientProvider client={client}><MCPAccessPanel workspaceId="ws" workspaceName="Test" /></QueryClientProvider>));
    openTab('Activity');
    const rows = Array.from(container.querySelectorAll('tbody tr'), row => Array.from(row.querySelectorAll('td'), cell => cell.textContent));
    expect(rows.map(row => row.slice(0, 3))).toEqual([
      ['get_current_context', 'CLI via REST API', 'Reporting'],
      ['get_current_context', 'MCP', 'Reporting'],
      ['get_current_context', 'Route unknown', 'Reporting'],
      ['Token refreshed', 'ChatGPT via OAuth', 'Alex'],
    ]);
    openTab('Service accounts');
    expect(refresh).toHaveBeenCalledWith('ws');
  } finally {
    await act(async () => root.unmount());
    container.remove();
    client.clear();
    refresh.mockRestore();
  }
});
