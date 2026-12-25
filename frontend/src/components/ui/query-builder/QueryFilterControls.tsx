import type { ComponentProps, ReactElement, ReactNode } from 'react';
import { useState } from 'react';
import { ArrowDown01Icon, ArrowRight01Icon, Cancel01Icon, Settings02Icon } from '@/lib/icons';
import {
  getOperatorsForField, operatorUsesRange, operatorUsesValue, operatorUsesValueList,
  QUERY_FILTER_OPERATOR_LABELS, type QueryBuilderFieldDefinition, type QueryFilterOperator, type QueryFilterRule,
} from '@/lib/queryBuilder';
import { FilterSelection, FilterSelectionFooter, SelectionDetails } from '@/components/design-system/filter-selection';
import { selectedChoices, selectionDescription } from '@/components/design-system/filterChoices';
import { rangeReversed, usesChoices, groupFields } from './queryFilterValues';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { QuietUnderlineInput } from '@/components/design-system/quiet';
import {
  QuietDropdown, QuietDropdownContent, QuietDropdownEmpty, QuietDropdownGroup,
  QuietDropdownItem, QuietDropdownOptions, type QuietDropdownOption, type QuietDropdownProps,
} from '@/components/design-system/quiet-dropdown';

export interface QueryMenuField extends QueryBuilderFieldDefinition {
  icon?: ReactNode;
  loading?: boolean;
  note?: string;
  menuWidth?: string;
  options?: QuietDropdownOption[];
}

type PickerProps = Pick<QuietDropdownProps, 'open' | 'onOpenChange' | 'contentProps'>;

const submenuArrow = <ArrowRight01Icon className="ml-auto size-3 text-quiet-muted" />;

export function AddFilterMenu({ fields, onAdd, onAdvanced, onCloseAutoFocus }: {
  fields: QueryMenuField[];
  onAdd: (field: QueryMenuField) => void;
  onAdvanced: () => void;
  onCloseAutoFocus: ComponentProps<typeof QuietDropdownContent>['onCloseAutoFocus'];
}) {
  return (
    <QuietDropdownContent aria-label="Add filter" className="w-[258px] gap-0" onCloseAutoFocus={onCloseAutoFocus}>
      <QuietDropdownOptions searchPlaceholder="Filter by…" listClassName="max-h-[278px]">
        <QuietDropdownEmpty>No matching fields</QuietDropdownEmpty>
        {groupFields(fields).map(([group, entries]) => (
          <QuietDropdownGroup key={group} heading={group || undefined}>
            {entries.map(field => (
              <QuietDropdownItem key={field.field} value={field.field} keywords={[field.label, group]}
                indicator={submenuArrow} onSelect={() => onAdd(field)}>
                {field.icon}<span className="min-w-0 flex-1 truncate">{field.label}</span>
              </QuietDropdownItem>
            ))}
          </QuietDropdownGroup>
        ))}
      </QuietDropdownOptions>
      <div className="shrink-0 border-t border-quiet-divider-strong p-1">
        <button type="button" className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-sm text-quiet-text-secondary hover:bg-quiet-hover focus-visible:bg-quiet-hover" onClick={onAdvanced}>
          <Settings02Icon className="size-[15px]" />Advanced filters
        </button>
      </div>
    </QuietDropdownContent>
  );
}

export function FieldPicker({ fields, field, onSelect, trigger, arrows = false, ...picker }: PickerProps & {
  arrows?: boolean;
  fields: QueryMenuField[];
  field: string;
  onSelect: (field: string) => void;
  trigger: ReactElement;
}) {
  const groups = groupFields(fields).map(([id, entries]) => ({
    id, label: id || undefined,
    options: entries.map(entry => ({
      value: entry.field, label: entry.label, leading: entry.icon, indicator: arrows ? submenuArrow : undefined,
    })),
  }));
  return <QuietDropdown {...picker} label="Filter field" trigger={trigger} selected={[field]}
    groups={groups} searchPlaceholder="Find a field…" onSelect={onSelect} />;
}

export function ComparisonPicker({ field, operator, onSelect, trigger, ...picker }: PickerProps & {
  field: QueryMenuField;
  operator: QueryFilterOperator;
  onSelect: (operator: QueryFilterOperator) => void;
  trigger: ReactElement;
}) {
  return <QuietDropdown {...picker} label={field.label + ' comparison'} contentClassName="w-44"
    selected={[operator]} trigger={trigger} onSelect={value => onSelect(value as QueryFilterOperator)}
    options={getOperatorsForField(field).map(value => ({ value, label: QUERY_FILTER_OPERATOR_LABELS[value] }))} />;
}

type ValueProps = {
  field: QueryMenuField;
  rule: QueryFilterRule;
  onChange: (rule: QueryFilterRule) => void;
};

// Matches _maxAnyOfValues in server/internal/querybuilder/builder.go.
const choiceLimit = 50;

export function ChoicePicker({ field, rule, onChange, className, arrow, inline = false, ...picker }: ValueProps & PickerProps & {
  className: string;
  arrow: ReactNode;
  inline?: boolean;
}) {
  const [localOpen, setLocalOpen] = useState(false);
  const open = picker.open ?? localOpen;
  const setOpen = picker.onOpenChange ?? setLocalOpen;
  const list = operatorUsesValueList(rule.operator);
  const selected = list ? rule.values ?? [] : rule.value ? [rule.value] : [];
  const missing = field.type === 'member' ? 'Unknown owner' : field.field === 'stage_id' ? 'Unknown stage' : undefined;
  const choices = field.options ?? [];
  const items = selectedChoices(choices, selected, missing);
  // A saved choice can outlive a member, stage, or sampled property. Let users remove it individually.
  const unavailable = list && open && !field.loading
    ? items.filter(item => !choices.some(option => option.value === item.value)) : [];
  const options = unavailable.length ? [...unavailable, ...choices] : choices;
  const label = inline ? 'Edit ' + field.label + ' value' : field.label + ' value';
  const placeholder = list ? 'Select values' : field.placeholder || 'Choose value';
  function select(value: string) {
    if (!list) return onChange({ ...rule, value });
    const values = selected.includes(value) ? selected.filter(v => v !== value) : [...selected, value];
    onChange({ ...rule, values });
  }
  return <QuietDropdown {...picker} label={field.label}
    trigger={<button type="button" aria-label={label} aria-description={selectionDescription(items)}
      title={items.length === 1 ? items[0].label : undefined} className={className}>
      <FilterSelection items={items} people={field.type === 'member'} placeholder={placeholder} />{arrow}
    </button>}
    triggerWrapper={list ? button => <SelectionDetails open={open} items={items}>{button}</SelectionDetails> : undefined}
    open={open} onOpenChange={setOpen}
    options={list && selected.length >= choiceLimit
      ? options.map(option => selected.includes(option.value) ? option : { ...option, disabled: true })
      : options}
    loading={field.loading} selected={selected} multiple={list} selectedFirst
    contentClassName={cn('gap-0', field.menuWidth)} onSelect={select}
    footer={list ? (
      <FilterSelectionFooter label={field.label} count={selected.length} limit={choiceLimit}
        onClear={() => onChange({ ...rule, values: [] })} onDone={() => setOpen(false)} />
    ) : !inline && selected.length > 0 && (
      <button type="button" className="w-full rounded-md px-2 py-1.5 text-left text-sm text-quiet-text-secondary hover:bg-quiet-hover"
        onClick={() => { onChange({ field: rule.field, operator: rule.operator }); setOpen(false); }}>
        Clear value
      </button>
    )} />;
}

export function QueryValueInputs({ field, rule, onChange, autoFocus }: ValueProps & { autoFocus?: boolean }) {
  const range = operatorUsesRange(rule.operator);
  const list = operatorUsesValueList(rule.operator);
  const number = field.type === 'number';
  const date = field.type === 'date';
  const values = range ? [rule.values?.[0] ?? '', rule.values?.[1] ?? ''] :
    [list ? rule.values?.[0] ?? '' : rule.value ?? ''];
  return <>
    <div className={cn('grid min-w-0 gap-2', range && (!date || autoFocus) && 'grid-cols-2')}>
      {values.map((value, i) => {
        const label = range ? (i ? 'maximum' : 'minimum') : 'value';
        return (
          <label key={label} className="min-w-0 text-xs text-quiet-text-tertiary">
            {range && autoFocus && (i ? 'To' : 'From')}
            <QuietUnderlineInput aria-label={field.label + ' ' + label} className="h-8 min-w-0 text-sm text-quiet-text-primary"
              type={number ? 'number' : date ? 'date' : 'text'} step={number ? 'any' : undefined}
              autoFocus={autoFocus && i === 0} placeholder={range ? label : field.placeholder ?? 'Enter value'}
              value={value} onChange={event => {
                const next = event.target.value;
                if (range) onChange({ ...rule, values: values.map((prev, n) => n === i ? next : prev) });
                else if (list) onChange({ ...rule, values: next ? [next] : [] });
                else onChange({ ...rule, value: next });
              }} />
          </label>
        );
      })}
    </div>
    {field.note && <p className="mt-1 text-xs text-quiet-text-tertiary">{field.note}</p>}
    {rangeReversed(field, rule) && <p role="alert" className="mt-1 text-xs text-destructive">The end must be at least the start.</p>}
  </>;
}

const selectClass = 'flex h-8 w-full min-w-0 items-center gap-1.5 border-b border-quiet-field px-0.5 text-left text-sm text-quiet-text-primary hover:border-quiet-text-tertiary focus-visible:border-b-2 focus-visible:border-quiet-text-primary focus-visible:outline-none data-[state=open]:border-b-2 data-[state=open]:border-quiet-text-primary';
const down = <ArrowDown01Icon className="ml-auto size-3.5 shrink-0 text-quiet-text-tertiary" />;

export function AdvancedRule({ index, rule, field, fields, onChange, onFieldChange, onOperatorChange, onRemove, canRemove, logic }: ValueProps & {
  index: number;
  fields: QueryMenuField[];
  onFieldChange: (key: string) => void;
  onOperatorChange: (op: QueryFilterOperator) => void;
  onRemove: () => void;
  canRemove: boolean;
  logic: string;
}) {
  const name = 'Filter ' + (index + 1);
  return (
    <div className="grid grid-cols-[1fr_28px] items-center gap-x-3 gap-y-2 border-b border-quiet-divider-light pb-3 last:border-0 min-[596px]:grid-cols-[42px_minmax(0,1.08fr)_minmax(0,0.84fr)_minmax(0,1.2fr)_24px] min-[596px]:border-0 min-[596px]:pb-0">
      <span className="text-ui text-quiet-text-tertiary">{index ? logic : 'Where'}</span>
      <FieldPicker field={field.field} fields={fields} onSelect={onFieldChange}
        trigger={<button type="button" role="combobox" title={field.label} aria-label={name + ' field'} aria-description={field.label} className={cn(selectClass, 'max-[596px]:col-span-full')}>
          {field.icon}<span className="truncate">{field.label}</span>{down}
        </button>} />
      <ComparisonPicker field={field} operator={rule.operator} onSelect={onOperatorChange}
        trigger={<button type="button" role="combobox" aria-label={name + ' operator'} aria-description={QUERY_FILTER_OPERATOR_LABELS[rule.operator]} className={cn(selectClass, 'max-[596px]:col-span-full')}>
          <span className="truncate">{QUERY_FILTER_OPERATOR_LABELS[rule.operator]}</span>{down}
        </button>} />
      <div className="min-w-0 max-[596px]:col-span-full">
        {operatorUsesValue(rule.operator) && (usesChoices(field, rule)
          ? <ChoicePicker field={field} rule={rule} onChange={onChange} className={selectClass} arrow={down} />
          : <QueryValueInputs field={field} rule={rule} onChange={onChange} />)}
      </div>
      <Button type="button" variant="ghost" size="icon" className="size-6 max-[596px]:col-start-2 max-[596px]:row-start-1"
        aria-label={'Remove filter ' + (index + 1)} disabled={!canRemove} onClick={onRemove}>
        <Cancel01Icon className="size-3.5" />
      </Button>
    </div>
  );
}
