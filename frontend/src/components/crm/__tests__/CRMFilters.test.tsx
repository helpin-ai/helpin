// @vitest-environment jsdom
import { act, useState } from 'react';
import { buildCompanyFilterDefinitions } from '@/lib/crmCompanyFilters';
import type { CRMPipeline } from '@/lib/crmTypes';
import { CompaniesFilterBar } from '../CompaniesFilterBar';
import { DealsFilterBar } from '../DealsFilterBar';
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
  expect(filters()?.rules).toEqual([{ field: 'owner_member_id', operator: 'is_any_of', values: ['m1'] }]);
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

const members = ['Alex Quinn', 'Bea Fox', 'Casey Yu', 'Dev Park'].map((display_name, i) => ({
  id: 'm' + i, display_name, role: 'member', status: 'active' as const, email: 'member' + i + '@example.test',
}));
const companyFields = buildCompanyFilterDefinitions({
  industries: [{ value: 'Design', count: 2 }],
  custom_properties: [], scanned_companies: 2, truncated: false,
}, members);
const industry = { field: 'industry', operator: 'is_any_of' as const, values: ['Design'] };
const owners = { field: 'owner_member_id', operator: 'is_any_of' as const, values: ['m3', 'm1'] };

function CompanyFilters({ onApply }: { onApply: (value?: QueryFilterGroup) => void }) {
  const [value, setValue] = useState<QueryFilterGroup | undefined>({ logic: 'and', rules: [owners, industry] });
  return <CompaniesFilterBar definitions={companyFields} members={members} loadingOwners={false}
    value={value} onChange={next => { setValue(next); onApply(next); }}
    search="" onSearch={vi.fn()} groupBy="none" onGroupBy={vi.fn()}>{null}</CompaniesFilterBar>;
}

it('keeps Group by beside search as a single choice outside the applied conditions', async () => {
  const changeGroup = vi.fn();
  const onApply = vi.fn();
  await act(async () => root.render(
    <CompaniesFilterBar definitions={companyFields} members={members} loadingOwners={false}
      search="" onSearch={vi.fn()} groupBy="none" onGroupBy={changeGroup} onChange={onApply}>{null}</CompaniesFilterBar>,
  ));
  const group = button('Group by: None');
  expect(group.closest('header')?.querySelector('[placeholder="Search companies"]')).toBeTruthy();
  await click(group);
  expect(document.querySelector('[data-slot="selection-checkbox"]')).toBeNull();
  await click(option('industry'));
  expect(changeGroup).toHaveBeenCalledWith('industry');
  expect(group.getAttribute('aria-expanded')).toBe('false');
  expect(onApply).not.toHaveBeenCalled();
});

it('allows a removed owner to be deselected without displaying a raw ID or dropping active owners', async () => {
  await render({ logic: 'and', rules: [{ ...owners, values: ['retired-user-id', 'm1'] }] });
  await click(button('Edit Owner value'));
  const retired = option('retired-user-id');
  expect(retired.textContent).toBe('Unknown owner');
  expect(retired.getAttribute('aria-checked')).toBe('true');
  await click(retired);
  expect(filters()?.rules).toEqual([{ ...owners, values: ['m1'] }]);
  expect(option('retired-user-id')).toBeNull();
});

it('keeps checked members in place during edits, then brings them to the top on reopen', async () => {
  const onApply = vi.fn();
  await act(async () => root.render(<CompanyFilters onApply={onApply} />));
  const owner = button('Edit Owner value');
  expect(owner.textContent).toContain('2 people');
  expect(owner.getAttribute('aria-description')).toBe('2 selected. Dev Park, Bea Fox');
  await click(owner);
  const order = () => Array.from(document.querySelectorAll('[cmdk-item]'), el => el.getAttribute('data-value'));
  expect(order()).toEqual(['m3', 'm1', 'm0', 'm2']);
  expect(option('m2').getAttribute('aria-checked')).toBe('false');
  expect(document.querySelectorAll('[data-slot="selection-checkbox"]')).toHaveLength(4);
  await click(option('m2'));
  expect(order()).toEqual(['m3', 'm1', 'm0', 'm2']);
  await click(option('m0'));
  expect(owner.textContent).toContain('4 people');
  expect(owner.querySelectorAll('[data-slot="avatar"]')).toHaveLength(3);
  await click(action('Done'));
  await click(owner);
  expect(order()).toEqual(['m3', 'm1', 'm2', 'm0']);
  await click(button('Clear Owner selections'));
  expect(onApply).toHaveBeenLastCalledWith({ logic: 'and', rules: [industry] });
  expect(document.querySelector('[data-slot="selection-footer"]')?.textContent).toContain('Select one or more');
  await click(option('m1'));
  expect(onApply).toHaveBeenLastCalledWith({ logic: 'and', rules: [{ ...owners, values: ['m1'] }, industry] });
  await click(action('Done'));
  expect(owner.textContent).toContain('Bea Fox');
  await click(button('Filters'));
  expect(option('owner_member_id')).toBeNull();
  expect(option('industry')).toBeNull();
});

it('stages clearing company filters and preserves the applied choices on Cancel', async () => {
  const onApply = vi.fn();
  await act(async () => root.render(<CompanyFilters onApply={onApply} />));
  const advanced = async () => { await click(button('Filters')); await click(action('Advanced filters')); };
  await advanced();
  expect(button('Owner value').textContent).toContain('2 people');
  await click(button('Owner value'));
  await click(option('m0'));
  await click(action('Done'));
  expect(button('Owner value').textContent).toContain('3 people');
  expect(button('Edit Owner value').textContent).toContain('2 people');
  await click(action('Clear all filters'));
  await click(action('Cancel'));
  expect(onApply).not.toHaveBeenCalled();
  await advanced();
  expect(button('Owner value').textContent).toContain('2 people');
  await click(action('Clear all filters'));
  expect(onApply).not.toHaveBeenCalled();
  await click(action('Apply filters'));
  expect(onApply).toHaveBeenCalledWith(undefined);
  expect(button('Edit Owner value')).toBeNull();
});

it('renders the same stage colors, labels and counts in quick and advanced deal filters', async () => {
  const pipeline: CRMPipeline = {
    id: 'sales', workspace_id: 'workspace', name: 'Sales', is_default: true, position: 0,
    default_commercial_motion: 'new_business', deal_count: 0, created_at: '', updated_at: '',
    stages: ['New', 'Demo', 'Review'].map((name, position) => ({
      id: name, name, pipeline_id: 'sales', position, probability: 20, stage_type: 'open',
      color: '#887766', created_at: '', updated_at: '',
    })),
  };
  function Deals() {
    const [value, setValue] = useState<QueryFilterGroup>();
    return <DealsFilterBar members={members} pipeline={pipeline} onPipelineChange={vi.fn()}
      value={value} onChange={setValue} searchInput={null}>{null}</DealsFilterBar>;
  }
  await act(async () => root.render(<Deals />));
  await click(button('Filters'));
  await click(option('stage_id'));
  await click(option('New'));
  await click(option('Demo'));
  const stage = button('Edit Stage value');
  expect(stage.textContent).toBe('New, Demo');
  expect(stage.querySelectorAll('[style*="background-color"]')).toHaveLength(2);
  await click(option('Review'));
  expect(stage.textContent).toContain('+2 more');
  await click(action('Done'));
  await click(button('Filters'));
  await click(action('Advanced filters'));
  expect(button('Stage value').getAttribute('aria-description')).toBe('3 selected. New, Demo, Review');
  await click(button('Stage value'));
  expect(option('Review').getAttribute('aria-checked')).toBe('true');
  expect(option('Review').querySelector('[style*="background-color"]')).toBeTruthy();
});
