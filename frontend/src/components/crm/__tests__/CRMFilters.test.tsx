// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { parseQueryFilterGroup, serializeQueryFilterGroup, type QueryFilterGroup } from '@/lib/queryBuilder';
import { ContactsFilterBar } from '../ContactsFilterBar';

const route = vi.hoisted(() => ({
  search: {} as Record<string, string | undefined>,
  navigate: vi.fn(),
}));
vi.mock('@/routes/_authenticated/w/$slug/crm/contacts/index', () => ({
  Route: { useSearch: () => route.search, useNavigate: () => route.navigate },
}));
vi.mock('@/hooks/useContactFilterOptions', () => ({ useContactFilterOptions: () => ({}) }));
vi.mock('@/hooks/queries/useCustomFields', () => ({
  useCustomFields: () => ({ fields: [{
    key: 'regions', display_label: 'Regions', field_type: 'multi_select',
    options: [{ value: 'na', label: 'North America' }, { value: 'eu', label: 'Europe' }],
  }] }),
}));

let root: Root;
const button = (label: string) => document.querySelector<HTMLButtonElement>('button[aria-label="' + label + '"]')!;
const action = (text: string) => Array.from(document.querySelectorAll('button')).find(b => b.textContent === text)!;
const option = (value: string) => document.querySelector<HTMLElement>('[cmdk-item][data-value="' + value + '"]')!;
const click = async (target: HTMLElement) => act(async () => target.click());
const filters = () => parseQueryFilterGroup(route.search.filters);

async function render(group?: QueryFilterGroup, loadingOwners = false) {
  if (group) route.search.filters = serializeQueryFilterGroup(group);
  await act(async () => root.render(
    <ContactsFilterBar workspaceId="workspace" searchInput={null} loadingOwners={loadingOwners} assignableMembers={loadingOwners ? [] : [
      { id: 'm1', display_name: 'Sam Lee', role: 'member', status: 'active', email: 'sam@example.test' },
    ]}>{null}</ContactsFilterBar>,
  ));
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  HTMLElement.prototype.scrollIntoView = vi.fn();
  root = createRoot(document.body.appendChild(document.createElement('div')));
  route.search = { search: 'triage', sort: 'name' };
  route.navigate.mockReset().mockImplementation(({ search }) => { route.search = search(route.search); });
});

afterEach(() => {
  act(() => root.unmount());
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

it('keeps owner avatars and status colors in selected values and both kinds of menu', async () => {
  route.search.owner = 'm1';
  route.search.stage = 'customer';
  route.search.status = 'in_progress';
  await render();
  for (const [label, value, indicator] of [
    ['Lifecycle stage', 'customer', '.bg-green-500'],
    ['Lead status', 'in_progress', '.bg-amber-500'],
    ['Owner', 'm1', '[data-slot="avatar"]'],
  ]) {
    const trigger = button('Edit ' + label + ' value');
    expect(trigger.querySelector(indicator)).toBeTruthy();
    await click(trigger);
    expect(option(value)?.querySelector(indicator), label).toBeTruthy();
    await click(trigger);
  }
  await click(button('Filters'));
  await click(action('Advanced filters'));
  expect(button('Filter 1 field').querySelector('svg')).toBeTruthy();
  expect(button('Owner value').querySelector('[data-slot="avatar"]')).toBeTruthy();
  expect(button('Lifecycle stage value').querySelector('.bg-green-500')).toBeTruthy();
  await click(button('Lead status value'));
  expect(option('in_progress').querySelector('.bg-amber-500')).toBeTruthy();
  await click(option('open'));
  expect(route.navigate).not.toHaveBeenCalled();
  await click(action('Apply filters'));
  expect(filters()?.rules).toEqual([
    { field: 'owner_member_id', operator: 'is', value: 'm1' },
    { field: 'lifecycle_stage', operator: 'is', value: 'customer' },
    { field: 'lead_status', operator: 'is', value: 'open' },
  ]);
  expect(route.search.stage).toBeUndefined();
  expect(route.search.status).toBeUndefined();
  expect(route.search.owner).toBeUndefined();
});

it('keeps separate legacy conditions outside an OR group and preserves search and sort on clear', async () => {
  route.search.stage = 'lead';
  const group: QueryFilterGroup = { logic: 'or', rules: [
    { field: 'email', operator: 'is_empty' }, { field: 'name', operator: 'contains', value: 'Taylor' },
  ] };
  await render(group);
  await click(button('Edit Lifecycle stage value'));
  await click(option('customer'));
  expect(route.search.stage).toBe('customer');
  expect(filters()).toEqual(group);
  await render();
  await click(action('Clear all'));
  expect(route.search).toEqual({ search: 'triage', sort: 'name' });
});

it('shows loading and resolves the owner menu without exposing an ID input', async () => {
  await render(undefined, true);
  await click(button('Filters'));
  await click(option('owner_member_id'));
  expect(document.querySelector('[role="status"]')?.textContent).toContain('Loading');
  expect(document.querySelector('input[aria-label="Owner value"]')).toBeNull();
  await render();
  await click(option('m1'));
  expect(filters()?.rules).toEqual([{ field: 'owner_member_id', operator: 'is', value: 'm1' }]);
});

it('adds and edits custom choices without losing an unloaded saved condition', async () => {
  const saved = { field: 'custom_properties.plan', operator: 'is_any_of' as const, values: ['a', 'b'] };
  await render({ logic: 'and', rules: [saved] });
  await click(button('Filters'));
  await click(option('custom_properties.regions'));
  await click(option('na'));
  await render();
  expect(button('Edit Regions value').textContent).toBe('North America');
  await click(button('Filters'));
  await click(action('Advanced filters'));
  await click(button('Regions value'));
  await click(option('eu'));
  await click(button('Regions value'));
  await click(action('Apply filters'));
  expect(filters()?.rules).toEqual([
    saved, { field: 'custom_properties.regions', operator: 'is_any_of', values: ['na', 'eu'] },
  ]);
});
