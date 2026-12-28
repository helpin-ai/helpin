import { billingEnabled, systemStatusEnabled } from '@edition/config';
import { describe, expect, it } from 'vitest';
import { getSettingsSidebarGroups, SETTINGS_ROUTE_SECTIONS } from '../settingsSections';

function visibleSectionIDs(canManageSettings: boolean) {
  return getSettingsSidebarGroups(canManageSettings).flatMap((group) =>
    group.sections.map((section) => section.id),
  );
}

describe('getSettingsSidebarGroups', () => {
  it('lists Email delivery once under Workspace for administrators of enabled email modules', () => {
    const groups = (permissions: string[], modules: ('crm' | 'support')[]) =>
      getSettingsSidebarGroups(true, new Set(permissions), modules)
        .filter(group => group.sections.some(section => section.id === 'email-delivery'))
        .map(group => group.label);
    expect(groups(['crm.admin'], ['crm'])).toEqual(['Workspace']);
    expect(groups(['support.admin'], ['support'])).toEqual(['Workspace']);
    expect(groups(['support.admin', 'crm.admin'], ['support', 'crm'])).toEqual(['Workspace']);
    expect(groups(['crm.admin'], ['support'])).toEqual([]);
    expect(groups(['support.admin'], ['crm'])).toEqual([]);
    expect(groups(['support.edit', 'crm.edit'], ['support', 'crm'])).toEqual([]);
  });

  it('shows global translation settings to support administrators', () => {
    const ids = (permissions: string[]) => getSettingsSidebarGroups(true, new Set(permissions), ['support']).flatMap(group => group.sections.map(section => section.id));
    expect(ids(['support.admin'])).toContain('support-translation');
    expect(ids(['support.edit', 'settings.read'])).not.toContain('support-translation');
  });
  it('omits disabled modules from the Community settings home and search source', () => {
    const groups = getSettingsSidebarGroups(true, new Set(['settings.read', 'workspace.read']), ['support', 'docs', 'agents']);
    const ids = groups.flatMap(group => group.sections.map(section => section.id));
    expect(ids).toEqual(expect.arrayContaining(['chat-general', 'helpcenter', 'ai']));
    expect(ids).not.toContain('workflows');
    expect(ids).not.toContain('automations');
    expect(ids.some(id => id.startsWith('crm-'))).toBe(false);
    expect(groups.every(group => group.sections.length > 0)).toBe(true);
  });
  it.skipIf(billingEnabled)('omits billing in community workspaces', () => {
    expect(SETTINGS_ROUTE_SECTIONS.map(section => section.id)).not.toContain('billing');
    expect(visibleSectionIDs(true)).not.toContain('billing');
    expect(visibleSectionIDs(false)).not.toContain('billing');
  });
  it.skipIf(!billingEnabled)('shows billing even when workspace settings management is unavailable', () => {
    expect(visibleSectionIDs(false)).toContain('billing');
  });

  it.skipIf(!billingEnabled)('keeps billing separate from workspace settings', () => {
    const workspaceGroup = getSettingsSidebarGroups(false).find((group) => group.label === 'Workspace');

    expect(workspaceGroup?.sections.map((section) => section.id)).not.toContain('billing');
    expect(getSettingsSidebarGroups(false)[0]).toMatchObject({ label: 'Billing', sections: [expect.objectContaining({ id: 'billing' })] });
  });

  it('still hides settings-admin-only sections without workspace settings management', () => {
    expect(visibleSectionIDs(false)).not.toContain('command-intents');
  });

  it('groups MCP and repositories under Integrations', () => {
    const workspaceGroup = getSettingsSidebarGroups(true, new Set(['workspace.read', 'settings.read', 'module_access.manage']))
      .find((group) => group.label === 'Integrations & data');

    const sections = workspaceGroup?.sections.map((section) => section.id) ?? [];
    expect(sections).toContain('mcp');
    expect(sections.indexOf('external-tools')).toBe(sections.indexOf('repositories') + 1);
    expect(sections.indexOf('external-agents')).toBe(sections.indexOf('external-tools') + 1);
    expect(sections.indexOf('mcp')).toBe(sections.indexOf('external-agents') + 1);
  });

  it('labels the inbound workspace surface API & MCP access', () => {
    expect(SETTINGS_ROUTE_SECTIONS.find((section) => section.id === 'mcp')).toMatchObject({
      label: 'API & MCP access',
      description: 'Connect MCP clients and API service accounts to Helpin and control their workspace access.',
    });
  });

  it('hides MCP without workspace read permission', () => {
    const sections = getSettingsSidebarGroups(true, new Set(['module_access.manage']))
      .flatMap((group) => group.sections.map((section) => section.id));

    expect(sections).not.toContain('mcp');
  });

  it.each([
    [['pm'], true, [], true],
    [['support'], true, [], true],
    [['pm'], false, ['settings.read'], false],
    [['support'], false, ['support.admin'], true],
    [['pm'], false, ['support.admin'], false],
    [['agents'], false, ['settings.read'], true],
    [['agents'], true, [], false],
    [['docs'], true, ['settings.read'], false],
  ] as const)('shows External tools only with an available tab (%j, manage %s, permissions %j)', (modules, manage, permissions, visible) => {
    const ids = getSettingsSidebarGroups(manage, new Set(permissions), modules).flatMap(group => group.sections.map(section => section.id));
    expect(ids.includes('external-tools')).toBe(visible);
  });

  it('exposes external agents only with settings read permission, in the agents module', () => {
    const withoutSettingsRead = getSettingsSidebarGroups(true, new Set(['workspace.read']))
      .flatMap((group) => group.sections.map((section) => section.id));
    const withSettingsRead = getSettingsSidebarGroups(true, new Set(['workspace.read', 'settings.read']))
      .flatMap((group) => group.sections.map((section) => section.id));
    const withoutAgentsModule = getSettingsSidebarGroups(true, new Set(['workspace.read', 'settings.read']), ['pm'])
      .flatMap((group) => group.sections.map((section) => section.id));

    expect(withoutSettingsRead).not.toContain('external-agents');
    expect(withSettingsRead).toContain('external-agents');
    expect(withoutAgentsModule).not.toContain('external-agents');
    expect(SETTINGS_ROUTE_SECTIONS.find((section) => section.id === 'external-agents')).toMatchObject({
      label: 'External agents',
      group: 'Integrations & data',
    });
  });

  it('puts inbox, widget, portal, SLA, field, channel and webhook settings before AI assistant', () => {
    const supportGroup = getSettingsSidebarGroups(true, new Set(['support.admin'])).find((group) => group.label === 'Support');

    expect(supportGroup?.sections.map((section) => section.id).slice(0, 8)).toEqual([
      'inboxes-routing',
      'chat-general',
      'customer-portal',
      'support-sla',
      'support-conversation-fields',
      'support-channels',
      'support-webhooks',
      'support-ai-assistant',
    ]);
  });
  it('gates the AI settings sections on their read permissions', () => {
    const none = getSettingsSidebarGroups(true, new Set())
      .flatMap((group) => group.sections.map((section) => section.id));
    const both = getSettingsSidebarGroups(true, new Set(['workspace.read', 'settings.read']))
      .flatMap((group) => group.sections.map((section) => section.id));

    expect(none).not.toContain('ai-connections');
    expect(none).not.toContain('ai');
    expect(both).not.toContain('ai-connections');
    expect(both).toContain('ai');
  });

  it.skipIf(!systemStatusEnabled)('lists the Server group after Workspace for server admins only', () => {
    const serverAdmin = getSettingsSidebarGroups(true, new Set(['workspace.read', 'workspace.update', 'server.admin']));
    const labels = serverAdmin.map((group) => group.label);
    const server = serverAdmin.find((group) => group.label === 'Server')?.sections.map((section) => section.id);
    const workspaceAdmin = getSettingsSidebarGroups(true, new Set(['workspace.read', 'workspace.update', 'settings.manage', 'module_access.manage']))
      .flatMap((group) => group.sections.map((section) => section.id));

    expect(labels.indexOf('Server')).toBe(labels.indexOf('Workspace') + 1);
    expect(server).toEqual(['system-status', 'server']);
    expect(workspaceAdmin).not.toContain('system-status');
    expect(workspaceAdmin).not.toContain('server');
  });

  it.skipIf(systemStatusEnabled)('omits System status and Server where the platform manages server services', () => {
    const ids = SETTINGS_ROUTE_SECTIONS.map((section) => section.id);
    expect(ids).not.toContain('system-status');
    expect(ids).not.toContain('server');
  });

  it('exposes a single AI models entry to members with workspace read access', () => {
    const sections = getSettingsSidebarGroups(false, new Set(['workspace.read']))
      .flatMap((group) => group.sections);
    expect(sections.find((section) => section.id === 'ai')?.label).toBe('AI models');
    expect(sections.some((section) => section.id === 'ai-connections')).toBe(false);
  });
});
