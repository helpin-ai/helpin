// @vitest-environment jsdom

import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { TooltipProvider } from '@/components/ui/tooltip';
import type { MCPDashboard, MCPServicePrincipal } from '@/lib/mcpTypes';

const createServicePrincipal = vi.fn();
const updateServiceAccess = vi.fn();
vi.mock('@/lib/services/mcpService', () => ({
  mcpService: {
    updateServiceAccess: (...args: unknown[]) => updateServiceAccess(...args),
    createServicePrincipal: (...args: unknown[]) => createServicePrincipal(...args),
  },
}));

import { CreateServiceAccountDialog } from '../CreateServiceAccountDialog';
import { ServiceAccountAccessDialog } from '../MCPAccessPanel';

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

  function renderDialog(dialog: ReactNode) {
    const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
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
