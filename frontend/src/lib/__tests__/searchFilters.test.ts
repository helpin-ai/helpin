// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import {
  activeSearchFilterToken,
  addSearchFilter,
  contactSearchParams,
  createdFromDate,
  dealSearchParams,
  describeSearchFilters,
  effectiveSearchFilters,
  extractSearchFilterTokens,
  filteredSearchGroup,
  focusSearchFilter,
  loadRecentSearches,
  matchSearchFilterOptions,
  parseSearchFilters,
  saveRecentSearch,
  searchFilterFocus,
  searchFilterOptions,
  searchFilterTypes,
  serializeSearchFilters,
  setSearchFilterValues,
  supportSearchParams,
  taskSearchParams,
  type SearchFilter,
  type SearchFilterSources,
} from '../searchFilters';

const sources: SearchFilterSources = {
  tags: [{ id: 't1', name: 'Billing issue' }, { id: 't2', name: 'bug' }, { id: 't3', name: 'Debug log' }],
  mailboxes: [{ id: 'm1', name: 'Billing' }],
  members: [
    { id: 'wm-zoe', userId: 'u-zoe', name: 'Zoe Park', me: false },
    { id: 'wm-ana', userId: 'u-ana', name: 'Ana Ruiz', me: false },
    { id: 'wm-me', userId: 'u-me', name: 'Sam Lee', me: true },
  ],
  labels: [{ id: 'l1', name: 'Frontend' }],
  sprints: [{ id: 's1', name: 'Sprint 12' }],
  stages: [{ id: 'st1', name: 'Sales · Proposal' }],
};
const ALL_MODULES = ['support', 'pm', 'crm', 'docs'];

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

describe('typed filters follow the focus', () => {
  it('sends shared words to the focused group, conversations otherwise', () => {
    expect(activeSearchFilterToken('priority:h', 'task')?.key).toBe('task_priority');
    expect(activeSearchFilterToken('priority:h')?.key).toBe('priority');
    expect(activeSearchFilterToken('created:', 'crm_contact')?.key).toBe('contact_created');
    expect(activeSearchFilterToken('owner:', 'crm_contact')?.key).toBe('contact_owner');
    expect(activeSearchFilterToken('owner:')?.key).toBe('deal_owner');
    const out = extractSearchFilterTokens('assignee:me state:todo label:frontend sprint:sprint-12 priority:urgent ', sources, 'task');
    expect(out.filters.map((f) => `${f.key}:${f.value}`)).toEqual([
      'task_assignee:wm-me', 'state:unstarted', 'label:l1', 'sprint:s1', 'task_priority:urgent',
    ]);
    const crm = extractSearchFilterTokens('stage:proposal lifecycle:customer lead:in_progress close:overdue ', { ...sources, stages: [{ id: 'st1', name: 'Proposal' }] });
    expect(crm.filters.map((f) => `${f.key}:${f.value}`)).toEqual(['stage:st1', 'lifecycle:customer', 'lead:in_progress', 'close:overdue']);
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
    expect(matchSearchFilterOptions('assignee', '', sources)).toHaveLength(6);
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

describe('filter focus', () => {
  const stateDone: SearchFilter = { key: 'state', value: 'done', label: 'Done' };
  const deals: SearchFilter = { key: 'type', value: 'crm_deal', label: 'Deals' };

  it('focuses one result type: the only Type picked, or the main type of the only app', () => {
    expect(searchFilterFocus([], ['support'], ALL_MODULES)).toBe('support_conversation');
    expect(searchFilterFocus([], ['pm'], ALL_MODULES)).toBe('task');
    // CRM holds contacts, companies and deals, so it needs Type.
    expect(searchFilterFocus([], ['crm'], ALL_MODULES)).toBeNull();
    expect(searchFilterFocus([deals], ['crm'], ALL_MODULES)).toBe('crm_deal');
    expect(searchFilterFocus([conversations], [], ALL_MODULES)).toBe('support_conversation');
    // Mixed scopes have no focus: "All", two apps, or two types.
    expect(searchFilterFocus([], [], ALL_MODULES)).toBeNull();
    expect(searchFilterFocus([], ['support', 'crm'], ALL_MODULES)).toBeNull();
    expect(searchFilterFocus([tasks, conversations], ['support', 'pm'], ALL_MODULES)).toBeNull();
    // Companies have no filters of their own.
    expect(searchFilterFocus([{ key: 'type', value: 'crm_company', label: 'Companies' }], ['crm'], ALL_MODULES)).toBeNull();
    // Type values outside the scope do not count.
    expect(searchFilterFocus([tasks], ['support'], ALL_MODULES)).toBe('support_conversation');
  });

  it('needs the app module for its filters', () => {
    expect(searchFilterFocus([], ['support'], ['pm'])).toBeNull();
    expect(searchFilterFocus([deals], ['crm'], ['support'])).toBeNull();
  });

  it('applies only the focused group and keeps the rest for later', () => {
    expect(effectiveSearchFilters([open, stateDone], ['support'], ALL_MODULES)).toEqual([open]);
    expect(effectiveSearchFilters([open, stateDone], ['pm'], ALL_MODULES)).toEqual([stateDone]);
    expect(effectiveSearchFilters([open, tasks, stateDone], ['support', 'pm'], ALL_MODULES)).toEqual([tasks, stateDone]);
    expect(effectiveSearchFilters([open, stateDone], ['support', 'pm'], ALL_MODULES)).toEqual([]);
    expect(filteredSearchGroup([tasks, stateDone])).toBe('task');
    expect(filteredSearchGroup([tasks])).toBeNull();
  });

  it('brings a typed filter into focus', () => {
    // From Projects, a conversation filter adds Support and picks Type: Conversations.
    const fromProjects = focusSearchFilter([], ['pm'], open, ALL_MODULES);
    expect(fromProjects.apps).toEqual(['pm', 'support']);
    expect(searchFilterTypes(fromProjects.filters)).toEqual(['support_conversation']);
    expect(searchFilterFocus(fromProjects.filters, fromProjects.apps, ALL_MODULES)).toBe('support_conversation');
    // From All it narrows to the app, which is focus enough for Support.
    expect(focusSearchFilter([], [], open, ALL_MODULES)).toEqual({ filters: [open], apps: ['support'] });
    // A deal filter needs Type: Deals, replacing other types.
    const deal = focusSearchFilter([tasks], ['crm'], { key: 'stage', value: 'st1', label: 'Proposal' }, ALL_MODULES);
    expect(deal.filters.map((f) => `${f.key}:${f.value}`)).toEqual(['stage:st1', 'type:crm_deal']);
    // Already in focus: nothing else changes.
    expect(focusSearchFilter([], ['support'], open, ALL_MODULES)).toEqual({ filters: [open], apps: ['support'] });
  });
});

describe('teammate options', () => {
  it('lists the signed-in user first as "(you)", and leaves them out of conversation assignment', () => {
    expect(searchFilterOptions('task_assignee', sources).map((o) => o.label)).toEqual(['Sam Lee (you)', 'Ana Ruiz', 'Zoe Park', 'Unassigned']);
    expect(searchFilterOptions('task_assignee', sources)[0]).toEqual({ value: 'wm-me', label: 'Sam Lee (you)', token: 'me' });
    expect(searchFilterOptions('assignee', sources).slice(4)).toEqual([
      { value: 'u-ana', label: 'Ana Ruiz', token: 'ana-ruiz' },
      { value: 'u-zoe', label: 'Zoe Park', token: 'zoe-park' },
    ]);
    expect(searchFilterOptions('deal_owner', sources).map((o) => o.value)).toEqual(['wm-me', 'wm-ana', 'wm-zoe']);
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

describe('task, deal and contact params', () => {
  const now = new Date(2026, 11, 8, 15);

  it('maps task filters to the task list params, joining several values', () => {
    expect(taskSearchParams([
      { key: 'state', value: 'started', label: 'In progress' },
      { key: 'state', value: 'done', label: 'Done' },
      { key: 'task_assignee', value: 'wm-me', label: 'Me' },
      { key: 'task_assignee', value: 'unassigned', label: 'Unassigned' },
      { key: 'task_priority', value: 'high', label: 'High' },
      { key: 'label', value: 'l1', label: 'Frontend' },
      { key: 'sprint', value: 's1', label: 'Sprint 12' },
      { key: 'task_type', value: 'bug', label: 'Bug' },
      open,
    ])).toEqual({
      state_type: 'started,done',
      owner_member_ids: 'wm-me,unassigned',
      priority: 'high',
      label_id: 'l1',
      sprint_id: 's1',
      task_type: 'bug',
    });
  });

  it('builds query-builder rules for deals', () => {
    const params = dealSearchParams([
      { key: 'stage', value: 'st1', label: 'Proposal' },
      { key: 'stage', value: 'st2', label: 'Won' },
      { key: 'deal_owner', value: 'wm-ana', label: 'Ana' },
      { key: 'close', value: 'next30', label: 'Next 30 days' },
      { key: 'deal_created', value: '7d', label: 'Last 7 days' },
    ], now);
    expect(JSON.parse(params.filters!)).toEqual({
      logic: 'and',
      rules: [
        { field: 'stage_id', operator: 'is_any_of', values: ['st1', 'st2'] },
        { field: 'owner_member_id', operator: 'is_any_of', values: ['wm-ana'] },
        { field: 'close_date', operator: 'between', values: ['2026-12-08', '2027-01-07'] },
        { field: 'created_at', operator: 'on_or_after', value: '2026-12-01' },
      ],
    });
    expect(JSON.parse(dealSearchParams([{ key: 'close', value: 'overdue', label: 'Past' }], now).filters!).rules)
      .toEqual([{ field: 'close_date', operator: 'before', value: '2026-12-08' }]);
    expect(dealSearchParams([], now)).toEqual({});
  });

  it('builds query-builder rules for contacts', () => {
    const params = contactSearchParams([
      { key: 'lifecycle', value: 'lead', label: 'Lead' },
      { key: 'lifecycle', value: 'customer', label: 'Customer' },
      { key: 'lead', value: 'open', label: 'Open' },
      { key: 'contact_owner', value: 'wm-me', label: 'Me' },
      { key: 'contact_created', value: '30d', label: 'Last 30 days' },
    ], now);
    expect(JSON.parse(params.filters!).rules).toEqual([
      { field: 'lifecycle_stage', operator: 'is_any_of', values: ['lead', 'customer'] },
      { field: 'lead_status', operator: 'is_any_of', values: ['open'] },
      { field: 'owner_member_id', operator: 'is_any_of', values: ['wm-me'] },
      { field: 'created_at', operator: 'on_or_after', value: '2026-11-08' },
    ]);
  });
});

describe('results page filters in the URL', () => {
  it('round-trips filters, naming values from sources and dropping unknown keys', () => {
    const filters: SearchFilter[] = [
      { key: 'state', value: 'done', label: 'Done' },
      { key: 'label', value: 'l1', label: 'Frontend' },
      { key: 'task_assignee', value: 'unassigned', label: 'Unassigned' },
    ];
    const raw = serializeSearchFilters(filters);
    expect(raw).toBe('state:done,label:l1,task_assignee:unassigned');
    expect(parseSearchFilters(raw, sources)).toEqual(filters);
    expect(parseSearchFilters('nope:1,state:,label:gone,:x', sources)).toEqual([{ key: 'label', value: 'gone', label: 'gone' }]);
    expect(parseSearchFilters(undefined, sources)).toEqual([]);
    expect(serializeSearchFilters([])).toBeUndefined();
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
