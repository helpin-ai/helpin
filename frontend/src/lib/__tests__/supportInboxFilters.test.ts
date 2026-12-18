import { describe, expect, it } from 'vitest';
import {
  DEFAULT_CONVERSATION_LIST_FILTERS,
  buildConversationListRequestFilters,
  buildSupportInboxViewFilters,
  defaultAssignmentForNav,
  defaultAIStatesForNav,
  defaultConversationListFiltersForNav,
  filterSupportConversations,
  hasConversationListChanges,
  parseSupportInboxViewFilters,
  supportInboxCountMailboxScope,
} from '../supportInboxFilters';
import type { SupportConversation } from '../pmTypes';

function buildConversation(overrides: Partial<SupportConversation>): SupportConversation {
  return {
    id: overrides.id ?? crypto.randomUUID(),
    workspace_id: overrides.workspace_id ?? 'ws-1',
    display_id: overrides.display_id ?? 1,
    subject: overrides.subject ?? 'Conversation',
    status: overrides.status ?? 'open',
    priority: overrides.priority ?? 'medium',
    channel: overrides.channel ?? 'widget',
    source: overrides.source ?? 'widget',
    created_at: overrides.created_at ?? '2026-03-19T12:00:00Z',
    updated_at: overrides.updated_at ?? '2026-03-19T12:00:00Z',
    ...overrides,
  };
}

describe('filterSupportConversations', () => {
  it.each(['newest', 'oldest'] as const)('sorts %s by timeline activity with creation fallback', (sortOrder) => {
    const conversations = [
      buildConversation({ id: 'older', list_last_activity_at: '2026-09-07T10:00:00Z', list_last_message_at: '2026-09-07T10:00:00Z', updated_at: '2026-09-07T20:00:00Z' }),
      buildConversation({ id: 'newer', list_last_activity_at: '2026-09-07T12:00:00Z', list_last_message_at: '2026-09-07T09:00:00Z', updated_at: '2026-09-07T12:00:00Z' }),
      buildConversation({ id: 'empty', created_at: '2026-09-07T11:00:00Z', updated_at: '2026-09-07T21:00:00Z' }),
    ];
    const result = filterSupportConversations(conversations, { navFilter: 'inbox', mailboxScope: 'all', userId: 'user-1', searchQuery: '', sortOrder });
    expect(result.map(c => c.id)).toEqual(sortOrder === 'newest' ? ['newer', 'empty', 'older'] : ['older', 'empty', 'newer']);
  });

  it('keeps only active human work in Inbox', () => {
    const conversations = [
      buildConversation({ id: 'human' }),
      buildConversation({ id: 'ai-pending', ai_state: 'pending' }),
      buildConversation({ id: 'ai-resolved', ai_state: 'resolved' }),
      buildConversation({ id: 'ai-escalated', ai_state: 'escalated' }),
      buildConversation({ id: 'waiting', status: 'waiting_on_customer' }),
      buildConversation({ id: 'resolved', status: 'resolved' }),
      buildConversation({ id: 'spam', status: 'spam' }),
    ];

    const result = filterSupportConversations(conversations, {
      navFilter: 'inbox',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
      aiStates: defaultConversationListFiltersForNav('inbox').aiStates,
    });

    expect(result.map((conversation) => conversation.id)).toEqual(['human', 'ai-escalated']);
  });

  it('keeps Mine actionable and excludes normal AI-owned work', () => {
    const conversations = [
      buildConversation({ id: 'assigned-human', assigned_user_id: 'user-1' }),
      buildConversation({ id: 'opened-waiting', status: 'waiting_on_customer', opened_by_user_id: 'user-1' }),
      buildConversation({ id: 'assigned-ai', assigned_user_id: 'user-1', ai_state: 'pending' }),
      buildConversation({ id: 'assigned-resolved', status: 'resolved', assigned_user_id: 'user-1' }),
      buildConversation({ id: 'other', assigned_user_id: 'user-2' }),
    ];

    const result = filterSupportConversations(conversations, {
      navFilter: 'mine',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
    });

    expect(result.map((conversation) => conversation.id)).toEqual(['assigned-human']);
  });

  it('requires an explicit waiting reason while keeping active work in Inbox and Mine', () => {
    const replied = buildConversation({ id: 'replied', assigned_user_id: 'user-1', last_public_sender_type: 'user', customer_awaiting_response: false });
    const conversations = [
      replied,
      buildConversation({ ...replied, id: 'internal-note', last_message_sender_type: 'user' }),
      buildConversation({ ...replied, id: 'customer', last_public_sender_type: 'customer', customer_awaiting_response: true }),
      buildConversation({ ...replied, id: 'stale-projection', customer_awaiting_response: true }),
      buildConversation({ ...replied, id: 'ai', last_public_sender_type: 'ai' }),
      buildConversation({ ...replied, id: 'agent', last_public_sender_type: 'agent' }),
      buildConversation({ id: 'empty' }),
      buildConversation({ ...replied, id: 'resolved', status: 'resolved' }),
      buildConversation({ ...replied, id: 'spam', status: 'spam' }),
      buildConversation({ id: 'team', status: 'waiting_on_team' }),
      buildConversation({ id: 'explicit', status: 'waiting_on_customer' }),
    ];
    const options = { mailboxScope: 'all', userId: 'user-1', searchQuery: '' };
    expect(filterSupportConversations(conversations, { ...options, navFilter: 'waiting' }).map(c => c.id))
      .toEqual(['explicit', 'team']);
    for (const navFilter of ['inbox', 'mine'] as const) {
      expect(filterSupportConversations([replied], { ...options, navFilter })).toEqual([replied]);
    }
  });

  it('shows status views without mixing them into Inbox', () => {
    const conversations = [
      buildConversation({ id: 'open' }),
      buildConversation({ id: 'waiting', status: 'waiting_on_customer' }),
      buildConversation({ id: 'resolved', status: 'resolved', flow_state: 'resolved_by_human' }),
      buildConversation({ id: 'ai-resolved', status: 'resolved', flow_state: 'resolved_by_ai', ai_state: 'resolved' }),
      buildConversation({ id: 'spam', status: 'spam' }),
    ];

    expect(filterSupportConversations(conversations, {
      navFilter: 'waiting',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
    }).map((conversation) => conversation.id)).toEqual(['waiting']);

    expect(filterSupportConversations(conversations, {
      navFilter: 'resolved',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
    }).map((conversation) => conversation.id)).toEqual(['resolved', 'ai-resolved']);

    expect(filterSupportConversations(conversations, {
      navFilter: 'spam',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
    }).map((conversation) => conversation.id)).toEqual(['spam']);
  });

  it('does not hide AI handoff conversations in Waiting when no AI filter is selected', () => {
    const conversations = [
      buildConversation({
        id: 'waiting-ai-handoff',
        status: 'waiting_on_customer',
        flow_state: 'assigned_to_human',
        ai_state: 'escalated',
        ai_escalated_at: '2026-04-28T05:27:47.595736Z',
      }),
    ];

    const result = filterSupportConversations(conversations, {
      navFilter: 'waiting',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
      aiStates: [],
    });

    expect(result.map((conversation) => conversation.id)).toEqual(['waiting-ai-handoff']);
  });

  it('keeps AI views separate', () => {
    const conversations = [
      buildConversation({ id: 'human' }),
      buildConversation({ id: 'ai-pending', flow_state: 'ai_handling', ai_state: 'pending' }),
      buildConversation({ id: 'ai-resolved', flow_state: 'resolved_by_ai', ai_state: 'resolved' }),
      buildConversation({ id: 'ai-escalated', flow_state: 'waiting_for_human', ai_state: 'escalated' }),
    ];

    expect(filterSupportConversations(conversations, {
      navFilter: 'ai_active',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
    }).map((conversation) => conversation.id)).toEqual(['ai-pending']);

    expect(filterSupportConversations(conversations, {
      navFilter: 'resolved_by_ai',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
    }).map((conversation) => conversation.id)).toEqual(['ai-resolved']);
  });

  it('treats an empty AI state selection as no AI state', () => {
    const conversations = [
      buildConversation({ id: 'human' }),
      buildConversation({ id: 'ai-pending', flow_state: 'ai_handling', ai_state: 'pending' }),
      buildConversation({ id: 'ai-resolved', flow_state: 'resolved_by_ai', ai_state: 'resolved' }),
      buildConversation({ id: 'ai-escalated', flow_state: 'waiting_for_human', ai_state: 'escalated' }),
    ];

    const result = filterSupportConversations(conversations, {
      navFilter: 'inbox',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
      aiStates: [],
    });

    expect(result.map((conversation) => conversation.id)).toEqual(['human']);
  });

  it('can include AI handling in Inbox without removing normal conversations', () => {
    const conversations = [
      buildConversation({ id: 'human' }),
      buildConversation({ id: 'ai-pending', flow_state: 'ai_handling', ai_state: 'pending' }),
      buildConversation({ id: 'ai-resolved', flow_state: 'resolved_by_ai', ai_state: 'resolved' }),
      buildConversation({ id: 'ai-escalated', flow_state: 'waiting_for_human', ai_state: 'escalated' }),
    ];

    const result = filterSupportConversations(conversations, {
      navFilter: 'inbox',
      mailboxScope: 'all',
      userId: 'user-1',
      searchQuery: '',
      aiStates: ['handoff', 'handling'],
    });

    expect(result.map((conversation) => conversation.id)).toEqual(['human', 'ai-pending', 'ai-escalated']);
  });

  it('applies the selected mailbox scope in every view', () => {
    const conversations = [
      buildConversation({ id: 'shared-conv', mailbox_id: null }),
      buildConversation({ id: 'billing-conv', mailbox_id: 'mailbox-billing' }),
    ];

    const result = filterSupportConversations(conversations, {
      navFilter: 'inbox',
      mailboxScope: 'mailbox-billing',
      userId: 'user-1',
      searchQuery: '',
    });

    expect(result.map((conversation) => conversation.id)).toEqual(['billing-conv']);
  });
});

describe('buildConversationListRequestFilters', () => {
  it('keeps sidebar filters as the default request shape', () => {
    expect(defaultAIStatesForNav('inbox')).toEqual(['handoff']);
    expect(defaultAssignmentForNav('inbox')).toEqual(['me', 'mentioned_me', 'opened_by_me', 'unassigned', 'others']);
    expect(buildConversationListRequestFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('inbox'),
    })).toEqual({ filter: 'inbox', mailbox_id: 'shared' });
  });

  it('adds reduced assignment selections without changing the sidebar view', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'mailbox-billing',
      searchQuery: 'refund',
      listFilters: { ...defaultConversationListFiltersForNav('inbox'), assignment: ['unassigned'], sort: 'oldest' },
    })).toEqual({
      filter: 'inbox',
      mailbox_id: 'mailbox-billing',
      search: 'refund',
      assigned_to: 'unassigned',
      sort: 'oldest',
    });
  });

  it('sends reduced multi-select assignment and team inbox filters as CSV lists', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: {
        ...defaultConversationListFiltersForNav('inbox'),
        assignment: ['me', 'unassigned'],
        mailboxIds: ['mailbox-billing', 'mailbox-sales'],
      },
    })).toEqual({
      filter: 'inbox',
      assigned_to: 'me,unassigned',
      mailbox_ids: 'mailbox-billing,mailbox-sales',
    });
  });

  it('broadens the Inbox request when non-default AI state filters need non-human-inbox rows', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: {
        ...defaultConversationListFiltersForNav('inbox'),
        tagIds: ['tag-billing', 'tag-vip'],
        aiStates: ['handoff', 'handling'],
      },
    })).toEqual({
      mailbox_id: 'shared',
      statuses: 'open',
      tag_ids: 'tag-billing,tag-vip',
    });
  });

  it('sends ai=none when the Inbox AI state selection is cleared', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('inbox'), aiStates: [] },
    })).toEqual({
      filter: 'inbox',
      mailbox_id: 'shared',
      ai: 'none',
    });
  });

  it('uses explicit multi-state filters when the visible state selection changes', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('inbox'), states: ['open', 'waiting_on_team'] },
    })).toEqual({
      mailbox_id: 'shared',
      filter: 'inbox',
      statuses: 'open,waiting_on_team',
    });
  });

  it('locks stale saved states in Waiting, Resolved and Spam without changing other filters', () => {
    for (const navFilter of ['waiting', 'resolved', 'spam'] as const) {
      const { listFilters } = parseSupportInboxViewFilters({ nav_filter: navFilter, states: 'open', priority: 'high' });
      expect(listFilters.states).toEqual(defaultConversationListFiltersForNav(navFilter).states);
      expect(listFilters.priorities).toEqual(['high']);
    }
  });

  it('keeps the Snoozed scope for either waiting reason, both reasons and reset', () => {
    const navFilter = 'snoozed';
    for (const states of ['waiting_on_customer', 'waiting_on_team', 'waiting_on_customer,waiting_on_team', '']) {
      const { listFilters } = parseSupportInboxViewFilters({ nav_filter: navFilter, states });
      expect(buildConversationListRequestFilters({
        navFilter, selectedMailboxId: 'all', searchQuery: '', listFilters,
      })).toEqual(states ? { filter: 'snoozed', statuses: states } : { filter: 'snoozed' });
    }
  });

  it('shows Mine globally as Open without changing the backend mine filter', () => {
    expect(defaultAssignmentForNav('mine')).toEqual(['me', 'mentioned_me', 'opened_by_me']);
    expect(buildConversationListRequestFilters({
      navFilter: 'mine',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('mine'),
    })).toEqual({ filter: 'mine' });
  });

  it('only sends Mine assignment filters after they differ from the visible Mine defaults', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'mine',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('mine'), assignment: ['mentioned_me'] },
    })).toEqual({ filter: 'mine', assigned_to: 'mentioned_me' });

    expect(buildConversationListRequestFilters({
      navFilter: 'mine',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('mine'), assignment: [] },
    })).toEqual({ filter: 'mine' });
  });

  it('shows non-inbox sidebar state views across all inboxes by default', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'waiting',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('waiting'),
    })).toEqual({ filter: 'waiting' });

    expect(buildConversationListRequestFilters({
      navFilter: 'ai_active',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('ai_active'),
    })).toEqual({ ai: 'handling' });
  });

  it('uses the visible AI state selection for AI sidebar views', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'resolved_by_ai',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('resolved_by_ai'),
    })).toEqual({ ai: 'resolved' });

    expect(buildConversationListRequestFilters({
      navFilter: 'ai_active',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('ai_active'), aiStates: ['handoff', 'resolved'] },
    })).toEqual({ ai: 'handoff,resolved' });
  });

  it('allows Inbox to be explicitly expanded to all inboxes', () => {
    expect(buildConversationListRequestFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('inbox'), mailboxIds: ['all'] },
    })).toEqual({ filter: 'inbox' });
  });
});

describe('supportInboxCountMailboxScope', () => {
  it('uses the same mailbox scope as the default Inbox list', () => {
    expect(supportInboxCountMailboxScope('all')).toBe('shared');
    expect(supportInboxCountMailboxScope('mailbox-billing')).toBe('mailbox-billing');
  });
});

describe('hasConversationListChanges', () => {
  it('does not treat the selected sidebar team inbox as a filter change', () => {
    expect(hasConversationListChanges({
      navFilter: 'inbox',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('inbox'),
    })).toBe(false);
  });

  it('treats team inbox selections inside the filter popover as filter changes', () => {
    expect(hasConversationListChanges({
      navFilter: 'inbox',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('inbox'), mailboxIds: ['mailbox-sales'] },
    })).toBe(true);
  });
});

describe('buildSupportInboxViewFilters', () => {
  it('round-trips the default Inbox assignment and AI baselines without persisting them', () => {
    const filters = buildSupportInboxViewFilters({
      navFilter: 'inbox',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('inbox'),
    });

    expect(filters).toEqual({
      nav_filter: 'inbox',
      states: 'open',
    });
    expect(parseSupportInboxViewFilters(filters, 'inbox').listFilters.assignment).toEqual([
      'me',
      'mentioned_me',
      'opened_by_me',
      'unassigned',
      'others',
    ]);
    expect(parseSupportInboxViewFilters(filters, 'inbox').listFilters.aiStates).toEqual(['handoff']);
  });

  it('does not persist default Mine assignment chips unless the user changes them', () => {
    expect(buildSupportInboxViewFilters({
      navFilter: 'mine',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: defaultConversationListFiltersForNav('mine'),
    })).toEqual({
      nav_filter: 'mine',
      states: 'open',
    });

    expect(buildSupportInboxViewFilters({
      navFilter: 'mine',
      selectedMailboxId: 'all',
      searchQuery: '',
      listFilters: { ...defaultConversationListFiltersForNav('mine'), assignment: ['me'] },
    })).toMatchObject({
      assignment: 'me',
    });
  });
});

describe('snooze and SLA filters', () => {
  const later = '2026-10-30T09:00:00Z'

  it('keeps snoozed conversations out of every view except Snoozed', () => {
    const conversations = [
      buildConversation({ id: 'active' }),
      buildConversation({ id: 'snoozed', snoozed_until: later }),
      buildConversation({ id: 'snoozed-waiting', status: 'waiting_on_customer', snoozed_until: later }),
      buildConversation({ id: 'resolved-stale-snooze', status: 'resolved', snoozed_until: later }),
    ];
    const ids = (navFilter: 'inbox' | 'waiting' | 'snoozed' | 'resolved') =>
      filterSupportConversations(conversations, { navFilter, mailboxScope: 'all', userId: 'user-1', searchQuery: '', skipViewFilter: navFilter === 'snoozed' }).map((c) => c.id);
    expect(ids('inbox')).toEqual(['active']);
    expect(ids('waiting')).toEqual([]);
    expect(ids('snoozed').sort()).toEqual(['snoozed', 'snoozed-waiting']);
    expect(ids('resolved')).toEqual(['resolved-stale-snooze']);
  });

  it('filters to breached SLAs and sorts by the next due time, overdue first', () => {
    const conversations = [
      buildConversation({ id: 'none' }),
      buildConversation({ id: 'later', sla: { policy_name: 'P', metrics: [], next_due_at: '2026-10-26T12:00:00Z', breached: false } }),
      buildConversation({ id: 'overdue', sla: { policy_name: 'P', metrics: [], next_due_at: '2026-10-26T08:00:00Z', breached: true } }),
      buildConversation({ id: 'soon', sla: { policy_name: 'P', metrics: [], next_due_at: '2026-10-26T10:30:00Z', breached: false } }),
    ];
    const sorted = filterSupportConversations(conversations, { navFilter: 'inbox', mailboxScope: 'all', userId: 'user-1', searchQuery: '', sortOrder: 'sla' });
    expect(sorted.map((c) => c.id)).toEqual(['overdue', 'soon', 'later', 'none']);
    const breached = filterSupportConversations(conversations, { navFilter: 'inbox', mailboxScope: 'all', userId: 'user-1', searchQuery: '', sla: 'breached' });
    expect(breached.map((c) => c.id)).toEqual(['overdue']);
  });

  it('filters by request type, with none for conversations without one', () => {
    const conversations = [
      buildConversation({ id: 'bug', request_type_id: 'type-bug' }),
      buildConversation({ id: 'billing', request_type_id: 'type-billing' }),
      buildConversation({ id: 'untyped' }),
    ];
    const ids = (requestTypeIds: string[]) =>
      filterSupportConversations(conversations, { navFilter: 'inbox', mailboxScope: 'all', userId: 'user-1', searchQuery: '', requestTypeIds }).map((c) => c.id).sort();
    expect(ids(['type-bug'])).toEqual(['bug']);
    expect(ids(['type-bug', 'none'])).toEqual(['bug', 'untyped']);
    expect(ids([])).toEqual(['billing', 'bug', 'untyped']);
  });

  it('keeps the request type filter in saved views and requests', () => {
    const listFilters = { ...DEFAULT_CONVERSATION_LIST_FILTERS, states: ['open' as const, 'waiting_on_customer' as const], requestTypeIds: ['type-bug', 'none'] };
    const view = buildSupportInboxViewFilters({ navFilter: 'inbox', selectedMailboxId: 'all', searchQuery: '', listFilters });
    expect(view.request_type_ids).toBe('type-bug,none');
    expect(parseSupportInboxViewFilters(view).listFilters.requestTypeIds).toEqual(['type-bug', 'none']);
    expect(buildConversationListRequestFilters({ navFilter: 'inbox', selectedMailboxId: 'all', searchQuery: '', listFilters })?.request_type_ids).toBe('type-bug,none');
  });

  it('filters to SLA targets due within the hour, not overdue ones', () => {
    const dueIn = (minutes: number) => new Date(Date.now() + minutes * 60_000).toISOString();
    const conversations = [
      buildConversation({ id: 'none' }),
      buildConversation({ id: 'soon', sla: { policy_name: 'P', metrics: [], next_due_at: dueIn(20), breached: false } }),
      buildConversation({ id: 'later', sla: { policy_name: 'P', metrics: [], next_due_at: dueIn(90), breached: false } }),
      buildConversation({ id: 'overdue', sla: { policy_name: 'P', metrics: [], next_due_at: dueIn(-5), breached: true } }),
    ];
    const dueSoon = filterSupportConversations(conversations, { navFilter: 'inbox', mailboxScope: 'all', userId: 'user-1', searchQuery: '', sla: 'due_soon' });
    expect(dueSoon.map((c) => c.id)).toEqual(['soon']);
    const filters = { ...defaultConversationListFiltersForNav('inbox'), sla: 'due_soon' as const };
    expect(buildConversationListRequestFilters({ navFilter: 'inbox', selectedMailboxId: 'all', searchQuery: '', listFilters: filters })).toMatchObject({ sla: 'due_soon' });
    const restored = parseSupportInboxViewFilters(buildSupportInboxViewFilters({ navFilter: 'inbox', selectedMailboxId: 'all', searchQuery: '', listFilters: filters }), 'inbox');
    expect(restored.listFilters.sla).toBe('due_soon');
    expect(parseSupportInboxViewFilters({ nav_filter: 'inbox', sla: 'whenever' }, 'inbox').listFilters.sla).toBeUndefined();
  });

  it('requests the Snoozed view, the SLA sort and the breached filter from the API', () => {
    expect(buildConversationListRequestFilters({ navFilter: 'snoozed', selectedMailboxId: 'all', searchQuery: '', listFilters: defaultConversationListFiltersForNav('snoozed') })).toEqual({ filter: 'snoozed' });
    const filters = { ...defaultConversationListFiltersForNav('inbox'), sort: 'sla' as const, sla: 'breached' as const };
    expect(buildConversationListRequestFilters({ navFilter: 'inbox', selectedMailboxId: 'all', searchQuery: '', listFilters: filters })).toMatchObject({ sort: 'sla', sla: 'breached', filter: 'inbox' });
    expect(hasConversationListChanges({ navFilter: 'inbox', searchQuery: '', listFilters: { ...defaultConversationListFiltersForNav('inbox'), sla: 'breached' as const } })).toBe(true);
  });

  it('saves and restores the SLA sort and filter in views', () => {
    const listFilters = { ...defaultConversationListFiltersForNav('snoozed'), sort: 'sla' as const, sla: 'breached' as const };
    const saved = buildSupportInboxViewFilters({ navFilter: 'snoozed', selectedMailboxId: 'all', searchQuery: '', listFilters });
    expect(saved).toMatchObject({ nav_filter: 'snoozed', sort: 'sla', sla: 'breached' });
    const restored = parseSupportInboxViewFilters(saved, 'inbox');
    expect(restored.navFilter).toBe('snoozed');
    expect(restored.listFilters).toMatchObject({ sort: 'sla', sla: 'breached' });
  });
});


describe('priority views', () => {
  it('saves, restores and requests multiple priorities', () => {
    const listFilters = { ...defaultConversationListFiltersForNav('inbox'), priorities: ['urgent', 'high'] as const };
    const args = { navFilter: 'inbox' as const, selectedMailboxId: 'all', searchQuery: '', listFilters: { ...listFilters, priorities: [...listFilters.priorities] } };
    const saved = buildSupportInboxViewFilters(args);
    expect(saved.priority).toBe('urgent,high');
    expect(parseSupportInboxViewFilters(saved, 'inbox').listFilters.priorities).toEqual(['urgent', 'high']);
    expect(buildConversationListRequestFilters(args)?.priority).toBe('urgent,high');
    expect(hasConversationListChanges(args)).toBe(true);
  });

  it('removes conversations that no longer match the selected priority', () => {
    const conversations = [buildConversation({ id: 'high', priority: 'high' }), buildConversation({ id: 'low', priority: 'low' })];
    expect(filterSupportConversations(conversations, { navFilter: 'inbox', mailboxScope: 'all', searchQuery: '', priorities: ['high', 'urgent'] }).map(c => c.id)).toEqual(['high']);
  });
});
