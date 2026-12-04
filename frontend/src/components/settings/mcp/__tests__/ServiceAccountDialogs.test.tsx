// @vitest-environment jsdom

import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ConfirmProvider } from '@/components/ui/confirm-dialog';
import { queryKeys } from '@/lib/queryKeys';
import { TooltipProvider } from '@/components/ui/tooltip';
import type { MCPDashboard, MCPServicePrincipal } from '@/lib/mcpTypes';

const getDashboard = vi.fn();
const updatePolicy = vi.fn();
const listServiceTokens = vi.fn();
const createServicePrincipal = vi.fn();
const updateServiceAccess = vi.fn();
vi.mock('@/lib/services/mcpService', () => ({
  mcpService: {
    getDashboard: (...args: unknown[]) => getDashboard(...args),
    updatePolicy: (...args: unknown[]) => updatePolicy(...args),
    listServiceTokens: (...args: unknown[]) => listServiceTokens(...args),
    updateServiceAccess: (...args: unknown[]) => updateServiceAccess(...args),
    createServicePrincipal: (...args: unknown[]) => createServicePrincipal(...args),
  },
}));

import { CreateServiceAccountDialog } from '../CreateServiceAccountDialog';
import { MCPAccessPanel, ServiceAccountAccessDialog } from '../MCPAccessPanel';

function dashboard(policy: Partial<MCPDashboard['policy']> = {}): MCPDashboard {
  return {
    policy: {
      workspace_id: 'ws-1',
      enabled: true,
      enforce_read_only: false,
      service_accounts_enabled: true,
      allowed_toolsets: ['context', 'crm'],
      allowed_scopes: ['helpin.context.read', 'helpin.crm.read', 'helpin.crm.write'],
      ...policy,
    },
    connections: [],
    service_principals: [],
    available_toolsets: ['context', 'crm'],
    available_scopes: ['helpin.context.read', 'helpin.crm.read', 'helpin.crm.write'],
    mcp_url: 'https://mcp.example.com/mcp',
    can_manage: true,
    can_view_activity: true,
    can_use_mcp: true,
    platform_enabled: true,
    service_tokens_enabled: true,
  } as MCPDashboard;
}

describe('Service account dialogs', () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
    updatePolicy.mockReset().mockResolvedValue({ data: null, error: null });
    updateServiceAccess.mockReset();
    updateServiceAccess.mockResolvedValue({ data: null, error: null });
    createServicePrincipal.mockReset();
    createServicePrincipal.mockResolvedValue({ data: { principal: { id: 'sp-1' }, secret: { token: 'secret' } }, error: null });
  });

  afterEach(() => {
    act(() => root.unmount());
    vi.unstubAllGlobals();
    container.remove();
    document.body.innerHTML = '';
  });

  function renderDialog(dialog: ReactNode, client = new QueryClient({ defaultOptions: { mutations: { retry: false } } })) {
    act(() => root.render(
      <QueryClientProvider client={client}>
        <TooltipProvider>{dialog}</TooltipProvider>
      </QueryClientProvider>,
    ));
  }

  function render(data: MCPDashboard) {
    renderDialog(<CreateServiceAccountDialog onOpenChange={vi.fn()} workspaceId="ws-1" dashboard={data} onSecret={vi.fn()} />);
  }

  function typeName(value: string) {
    const input = document.querySelector<HTMLInputElement>('#service-name')!;
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
    act(() => {
      setter.call(input, value);
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
  }

  async function clickCreate() {
    const button = Array.from(document.querySelectorAll('button')).find((element) => element.textContent === 'Create service account')!;
    await act(async () => {
      button.click();
    });
  }

  const control = (scope: string) => document.getElementById('helpin.' + scope) as HTMLButtonElement;
  const click = (scope: string) => act(() => control(scope).click());

  it('preselects permitted routine scopes and keeps blocked modules visible', async () => {
    render(dashboard());
    expect(control('crm.write').getAttribute('aria-checked')).toBe('true');
    expect(control('agents.read').disabled).toBe(true);
    typeName('Lead import');
    await clickCreate();
    expect(createServicePrincipal).toHaveBeenCalledWith('ws-1', expect.objectContaining({
      name: 'Lead import', read_only: false, toolsets: ['crm', 'context'],
      scopes: ['helpin.crm.read', 'helpin.crm.write', 'helpin.context.read'],
    }));
  });

  it('submits only read scopes under a read-only policy', async () => {
    render(dashboard({ enforce_read_only: true }));
    expect(control('crm.write').disabled).toBe(true);
    expect(document.body.textContent).toContain('Workspace access is read-only');
    typeName('Reporting');
    await clickCreate();
    expect(createServicePrincipal).toHaveBeenCalledWith('ws-1', expect.objectContaining({
      read_only: true, scopes: ['helpin.crm.read', 'helpin.context.read'],
    }));
  });

  it('clears only that area when read access is switched off', async () => {
    render(dashboard());
    click('crm.read');
    expect(control('crm.write').getAttribute('aria-checked')).toBe('false');
    typeName('Workspace lookup');
    await clickCreate();
    expect(createServicePrincipal).toHaveBeenCalledWith('ws-1', expect.objectContaining({
      read_only: true, toolsets: ['context'], scopes: ['helpin.context.read'],
    }));
  });

  it('allows replies independently of organizing, and requires opt-in for publishing and runs', async () => {
    const data = dashboard();
    const toolsets = ['support', 'docs', 'agents'];
    const scopes = ['support.read', 'support.write', 'support.reply', 'docs.read', 'docs.publish', 'agents.read', 'agents.run'].map(s => 'helpin.' + s);
    render({ ...data, available_scopes: scopes, available_toolsets: toolsets,
      policy: { ...data.policy, allowed_scopes: scopes, allowed_toolsets: toolsets } });
    for (const scope of ['support.reply', 'docs.publish', 'agents.run']) {
      expect(control(scope).disabled).toBe(false);
      expect(control(scope).getAttribute('aria-checked')).toBe('false');
    }
    click('support.write');
    click('support.reply');
    typeName('Replies');
    await clickCreate();
    expect(createServicePrincipal).toHaveBeenCalledWith('ws-1', expect.objectContaining({
      read_only: false, toolsets, scopes: ['helpin.support.read', 'helpin.support.reply', 'helpin.docs.read', 'helpin.agents.read'],
    }));
  });

  it('shows server restrictions even when the policy permits the scope', async () => {
    render({ ...dashboard(), service_account_scope_restrictions: { 'helpin.crm.write': 'actor_access' } });
    expect(control('crm.write').disabled).toBe(true);
    expect(document.body.textContent).toContain('Your workspace role or module access restricts this action');
    typeName('Restricted access');
    await clickCreate();
    expect(createServicePrincipal).toHaveBeenCalledWith('ws-1', expect.objectContaining({
      read_only: true, scopes: ['helpin.crm.read', 'helpin.context.read'],
    }));
  });

  it('filters a changed policy before submitting the open dialog', async () => {
    const data = dashboard();
    render(data);
    click('context.read');
    render({ ...data, policy: { ...data.policy, allowed_toolsets: ['context'] } });
    typeName('No grants');
    expect(control('crm.read').disabled).toBe(true);
    expect(document.body.textContent).toContain('Disabled under Permissions → Allowed product areas');
    await clickCreate();
    expect(createServicePrincipal).not.toHaveBeenCalled();
  });

  const account: MCPServicePrincipal = {
    id: 'sp-1', workspace_id: 'ws-1', name: 'Reports', actor_user_id: 'user-1', created_by: 'user-1',
    created_at: '', updated_at: '', status: 'active', read_only: true, toolsets: ['crm'], scopes: ['helpin.crm.read'],
  };
  const button = (label: string) => Array.from(document.querySelectorAll('button')).find((item) => item.textContent === label);

  function openPanelTab(data: MCPDashboard, tab: string) {
    const client = new QueryClient();
    client.setQueryData(queryKeys.mcp.dashboard('ws-1'), data);
    getDashboard.mockResolvedValue({ data, error: null });
    renderDialog(<ConfirmProvider><MCPAccessPanel workspaceId="ws-1" workspaceName="Test" /></ConfirmProvider>, client);
    act(() => button(tab)!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true })));
  }

  async function tooltip(trigger: HTMLElement) {
    await act(async () => trigger.focus());
    return document.getElementById(trigger.getAttribute('aria-describedby')!)?.textContent;
  }

  it('explains unmet requirements on the disabled create button', async () => {
    render(dashboard());
    const trigger = button('Create service account')!.parentElement!;
    expect(await tooltip(trigger)).toBe('Enter an account name.');
    click('crm.read');
    click('context.read');
    expect(await tooltip(trigger)).toBe('Enter a name and select at least one permission.');
    typeName('Reporting');
    expect(await tooltip(trigger)).toBe('Select at least one permission.');
    click('context.read');
    expect(button('Create service account')!.disabled).toBe(false);
  });

  it('pauses dependent switches and preserves their saved settings when connections are turned off', async () => {
    openPanelTab(dashboard(), 'Permissions');
    act(() => container.querySelector<HTMLButtonElement>('section button[aria-expanded]')!.click());
    const toggle = (label: string) => container.querySelector<HTMLButtonElement>(`[role="switch"][aria-label="${label}"]`)!;
    act(() => toggle('Allow API and MCP connections').click());
    for (const label of ['Allow service accounts', 'Allow writes']) {
      expect(toggle(label).disabled).toBe(true);
      expect(toggle(label).getAttribute('aria-checked')).toBe('false');
      expect(document.getElementById(toggle(label).getAttribute('aria-describedby')!)?.textContent).toContain('connections first');
    }
    act(() => toggle('Allow API and MCP connections').click());
    expect(toggle('Allow service accounts').getAttribute('aria-checked')).toBe('true');
    act(() => toggle('Allow API and MCP connections').click());
    act(() => button('Save permissions')!.click());
    await act(async () => button('Cancel')!.click());
    expect(updatePolicy).not.toHaveBeenCalled();
    act(() => button('Save permissions')!.click());
    await act(async () => button('Save and turn off connections')!.click());
    expect(updatePolicy).toHaveBeenCalledWith('ws-1', expect.objectContaining({ enabled: false, service_accounts_enabled: true, enforce_read_only: false }));
  });

  it('confirms the impact of switching off service accounts before saving', async () => {
    openPanelTab(dashboard(), 'Permissions');
    act(() => container.querySelector<HTMLButtonElement>('section button[aria-expanded]')!.click());
    const toggle = document.querySelector<HTMLButtonElement>('[role="switch"][aria-label="Allow service accounts"]')!;
    act(() => toggle.click());
    act(() => button('Save permissions')!.click());
    expect(document.querySelector('[role="alertdialog"]')?.textContent).toContain('Existing tokens will stop working');
    await act(async () => button('Cancel')!.click());
    expect(updatePolicy).not.toHaveBeenCalled();
    act(() => button('Save permissions')!.click());
    await act(async () => button('Save and turn off service accounts')!.click());
    expect(updatePolicy).toHaveBeenCalledWith('ws-1', expect.objectContaining({ service_accounts_enabled: false }));
  });

  it('enables service accounts without a shutdown warning', async () => {
    openPanelTab(dashboard({ service_accounts_enabled: false }), 'Permissions');
    act(() => container.querySelector<HTMLButtonElement>('section button[aria-expanded]')!.click());
    act(() => document.querySelector<HTMLButtonElement>('[aria-label="Allow service accounts"]')!.click());
    await act(async () => button('Save permissions')!.click());
    expect(updatePolicy).toHaveBeenCalledWith('ws-1', expect.objectContaining({ service_accounts_enabled: true }));
    expect(document.querySelector('[role="alertdialog"]')).toBeNull();
  });

  it.each([true, false])('explains each status with workspace access enabled = %s', async (enabled) => {
    const data = dashboard({ service_accounts_enabled: enabled });
    const expires_at = '2020-01-01T00:00:00Z';
    data.service_principals = [account, { ...account, id: 'expired', expires_at }, { ...account, id: 'revoked', status: 'revoked', expires_at }];
    openPanelTab(data, 'Service accounts');
    const reason = 'Turn on “Allow service accounts” under Permissions.';
    const liveStatus = enabled ? 'Active' : 'Paused';
    const create = button('Create service account')!;
    expect(create.disabled).toBe(!enabled);
    if (!enabled) expect(await tooltip(create.parentElement!)).toBe(reason);
    const badges = Array.from(container.querySelectorAll<HTMLElement>('tbody td:nth-child(5) [data-slot="tooltip-trigger"]'));
    expect(badges.map(el => el.textContent)).toEqual([liveStatus, 'Expired', 'Revoked']);
    expect(await tooltip(badges[0])).toBe(enabled ? 'Ready to use with a valid token.' : reason);
    expect(await tooltip(badges[1])).toContain('account expired');
    expect(await tooltip(badges[2])).toContain('account was revoked');

    const token = { service_principal_id: account.id, created_at: expires_at };
    listServiceTokens.mockResolvedValue({ data: [
      { ...token, id: 'one' }, { ...token, id: 'two', expires_at }, { ...token, id: 'three', revoked_at: expires_at },
    ], error: null });
    await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="Manage tokens for Reports"]')!.click());
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
    const tokenBadges = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"] tbody td:nth-child(4) [data-slot="tooltip-trigger"]'));
    expect(tokenBadges.map(el => el.textContent)).toEqual([liveStatus, 'Expired', 'Revoked']);
    expect(await tooltip(tokenBadges[0])).toBe(enabled ? 'Ready to use.' : reason);
    expect(await tooltip(tokenBadges[1])).toContain('expiration date');
    expect(await tooltip(tokenBadges[2])).toContain('permanently revoked');
    expect(document.querySelector('[role="dialog"] button[aria-label^="Revoke token"]')).toBeTruthy();
  });

  it('edits the stored grant without adding other policy defaults', async () => {
    renderDialog(<ServiceAccountAccessDialog workspaceId="ws-1" dashboard={dashboard()} principal={account} onClose={vi.fn()} />);
    expect(control('crm.read').disabled).toBe(true);
    expect(control('crm.read').getAttribute('aria-checked')).toBe('true');
    expect(control('crm.write').getAttribute('aria-checked')).toBe('false');
    expect(document.body.textContent).not.toContain('Access summary');
    act(() => button('Edit access')!.click());
    click('crm.write');
    await act(async () => button('Save access')!.click());
    expect(updateServiceAccess).toHaveBeenCalledWith('ws-1', 'sp-1', {
      toolsets: ['crm'], scopes: ['helpin.crm.read', 'helpin.crm.write'], read_only: false,
    });
  });

  it('attaches the bulk import explanation to the edit permission name', () => {
    render(dashboard());
    expect(document.querySelector('[role="group"][aria-labelledby="area-crm"] h4')?.textContent).toBe('CRM');
    const trigger = button('Edit records')!;
    const hint = document.getElementById(trigger.getAttribute('aria-describedby')!);
    expect(hint?.textContent).toContain('bulk imports');
    expect(hint?.classList.contains('sr-only')).toBe(true);
    act(() => trigger.click());
    expect(document.querySelector('[role="tooltip"]')?.textContent).toContain('bulk imports');
    expect(document.body.textContent).not.toContain('Access summary');
  });

  it('can remove a saved permission that is now blocked without adding an inactive scope', async () => {
    const data = dashboard({ allowed_scopes: ['helpin.crm.read', 'helpin.context.read'] });
    renderDialog(<ServiceAccountAccessDialog workspaceId="ws-1" dashboard={data}
      principal={{ ...account, read_only: false, scopes: ['helpin.crm.read', 'helpin.crm.write', 'helpin.context.read'] }} onClose={vi.fn()} />);
    act(() => button('Edit access')!.click());
    expect(control('context.read').getAttribute('aria-checked')).toBe('false');
    click('crm.write');
    expect(control('crm.write').disabled).toBe(true);
    await act(async () => button('Save access')!.click());
    expect(updateServiceAccess).toHaveBeenCalledWith('ws-1', 'sp-1', {
      toolsets: ['crm'], scopes: ['helpin.crm.read'], read_only: true,
    });
  });

  it('shows a revoked grant including scopes removed from workspace policy', () => {
    const revoked = { ...account, status: 'revoked' as const };
    renderDialog(<ServiceAccountAccessDialog workspaceId="ws-1" dashboard={dashboard({ allowed_scopes: [] })} principal={revoked} onClose={vi.fn()} />);
    expect(control('crm.read').getAttribute('aria-checked')).toBe('true');
    expect(control('crm.read').disabled).toBe(true);
    expect(button('Edit access')).toBeUndefined();
  });
});
