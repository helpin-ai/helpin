import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  tasks: vi.fn(),
  deals: vi.fn(),
  contacts: vi.fn(),
  conversations: vi.fn(),
}));

vi.mock('@/lib/services/pmTaskService', () => ({ pmTaskService: { list: mocks.tasks } }));
vi.mock('@/lib/services/crmService', () => ({ crmDealService: { list: mocks.deals }, crmContactService: { list: mocks.contacts } }));
vi.mock('@/lib/services/supportService', () => ({ supportService: { searchConversations: mocks.conversations } }));

import { searchFilteredGroup } from '../searchFilterQueries';

const page = { page: 2, perPage: 25 };

describe('searchFilteredGroup', () => {
  beforeEach(() => Object.values(mocks).forEach((mock) => mock.mockReset()));

  it('asks the task list with the filters, leaving archived tasks out', async () => {
    mocks.tasks.mockResolvedValue({ data: { data: [{ id: 't1', name: 'Fix login', task_key: 'HLP-7' }], total: 31 }, error: null });

    const out = await searchFilteredGroup('ws', 'task', ' login ', [
      { key: 'state', value: 'started', label: 'In progress' },
      { key: 'state', value: 'done', label: 'Done' },
    ], page);

    expect(mocks.tasks).toHaveBeenCalledWith('ws', { search: 'login', state_type: 'started,done', archived: false, page: 2, per_page: 25 });
    expect(out).toEqual({ items: [{ entity_type: 'task', id: 't1', key: 'HLP-7', title: 'Fix login' }], total: 31 });
  });

  it('sends deal filters as a query-builder group and shows the amount', async () => {
    mocks.deals.mockResolvedValue({ data: { data: [{ id: 'd1', name: 'Acme renewal', amount: 1200, currency: 'USD' }], total: 1 }, error: null });

    const out = await searchFilteredGroup('ws', 'crm_deal', '', [{ key: 'stage', value: 'st1', label: 'Proposal' }], page);

    const params = mocks.deals.mock.calls[0][1];
    expect(params.search).toBeUndefined();
    expect(JSON.parse(params.filters).rules).toEqual([{ field: 'stage_id', operator: 'is_any_of', values: ['st1'] }]);
    expect(out.items).toEqual([{ entity_type: 'crm_deal', id: 'd1', title: 'Acme renewal', context: '1200.00 USD' }]);
  });

  it('names contacts by full name, falling back to email', async () => {
    mocks.contacts.mockResolvedValue({
      data: { data: [{ id: 'c1', first_name: 'Ana', last_name: 'Ruiz', email: 'ana@x.io' }, { id: 'c2', first_name: '', email: 'bo@x.io' }], total: 2 },
      error: null,
    });

    const out = await searchFilteredGroup('ws', 'crm_contact', 'x.io', [{ key: 'lifecycle', value: 'lead', label: 'Lead' }], page);

    expect(out.items.map((item) => item.title)).toEqual(['Ana Ruiz', 'bo@x.io']);
  });

  it('searches conversations newest first when there are no words', async () => {
    mocks.conversations.mockResolvedValue({ data: { data: [], total: 0 }, error: null });

    await searchFilteredGroup('ws', 'support_conversation', '', [{ key: 'assignee', value: 'u-ana', label: 'Ana' }], page);

    expect(mocks.conversations).toHaveBeenCalledWith('ws', { q: undefined, assigned_to: 'u-ana', sort: 'newest', page: 2, per_page: 25 });
  });

  it('throws the API error so the page can show it', async () => {
    mocks.tasks.mockResolvedValue({ data: null, error: 'invalid state_type query param' });

    await expect(searchFilteredGroup('ws', 'task', 'x', [], page)).rejects.toThrow('invalid state_type query param');
  });
});
