import { describe, expect, it } from 'vitest';

import {
  groupSearchResults,
  parseSearchApps,
  searchAppFromPath,
  searchResultHref,
  searchScopeLabel,
  searchTypesForApps,
  serializeSearchApps,
  showContext,
} from '@/lib/workspaceSearch';

describe('parseSearchApps', () => {
  it('keeps known apps once, in the given order', () => {
    expect(parseSearchApps('crm, support,nope,crm')).toEqual(['crm', 'support']);
  });

  it('treats missing or non-string values as every app', () => {
    expect(parseSearchApps(undefined)).toEqual([]);
    expect(parseSearchApps(3)).toEqual([]);
  });

  it('round-trips through serialize', () => {
    expect(serializeSearchApps(parseSearchApps('pm,docs'))).toBe('pm,docs');
    expect(serializeSearchApps([])).toBeUndefined();
  });
});

describe('searchAppFromPath', () => {
  it('maps workspace sections to apps', () => {
    expect(searchAppFromPath('/w/acme/support/conv-1', 'acme')).toBe('support');
    expect(searchAppFromPath('/w/acme/pm/tasks', 'acme')).toBe('pm');
    expect(searchAppFromPath('/w/acme/crm/deals/d1', 'acme')).toBe('crm');
    expect(searchAppFromPath('/w/acme/docs', 'acme')).toBe('docs');
  });

  it('returns null outside an app or another workspace', () => {
    expect(searchAppFromPath('/w/acme/settings/members', 'acme')).toBeNull();
    expect(searchAppFromPath('/w/other/support', 'acme')).toBeNull();
    expect(searchAppFromPath('/w/acme/support', '')).toBeNull();
  });
});

describe('searchTypesForApps', () => {
  it('searches every type, people included, when no app is selected', () => {
    expect(searchTypesForApps([])).toContain('workspace_member');
    expect(searchTypesForApps([])[0]).toBe('support_conversation');
  });

  it('limits types to the selected apps in display order', () => {
    expect(searchTypesForApps(['crm', 'support'])).toEqual(['support_conversation', 'crm_contact', 'crm_company', 'crm_deal']);
  });
});

describe('searchScopeLabel', () => {
  it('names the scope', () => {
    expect(searchScopeLabel([])).toBe('all apps');
    expect(searchScopeLabel(['docs', 'support'])).toBe('Support, Docs');
  });
});

describe('searchResultHref', () => {
  it('opens tasks by key with a full reload and other types by route', () => {
    expect(searchResultHref('acme', { entity_type: 'task', id: 't1', key: 'HLP-12' })).toEqual({ href: '/w/acme/pm/tasks?task=HLP-12', fullReload: true });
    expect(searchResultHref('acme', { entity_type: 'support_conversation', id: 'c1', key: '41' })).toEqual({ href: '/w/acme/support/c1' });
    expect(searchResultHref('acme', { entity_type: 'crm_deal', id: 'd1' })).toEqual({ href: '/w/acme/crm/deals/d1' });
  });
});

describe('groupSearchResults', () => {
  it('groups by type in display order and keeps ranking inside a group', () => {
    const groups = groupSearchResults([
      { entity_type: 'crm_deal', id: 'd1', title: 'Deal' },
      { entity_type: 'task', id: 't2', title: 'Second' },
      { entity_type: 'support_conversation', id: 'c1', title: 'Chat' },
      { entity_type: 'task', id: 't1', title: 'First' },
    ]);
    expect(groups.map((group) => group.type)).toEqual(['support_conversation', 'task', 'crm_deal']);
    expect(groups[1].items.map((item) => item.id)).toEqual(['t2', 't1']);
  });
});

describe('showContext', () => {
  it('hides context that only repeats the title', () => {
    expect(showContext({ title: 'Publishing the rota', context: ' publishing the ROTA ' })).toBe(false);
    expect(showContext({ title: 'Rota', context: '' })).toBe(false);
    expect(showContext({ title: 'Rota', context: 'Engineering' })).toBe(true);
  });
});
