// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import {
  activeSearchFilterToken,
  addSearchFilter,
  appsForSearchFilters,
  createdFromDate,
  describeSearchFilters,
  effectiveSearchFilters,
  extractSearchFilterTokens,
  loadRecentSearches,
  matchSearchFilterOptions,
  saveRecentSearch,
  searchFilterTypes,
  setSearchFilterValues,
  supportSearchFiltersApply,
  supportSearchParams,
  type SearchFilter,
  type SearchFilterSources,
} from '../searchFilters';

const sources: SearchFilterSources = {
  tags: [{ id: 't1', name: 'Billing issue' }, { id: 't2', name: 'bug' }, { id: 't3', name: 'Debug log' }],
  mailboxes: [{ id: 'm1', name: 'Billing' }],
};

const open: SearchFilter = { key: 'is', value: 'open', label: 'Open' };
const tasks: SearchFilter = { key: 'type', value: 'task', label: 'Tasks' };
const conversations: SearchFilter = { key: 'type', value: 'support_conversation', label: 'Conversations' };

describe('extractSearchFilterTokens', () => {
  it('turns finished filters into filters and app scope, leaving the text', () => {
    const out = extractSearchFilterTokens('refund is:open in:crm tag:billing-issue status:waiting assignee:me ', sources);
    expect(out.text).toBe('refund ');
    expect(out.apps).toEqual(['crm']);
    expect(out.filters).toEqual([
      { key: 'is', value: 'open', label: 'Open' },
      { key: 'tag', value: 't1', label: 'Billing issue' },
      { key: 'is', value: 'waiting_on_customer', label: 'Waiting on Customer' },
      { key: 'assignee', value: 'me', label: 'Assigned to me' },
    ]);
  });

  it('leaves the token still being typed and unknown values alone', () => {
    const out = extractSearchFilterTokens('is:maybe http://x.io foo:bar priority:hi', sources);
    expect(out).toEqual({ text: 'is:maybe http://x.io foo:bar priority:hi', filters: [], apps: [] });
  });

  it('reads every filter kind, including free-text from: and email:', () => {
    const out = extractSearchFilterTokens('type:doc inbox:main inbox:billing ai:handoff created:30d from:acme.com email:bob@x.io ', sources);
    expect(out.text).toBe('');
    expect(searchFilterTypes(out.filters)).toEqual(['document']);
    expect(out.filters.map((f) => `${f.key}:${f.value}`)).toEqual([
      'type:document', 'inbox:shared', 'inbox:m1', 'ai:handoff', 'created:30d', 'from:acme.com', 'from:bob@x.io',
    ]);
  });
});

describe('activeSearchFilterToken', () => {
  it('finds the filter being typed at the end only', () => {
    expect(activeSearchFilterToken('refund status:op')).toEqual({ key: 'is', partial: 'op', start: 7 });
    expect(activeSearchFilterToken('tag:')).toEqual({ key: 'tag', partial: '', start: 0 });
    expect(activeSearchFilterToken('tag:bug ')).toBeNull();
    expect(activeSearchFilterToken('foo:bar')).toBeNull();
  });
});

describe('matchSearchFilterOptions', () => {
  it('prefers prefix matches and searches labels', () => {
    expect(matchSearchFilterOptions('tag', 'bug', sources).map((o) => o.value)).toEqual(['t2', 't3']);
    expect(matchSearchFilterOptions('assignee', '', sources)).toHaveLength(4);
    expect(matchSearchFilterOptions('in', 'proj', sources).map((o) => o.value)).toEqual(['pm']);
    expect(matchSearchFilterOptions('created', '', sources).map((o) => o.value)).toEqual(['today', '7d', '30d', '90d', '12m']);
  });

  it('offers free text back as the only option', () => {
    expect(matchSearchFilterOptions('from', '', sources)).toEqual([]);
    expect(matchSearchFilterOptions('from', 'acme', sources)).toEqual([{ value: 'acme', label: 'acme', token: 'acme' }]);
  });
});

describe('addSearchFilter and setSearchFilterValues', () => {
  it('adds multi values once and replaces single and free-text values', () => {
    const multi = addSearchFilter([open], { key: 'is', value: 'resolved', label: 'Resolved' });
    expect(addSearchFilter(multi, open)).toBe(multi);
    expect(multi).toHaveLength(2);
    const created = addSearchFilter(addSearchFilter([], { key: 'created', value: '7d', label: 'Last 7 days' }), { key: 'created', value: '30d', label: 'Last 30 days' });
    expect(created.map((f) => f.value)).toEqual(['30d']);
    const from = addSearchFilter([{ key: 'from', value: 'a', label: 'a' }], { key: 'from', value: 'b', label: 'b' });
    expect(from.map((f) => f.value)).toEqual(['b']);
  });

  it('sets one filter from a dropdown, labelling values and keeping other filters', () => {
    const next = setSearchFilterValues([open, tasks], 'tag', ['t2', 'gone'], sources);
    expect(next).toEqual([open, tasks, { key: 'tag', value: 't2', label: 'bug' }, { key: 'tag', value: 'gone', label: 'gone' }]);
    expect(setSearchFilterValues(next, 'tag', [], sources)).toEqual([open, tasks]);
  });
});

describe('scope rules', () => {
  it('names the app each filter needs', () => {
    expect(appsForSearchFilters([open, tasks, { key: 'type', value: 'workspace_member', label: 'People' }])).toEqual(['support', 'pm']);
  });

  it('applies conversation filters only when conversations are the focus', () => {
    expect(supportSearchFiltersApply([open], ['support'], true)).toBe(true);
    expect(supportSearchFiltersApply([open], ['support', 'crm'], true)).toBe(true);
    // "All" mixes every app, so conversation filters wait for Support or Type: Conversations.
    expect(supportSearchFiltersApply([open], [], true)).toBe(false);
    expect(supportSearchFiltersApply([open, conversations], [], true)).toBe(true);
    expect(supportSearchFiltersApply([open], ['pm'], true)).toBe(false);
    expect(supportSearchFiltersApply([open, tasks], ['support', 'pm'], true)).toBe(false);
    expect(supportSearchFiltersApply([open], ['support'], false)).toBe(false);
  });

  it('keeps filters outside the scope but stops applying them', () => {
    expect(effectiveSearchFilters([open, tasks], ['support'], true)).toEqual([open]);
    expect(effectiveSearchFilters([open, tasks], ['pm'], true)).toEqual([tasks]);
    expect(effectiveSearchFilters([open, tasks], ['support', 'pm'], true)).toEqual([tasks]);
    expect(effectiveSearchFilters([open, conversations], [], true)).toEqual([open, conversations]);
  });
});

describe('supportSearchParams', () => {
  it('maps every conversation filter, joining multi values and skipping type', () => {
    const now = new Date(2026, 11, 8, 15);
    const filters: SearchFilter[] = [
      open,
      { key: 'is', value: 'resolved', label: 'Resolved' },
      tasks,
      { key: 'priority', value: 'high', label: 'High' },
      { key: 'assignee', value: 'unassigned', label: 'Unassigned' },
      { key: 'inbox', value: 'shared', label: 'Main inbox' },
      { key: 'tag', value: 't1', label: 'Billing issue' },
      { key: 'ai', value: 'handoff', label: 'AI handoff' },
      { key: 'created', value: '7d', label: 'Last 7 days' },
      { key: 'from', value: 'acme.com', label: 'acme.com' },
    ];
    expect(supportSearchParams(filters, now)).toEqual({
      statuses: 'open,resolved',
      priorities: 'high',
      assigned_to: 'unassigned',
      mailbox_ids: 'shared',
      tag_ids: 't1',
      ai: 'handoff',
      created_from: '2026-12-01',
      customer_email: 'acme.com',
    });
  });

  it('turns Created presets into a start date', () => {
    const now = new Date(2026, 0, 3, 9);
    expect(createdFromDate('today', now)).toBe('2026-01-03');
    expect(createdFromDate('7d', now)).toBe('2025-12-27');
    expect(createdFromDate('12m', now)).toBe('2025-01-03');
  });
});

describe('describeSearchFilters', () => {
  it('groups values under the filter name people see, in display order', () => {
    expect(describeSearchFilters([
      { key: 'from', value: 'acme', label: 'acme' },
      open,
      { key: 'is', value: 'resolved', label: 'Resolved' },
      tasks,
    ])).toEqual(['Type: Tasks', 'Status: Open, Resolved', 'From: acme']);
  });
});

describe('recent searches', () => {
  beforeEach(() => window.localStorage.clear());

  it('keeps the newest 8, deduplicated, and skips empty searches', () => {
    for (let i = 0; i < 10; i += 1) saveRecentSearch('ws', { q: `q${i}`, apps: [], filters: [] });
    saveRecentSearch('ws', { q: 'Q3', apps: [], filters: [] });
    saveRecentSearch('ws', { q: '  ', apps: [], filters: [] });
    const recent = loadRecentSearches('ws');
    expect(recent).toHaveLength(8);
    expect(recent[0].q).toBe('Q3');
    expect(recent.filter((r) => r.q.toLowerCase() === 'q3')).toHaveLength(1);
  });

  it('saves filter-only searches', () => {
    saveRecentSearch('ws', { q: '', apps: ['support'], filters: [open] });
    expect(loadRecentSearches('ws')).toEqual([{ q: '', apps: ['support'], filters: [open] }]);
  });

  it('survives corrupt storage and drops entries with unknown filters', () => {
    window.localStorage.setItem('search-recent:ws', '{bad');
    expect(loadRecentSearches('ws')).toEqual([]);
    window.localStorage.setItem('search-recent:ws', JSON.stringify([{ q: 'a', apps: [], filters: [{ key: 'nope', value: 'x' }] }, { q: 'b', apps: [], filters: [] }]));
    expect(loadRecentSearches('ws').map((r) => r.q)).toEqual(['b']);
  });
});
