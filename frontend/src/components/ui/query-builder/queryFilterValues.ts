import { isQueryFilterRuleComplete, operatorUsesRange, operatorUsesValueList, type QueryBuilderFieldDefinition, type QueryFilterRule } from '@/lib/queryBuilder';

/** Preserve free entry for custom properties with no known choices. Never ask for a raw member or stage ID. */
export function usesChoices(field: QueryBuilderFieldDefinition, rule: QueryFilterRule) {
  return !!field.options?.length || field.type === 'member' || (field.type === 'enum' &&
    (!operatorUsesValueList(rule.operator) || !field.field.startsWith('custom_properties.')));
}

/** Ungrouped fields first, then custom fields in their existing order. */
export function groupFields<T extends QueryBuilderFieldDefinition>(fields: T[]) {
  const groups = new Map<string, T[]>([['', []]]);
  for (const field of fields) {
    const group = field.group ?? '';
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group)!.push(field);
  }
  return [...groups].filter(([, entries]) => entries.length > 0);
}

/** Keep saved conditions visible while workspace field definitions load. */
export function missingField(rule: QueryFilterRule): QueryBuilderFieldDefinition {
  return {
    field: rule.field,
    label: rule.field.replace(/^custom_properties\./, '').replaceAll('_', ' '),
    type: 'text',
    operators: [rule.operator],
  };
}

export function valueLabel(field: QueryBuilderFieldDefinition, rule: QueryFilterRule) {
  const values = rule.values ?? (rule.value ? [rule.value] : []);
  return values.map(value => {
    if (field.type === 'date' && /^\d{4}-\d{2}-\d{2}$/.test(value)) {
      return new Date(value + 'T12:00:00').toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
    }
    return field.options?.find(option => option.value === value)?.label ?? value;
  }).join(operatorUsesRange(rule.operator) ? ' – ' : ', ');
}

export function rangeReversed(field: QueryBuilderFieldDefinition, rule: QueryFilterRule) {
  if (!operatorUsesRange(rule.operator) || !isQueryFilterRuleComplete(rule)) return false;
  const [start, end] = rule.values!;
  return field.type === 'number' ? Number(start) > Number(end) : start > end;
}
