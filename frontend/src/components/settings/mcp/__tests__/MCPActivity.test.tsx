// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import { MCPAccessPanel } from '../MCPAccessPanel';
import { mcpService } from '@/lib/services/mcpService';
import { TooltipProvider } from '@/components/ui/tooltip';
import { queryKeys } from '@/lib/queryKeys';
import type { MCPAuditEvent, MCPDashboard } from '@/lib/mcpTypes';

it('filters recent activity and opens Permissions with every section collapsed', async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  const scroll = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollIntoView');
  HTMLElement.prototype.scrollIntoView = vi.fn();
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
    { ...base, id: 'legacy', outcome: 'denied' },
    { ...base, id: 'refresh', outcome: 'error', service_principal_id: undefined, tool_name: undefined, event_type: 'token.refreshed', client_name: 'ChatGPT', used_by: 'Alex' },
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
  async function pick(label: string, value: string) {
    const trigger = container.querySelector<HTMLButtonElement>(`[aria-label^="${label}:"]`)!;
    await act(async () => trigger.click());
    const options = Array.from(document.querySelectorAll<HTMLElement>('[cmdk-item]'));
    const option = options.find(item => item.getAttribute('aria-label')?.toLowerCase() === value.toLowerCase());
    expect(option, `Missing ${value} in ${label}`).toBeDefined();
    await act(async () => option!.click());
    await act(async () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })));
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
  }
  function search(value: string) {
    const input = container.querySelector<HTMLInputElement>('[aria-label="Search activity"]')!;
    act(() => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
  }
  try {
    act(() => root.render(<QueryClientProvider client={client}><TooltipProvider><MCPAccessPanel workspaceId="ws" workspaceName="Test" /></TooltipProvider></QueryClientProvider>));
    expect(Array.from(container.querySelectorAll('[role=tab]')).at(-1)?.textContent).toBe('Activity');
    openTab('Permissions');
    const sections = () => Array.from(container.querySelectorAll<HTMLButtonElement>('section button[aria-expanded]'));
    expect(sections().map(el => el.getAttribute('aria-expanded'))).toEqual(['false', 'false', 'false']);
    act(() => sections()[0].click());
    expect(sections()[0].getAttribute('aria-expanded')).toBe('true');
    openTab('Activity');
    openTab('Permissions');
    expect(sections().every(el => el.getAttribute('aria-expanded') === 'false')).toBe(true);
    openTab('Activity');
    const rows = Array.from(container.querySelectorAll('tbody tr'), row => Array.from(row.querySelectorAll('td'), cell => cell.textContent));
    expect(rows.map(row => row.slice(0, 3))).toEqual([
      ['get_current_context', 'CLI via REST API', 'Reporting'],
      ['get_current_context', 'MCP', 'Reporting'],
      ['get_current_context', 'Route unknown', 'Reporting'],
      ['Token refreshed', 'ChatGPT via OAuth', 'Alex'],
    ]);
    const count = () => container.querySelectorAll('tbody tr').length;
    await pick('Used by', 'Reporting');
    expect(count()).toBe(3);
    await pick('Route', 'Route unknown');
    expect(count()).toBe(1);
    await pick('Outcome', 'success');
    expect(container.textContent).toContain('No matching activity');
    await pick('Outcome', 'denied');
    expect(count()).toBe(1);
    act(() => Array.from(container.querySelectorAll('button')).find(el => el.textContent === 'Clear filters')!.click());
    expect(count()).toBe(4);
    search('chatGPT');
    expect(count()).toBe(1);
    expect(container.querySelector('tbody')?.textContent).toContain('Alex');
    openTab('Service accounts');
    expect(refresh).toHaveBeenCalledWith('ws');
  } finally {
    await act(async () => root.unmount());
    container.remove();
    client.clear();
    refresh.mockRestore();
    vi.unstubAllGlobals();
    if (scroll) Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', scroll);
    else Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
  }
});
