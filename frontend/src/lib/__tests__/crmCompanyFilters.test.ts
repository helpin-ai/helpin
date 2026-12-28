// @vitest-environment jsdom

import { afterEach, describe, expect, it } from 'vitest';

import {
  buildCompanyFilterDefinitions,
  companyFilterForDisplay,
  companyFilterForAPI,
  customPropertyColumnId,
  effectiveCompanyColumnVisibility,
  readCompanyFilters,
  readCompanyColumnVisibility,
  writeCompanyColumnVisibility,
} from '../crmCompanyFilters';
import { serializeQueryFilterGroup, type QueryFilterGroup } from '../queryBuilder';
import type { CRMCompanyFilterOptions } from '../crmTypes';
import type { AssignableMember } from '../types';
import type { CustomFieldDefinition } from '../customFields';

function definedField(field: Partial<CustomFieldDefinition>): CustomFieldDefinition {
  return { id: field.key ?? 'id', object_type: 'crm_company', key: 'key', label: '', display_label: '', description: '', field_type: 'text', options: [], position: 0, ...field };
}

describe('company filter values', () => {
  const field = 'custom_properties.employees_est';
  const fields = [{ field, type: 'number' as const, label: 'Employees' }];

  it('round-trips saved choices, exclusions, empty checks and ranges while the definitions load', () => {
    const group: QueryFilterGroup = { logic: 'and', rules: [
      { field: 'industry', operator: 'is_any_of', values: ['Software', 'Retail'] },
      { field: 'custom_properties.support_tools', operator: 'is_none_of', values: ['chat'] },
      { field: 'owner_member_id', operator: 'is_empty' },
      { field, operator: 'is_not_empty' },
      { field, operator: 'between', values: ['10', '50'] },
    ] };
    const saved = readCompanyFilters(serializeQueryFilterGroup(group));
    expect(companyFilterForDisplay(saved, [])).toEqual(group);
    expect(companyFilterForAPI(companyFilterForDisplay(saved, fields), fields)).toEqual(group);
  });

  it('matches equal numbers as an inclusive range, including zero, without mutating the draft', () => {
    const display: QueryFilterGroup = { logic: 'and', rules: [{ field, operator: 'is', value: '0' }] };
    const saved = companyFilterForAPI(display, fields);
    expect(saved?.rules).toEqual([{ field, operator: 'between', values: ['0', '0'] }]);
    expect(companyFilterForDisplay(saved, [])).toEqual(saved);
    expect(companyFilterForDisplay(saved, fields)).toEqual(display);
    expect(display.rules[0].operator).toBe('is');
    expect(companyFilterForAPI({ logic: 'and', rules: [{ field, operator: 'gt', value: ' 50 ' }] }, fields)?.rules[0].value).toBe('50');
  });

  it('skips incomplete and unsupported conditions', () => {
    expect(companyFilterForAPI({ logic: 'and', rules: [
      { field, operator: 'gt' }, { field, operator: 'between', values: ['10', ''] },
      { field: 'industry', operator: 'is_none_of', values: [] },
    ] }, fields)).toBeUndefined();
    expect(readCompanyFilters('{"logic":"and","rules":[{"field":"name","operator":"contains","value":"acme"}]}')).toBeUndefined();
  });

  it('preserves date operators and same-day ranges', () => {
    const field = 'custom_properties.renews_on';
    const fields = [{ field, type: 'date' as const, label: 'Renews on' }];
    const group: QueryFilterGroup = { logic: 'and', rules: [
      { field, operator: 'before', value: '2026-11-01' },
      { field, operator: 'between', values: ['2026-10-01', '2026-10-01'] },
    ] };
    expect(companyFilterForDisplay(readCompanyFilters(serializeQueryFilterGroup(group)), fields)).toEqual(group);
    expect(companyFilterForAPI(group, fields)).toEqual(group);
  });
});

describe('buildCompanyFilterDefinitions', () => {
  const options: CRMCompanyFilterOptions = {
    industries: [{ value: 'Software', count: 3 }],
    custom_properties: [
      { key: 'is_b2b', count: 2, value_type: 'boolean', values: [{ value: 'true', count: 2 }, { value: 'false', count: 1 }], has_more_values: false, numeric_count: 0 },
      { key: 'support_tools', count: 2, value_type: 'list', values: [{ value: 'zendesk', count: 2 }], has_more_values: false, numeric_count: 0 },
      { key: 'employees_est', count: 5, value_type: 'mixed', values: [{ value: '45', count: 1 }], has_more_values: false, numeric_count: 3, numeric_min: 8, numeric_max: 450 },
      { key: 'size_band', count: 5, value_type: 'text', values: [{ value: '11-50', count: 3 }], has_more_values: false, numeric_count: 1 },
    ],
    scanned_companies: 3,
    truncated: false,
  };
  const members = [{ id: 'm1', display_name: 'Ada Lovelace', email: 'ada@example.com' }] as AssignableMember[];

  it('puts Owner first, then Industry, then custom properties with readable labels', () => {
    const definitions = buildCompanyFilterDefinitions(options, members);
    expect(definitions.map((definition) => definition.label)).toEqual(['Owner', 'Industry', 'Is b2b', 'Support tools', 'Employees est', 'Size band']);
    expect(definitions[0].options).toEqual([{ value: 'm1', label: 'Ada Lovelace' }]);
    expect(definitions.filter((definition) => definition.type !== 'number').every((definition) => definition.operators?.includes('is_any_of'))).toBe(true);
    expect(definitions[2].field).toBe('custom_properties.is_b2b');
    expect(definitions[2].options?.map((option) => option.label)).toEqual(['Yes', 'No']);
    expect(definitions[3].options).toEqual([{ value: 'zendesk', label: 'zendesk' }]);
  });

  it('filters mostly numeric keys as numbers and notes skipped values', () => {
    const definitions = buildCompanyFilterDefinitions(options, members);
    const employees = definitions.find((definition) => definition.field === 'custom_properties.employees_est');
    const sizeBand = definitions.find((definition) => definition.field === 'custom_properties.size_band');
    expect(employees).toMatchObject({ type: 'number', note: '2 not numeric' });
    expect(sizeBand?.type).toBe('enum');
  });

  it('lists defined fields first, typed by definition, and groups the rest as not defined', () => {
    const fields = [
      definedField({ key: 'renews_on', display_label: 'Renews on', field_type: 'date' }),
      definedField({ key: 'size_band', display_label: 'Size', field_type: 'select', options: [{ value: '11-50', label: 'Small' }] }),
    ];
    const definitions = buildCompanyFilterDefinitions(options, members, fields);
    expect(definitions.map((definition) => [definition.label, definition.group])).toEqual([
      ['Owner', undefined], ['Industry', undefined], ['Renews on', 'Fields'], ['Size', 'Fields'],
      ['Is b2b', 'Not defined'], ['Support tools', 'Not defined'], ['Employees est', 'Not defined'],
    ]);
    expect(definitions[2].type).toBe('date');
    expect(definitions[3]).toMatchObject({ options: [{ value: '11-50', label: 'Small' }], type: 'enum' });
  });

  it('still offers Owner before filter options load', () => {
    expect(buildCompanyFilterDefinitions(undefined, members).map((definition) => definition.field)).toEqual(['owner_member_id', 'industry']);
  });
});

describe('company column visibility', () => {
  afterEach(() => window.localStorage.clear());

  it('hides custom property columns until the user shows them', () => {
    const fit = customPropertyColumnId('fit');
    const batch = customPropertyColumnId('batch');
    expect(effectiveCompanyColumnVisibility({ [fit]: true, industryName: false }, [fit, batch])).toEqual({
      [fit]: true,
      [batch]: false,
      industryName: false,
    });
  });

  it('saves visibility per workspace and ignores malformed storage', () => {
    writeCompanyColumnVisibility('ws-1', { 'cp:fit': true });
    expect(readCompanyColumnVisibility('ws-1')).toEqual({ 'cp:fit': true });
    expect(readCompanyColumnVisibility('ws-2')).toEqual({});
    window.localStorage.setItem('helpin.crm.companies.columns.v1:ws-3', '{"cp:fit":"yes","name":false}');
    expect(readCompanyColumnVisibility('ws-3')).toEqual({ name: false });
    window.localStorage.setItem('helpin.crm.companies.columns.v1:ws-4', 'not json');
    expect(readCompanyColumnVisibility('ws-4')).toEqual({});
  });
});
