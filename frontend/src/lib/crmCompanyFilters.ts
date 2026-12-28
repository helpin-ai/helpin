import type { VisibilityState } from '@tanstack/react-table';
import { buildAssignableMemberOptions } from '@/lib/assignableMembers';
import { customPropertyLabel, customPropertyOptionLabel, isNumericCustomProperty } from '@/lib/crmCustomProperties';
import type { CRMCompanyFilterOptions, CRMCustomPropertySummary } from '@/lib/crmTypes';
import { DEFINED_FIELDS_GROUP, UNDEFINED_FIELDS_GROUP, customFieldQueryField, type CustomFieldDefinition } from '@/lib/customFields';
import { normalizeQueryFilterGroup, parseQueryFilterGroup, type QueryBuilderFieldDefinition, type QueryFilterGroup, type QueryFilterOperator } from '@/lib/queryBuilder';
import type { AssignableMember } from '@/lib/types';

const CUSTOM_PROPERTY_COLUMN_PREFIX = 'cp:';

/** Table column id for a custom property key. */
export function customPropertyColumnId(key: string): string {
  return `${CUSTOM_PROPERTY_COLUMN_PREFIX}${key}`;
}

const COLUMN_STORAGE_PREFIX = 'helpin.crm.companies.columns.v1:';

/** Column visibility the user chose for a workspace's company list. */
export function readCompanyColumnVisibility(workspaceId: string): VisibilityState {
  if (!workspaceId) return {};
  try {
    const raw = window.localStorage.getItem(COLUMN_STORAGE_PREFIX + workspaceId);
    const parsed: unknown = raw ? JSON.parse(raw) : {};
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
    return Object.fromEntries(
      Object.entries(parsed as Record<string, unknown>).filter((entry): entry is [string, boolean] => typeof entry[1] === 'boolean'),
    );
  } catch {
    return {};
  }
}

export function writeCompanyColumnVisibility(workspaceId: string, visibility: VisibilityState): void {
  if (!workspaceId) return;
  try {
    window.localStorage.setItem(COLUMN_STORAGE_PREFIX + workspaceId, JSON.stringify(visibility));
  } catch {
    // Storage can be unavailable (private mode, quota); visibility then lasts for the session.
  }
}

/**
 * Applies defaults to saved visibility: custom property columns stay hidden
 * until the user shows them, so new keys never widen the table on their own.
 */
export function effectiveCompanyColumnVisibility(saved: VisibilityState, customColumnIds: string[]): VisibilityState {
  const visibility: VisibilityState = {};
  for (const id of customColumnIds) visibility[id] = false;
  return { ...visibility, ...saved };
}

const choices: QueryFilterOperator[] = ['is_any_of', 'is_none_of', 'is_empty', 'is_not_empty'];
const numbers: QueryFilterOperator[] = ['gt', 'gte', 'lt', 'lte', 'is', 'between', 'is_not_empty', 'is_empty'];
const dates: QueryFilterOperator[] = ['before', 'on_or_before', 'after', 'on_or_after', 'on', 'between', 'is_not_empty', 'is_empty'];

interface CompanyQueryField extends QueryBuilderFieldDefinition {
  note?: string;
}

function propertyOptions(summary?: CRMCustomPropertySummary) {
  return summary?.values.map(({ value }) => ({ value, label: customPropertyOptionLabel(summary, value) })) ?? [];
}

export function buildCompanyFilterDefinitions(
  options: CRMCompanyFilterOptions | undefined,
  members: AssignableMember[],
  fields: CustomFieldDefinition[] = [],
): CompanyQueryField[] {
  const definitions: CompanyQueryField[] = [
    {
      field: 'owner_member_id', label: 'Owner', type: 'member', operators: choices,
      options: buildAssignableMemberOptions(members).map(member => ({ value: member.id, label: member.name })),
    },
    {
      field: 'industry', label: 'Industry', type: 'enum', operators: choices,
      options: options?.industries.map(({ value }) => ({ value, label: value })) ?? [],
    },
  ];
  const summaries = new Map(options?.custom_properties.map(summary => [summary.key, summary]));
  for (const field of fields) {
    const definition = customFieldQueryField(field, DEFINED_FIELDS_GROUP);
    // Companies offer the observed values for defined text fields too.
    if (definition.type === 'text') {
      definitions.push({ ...definition, type: 'enum', operators: choices, options: propertyOptions(summaries.get(field.key)) });
    } else if (definition.type === 'number' || definition.type === 'date') {
      definitions.push({ ...definition, operators: definition.type === 'number' ? numbers : dates });
    } else definitions.push(definition);
    summaries.delete(field.key);
  }
  for (const summary of summaries.values()) {
    const base = {
      field: 'custom_properties.' + summary.key,
      label: customPropertyLabel(summary.key),
      group: fields.length ? UNDEFINED_FIELDS_GROUP : undefined,
    };
    if (isNumericCustomProperty(summary)) {
      const skipped = summary.count - summary.numeric_count;
      definitions.push({ ...base, type: 'number', operators: numbers, note: skipped > 0 ? skipped + ' not numeric' : undefined });
    } else {
      definitions.push({ ...base, type: 'enum', operators: choices, options: propertyOptions(summary) });
    }
  }
  return definitions;
}

/** Accept the list's saved operators even before custom field metadata loads. */
export function readCompanyFilters(raw?: string) {
  const group = parseQueryFilterGroup(raw);
  if (!group) return;
  return normalizeQueryFilterGroup({ ...group, rules: group.rules.filter(({ operator }) =>
    choices.includes(operator) || dates.includes(operator) || (operator !== 'is' && numbers.includes(operator)),
  ) });
}

// Numeric custom properties are stored as text. Matching an inclusive range of
// one number keeps 40 and 40.0 equivalent, including on previously saved links.
export function companyFilterForDisplay(group: QueryFilterGroup | undefined, fields: QueryBuilderFieldDefinition[]) {
  if (!group) return;
  const numeric = new Set(fields.filter(field => field.type === 'number').map(field => field.field));
  return { ...group, rules: group.rules.map(rule => {
    if (numeric.has(rule.field) && rule.operator === 'between' && rule.values?.length === 2 && rule.values[0] === rule.values[1]) {
      return { field: rule.field, operator: 'is' as const, value: rule.values[0] };
    }
    return rule;
  }) };
}

export function companyFilterForAPI(group: QueryFilterGroup | undefined, fields: QueryBuilderFieldDefinition[]) {
  if (!group) return;
  const numeric = new Set(fields.filter(field => field.type === 'number').map(field => field.field));
  return normalizeQueryFilterGroup({ ...group, rules: group.rules.map(rule =>
    rule.operator === 'is' && rule.value && numeric.has(rule.field)
      ? { field: rule.field, operator: 'between', values: [rule.value, rule.value] }
      : rule,
  ) });
}
