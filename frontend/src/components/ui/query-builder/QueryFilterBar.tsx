import { useRef, useState, type ReactNode } from 'react';
import { ArrowDown01Icon, Cancel01Icon } from '@/lib/icons';
import {
  getDefaultOperator, getOperatorsForField, normalizeQueryFilterGroup,
  operatorUsesRange, operatorUsesValue, operatorUsesValueList, QUERY_FILTER_OPERATOR_LABELS,
  type QueryFilterGroup, type QueryFilterRule,
} from '@/lib/queryBuilder';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import {
  QuietDropdownContent, QuietDropdownRoot, QuietDropdownTrigger,
  type QuietDropdownProps,
} from '@/components/design-system/quiet-dropdown';
import { TableToolbar } from '@/components/design-system/table-toolbar';
import { QuietFilteredEmptyState } from '@/components/design-system/quiet';
import { missingField, rangeReversed, usesChoices, valueLabel } from './queryFilterValues';
import { QueryBuilderPopover } from './QueryBuilderPopover';
import {
  ChoicePicker, ComparisonPicker, FieldPicker, QueryValueInputs, type QueryMenuField,
} from './QueryFilterControls';

export function QueryFilterEmptyState({ entity, search, hasFilters, onClear }: {
  entity: string;
  search?: string;
  hasFilters: boolean;
  onClear: () => void;
}) {
  const hasSearch = !!search?.trim();
  return <QuietFilteredEmptyState title={'No matching ' + entity}
    description={hasFilters ? 'Try another value or remove a filter.' : 'Try a different search.'}
    clearLabel={hasSearch ? (hasFilters ? 'Clear search and filters' : 'Clear search') : 'Clear filters'}
    onClear={onClear} />;
}

type Part = 'field' | 'operator' | 'value';
type Editor = { index: number; part: Part; draft?: QueryFilterRule; vacant?: boolean };
type FilterBarProps = {
  fields: QueryMenuField[];
  value?: QueryFilterGroup;
  onChange: (group?: QueryFilterGroup) => void;
  search: ReactNode;
  prefix?: ReactNode;
  footer?: ReactNode;
  padded?: boolean;
  children: ReactNode;
  label: string;
  /** Separate exact-match conditions on older links that also contain an OR group. */
  scope?: { field: string; value: string; setValue: (value?: string) => void }[];
  onClearAll?: () => void;
  uniqueFields?: boolean;
};

function newRule(field: QueryMenuField): QueryFilterRule {
  return {
    field: field.field,
    operator: field.type === 'text' && getOperatorsForField(field).includes('contains') ? 'contains' : getDefaultOperator(field),
  };
}

function TypedValue({ field, rule, apply, close }: {
  field: QueryMenuField;
  rule: QueryFilterRule;
  apply: (rule: QueryFilterRule) => void;
  close: () => void;
}) {
  const [draft, setDraft] = useState(rule);
  const ready = normalizeQueryFilterGroup({ logic: 'and', rules: [draft] })?.rules[0];
  const valid = ready && !rangeReversed(field, draft);
  return (
    <form className="flex min-w-0 flex-col gap-3 overflow-auto p-3.5" onSubmit={event => {
      event.preventDefault();
      if (valid) apply(ready);
    }}>
      <div className="flex flex-wrap items-center gap-1.5 text-sm font-medium">
        {field.icon}{field.label}
        <span className="text-quiet-text-tertiary">{QUERY_FILTER_OPERATOR_LABELS[draft.operator]}</span>
      </div>
      <QueryValueInputs field={field} rule={draft} onChange={setDraft} autoFocus />
      <div className="flex justify-end gap-1">
        <Button type="button" variant="ghost" size="sm" onClick={close}>Cancel</Button>
        <Button type="submit" size="sm" disabled={!valid}>Apply</Button>
      </div>
    </form>
  );
}

const segment = 'inline-flex min-h-7 min-w-0 items-center justify-center gap-1.5 whitespace-nowrap px-2 text-quiet-text-secondary hover:bg-quiet-hover hover:text-quiet-text-primary focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring data-[state=open]:bg-quiet-hover max-sm:min-h-8 max-sm:px-1.5';
const chevron = <ArrowDown01Icon className="size-3 shrink-0 text-quiet-text-tertiary max-[400px]:hidden" />;

function FilterPill({ field, fields, rule, editing, edit, commit, remove, fixed, restoreFocus }: {
  field: QueryMenuField;
  fields: QueryMenuField[];
  rule: QueryFilterRule;
  editing?: Part;
  edit: (part: Part, draft?: QueryFilterRule) => void;
  commit: (rule: QueryFilterRule) => void;
  remove: () => void;
  fixed: boolean;
  restoreFocus: () => void;
}) {
  const pill = useRef<HTMLDivElement>(null);
  const shown = valueLabel(field, rule);
  const valueClass = cn(segment, 'max-w-56 border-l border-border font-semibold', shown && 'text-quiet-text-primary');
  const contentProps: QuietDropdownProps['contentProps'] = {
    onInteractOutside: event => {
      if (pill.current?.contains(event.target as Node)) event.preventDefault();
    },
    onCloseAutoFocus: event => {
      // Radix restores focus after the next menu may already have opened.
      if (document.activeElement?.closest('[data-slot="popover-content"][data-state="open"]')) event.preventDefault();
      // Canceling a new condition unmounts its trigger.
      if (!pill.current && document.activeElement === document.body) restoreFocus();
    },
  };
  const bind = (part: Part) => ({
    open: editing === part,
    onOpenChange: (next: boolean) => edit(part, next ? rule : undefined),
  });
  const trigger = (
    <button type="button" className={valueClass}
      aria-label={'Edit ' + field.label + ' value'} aria-description={shown} title={shown || 'Choose value'}>
      <span className="min-w-0 truncate">{shown || 'Choose value'}</span>{chevron}
    </button>
  );
  const fieldLabel = <><span className="shrink-0 max-[400px]:hidden">{field.icon}</span><span className="truncate">{field.label}</span></>;
  const caption = cn(segment, 'border-r border-border bg-muted/40 font-medium max-[400px]:max-w-[36vw] max-[400px]:shrink-0');
  return (
    <div ref={pill} className="inline-flex max-w-full items-stretch overflow-hidden rounded-[7px] border border-border bg-quiet-surface text-ui">
      {fixed ? <span className={caption}>{fieldLabel}</span> : (
        <FieldPicker {...bind('field')} contentProps={contentProps} fields={fields} field={field.field} arrows
          trigger={<button type="button" className={caption} title={field.label} aria-label={'Change field ' + field.label}>{fieldLabel}</button>}
          onSelect={key => {
            const next = fields.find(f => f.field === key);
            if (next && key !== field.field) edit('value', newRule(next));
          }} />
      )}
      {fixed ? <span className={segment}>is</span> : (
        <ComparisonPicker {...bind('operator')} contentProps={contentProps} field={field} operator={rule.operator}
          trigger={<button type="button" className={cn(segment, 'shrink-0 gap-1 text-xs')} aria-label={'Change ' + field.label + ' comparison'} aria-description={QUERY_FILTER_OPERATOR_LABELS[rule.operator]}>
            {QUERY_FILTER_OPERATOR_LABELS[rule.operator]}{chevron}
          </button>}
          onSelect={operator => {
            if (rule.operator === operator) return;
            const next = { field: field.field, operator };
            if (!operatorUsesValue(operator)) return commit(next);
            const first = rule.value ?? rule.values?.[0];
            if (operatorUsesRange(operator)) edit('value', { ...next, values: [first ?? '', ''] });
            else if (!first) edit('value', next);
            else if (operatorUsesValueList(operator)) commit({ ...next, values: rule.values ?? [first] });
            else commit({ ...next, value: first });
          }} />
      )}
      {operatorUsesValue(rule.operator) && (usesChoices(field, rule) ? (
        <ChoicePicker {...bind('value')} contentProps={contentProps} inline field={field} rule={rule}
          className={valueClass} arrow={chevron} onChange={commit} />
      ) : (
        <QuietDropdownRoot open={editing === 'value'} onOpenChange={bind('value').onOpenChange}>
          <QuietDropdownTrigger asChild>{trigger}</QuietDropdownTrigger>
          <QuietDropdownContent {...contentProps} aria-label={'Edit ' + field.label}
            className={operatorUsesRange(rule.operator) && field.type === 'date' ? 'w-[350px]' : 'w-[266px]'}>
            <TypedValue key={rule.field + rule.operator} field={field} rule={rule}
              close={() => edit('value')} apply={commit} />
          </QuietDropdownContent>
        </QuietDropdownRoot>
      ))}
      {field.note && <span className="hidden items-center pr-2 text-xs text-quiet-text-tertiary sm:inline-flex">{field.note}</span>}
      <button type="button" aria-label={'Remove ' + field.label + ' filter'} className={cn(segment, 'w-7 shrink-0 border-l border-border px-0 text-quiet-text-tertiary')} onClick={remove}>
        <Cancel01Icon className="size-3.5" />
      </button>
    </div>
  );
}

export function QueryFilterBar({
  fields, value, onChange, label, prefix, search, children, footer, padded, scope = [], onClearAll, uniqueFields,
}: FilterBarProps) {
  const [editor, setEditor] = useState<Editor | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const rules = value?.rules ?? [];
  const count = rules.length + scope.length;
  const logic = value?.logic ?? 'and';
  const display = [...rules];
  // A cleared multi-select stays editable without displacing the next applied rule.
  if (editor?.draft && editor.index >= 0) display.splice(editor.index, editor.vacant ? 0 : 1, editor.draft);
  const fieldMap = new Map(fields.map(field => [field.field, field]));
  const rows = display.map((rule, index) => ({ rule, index }));
  if (logic === 'and') {
    const priority = (rule: QueryFilterRule) => Number(fieldMap.get(rule.field)?.type === 'member');
    rows.sort((a, b) => priority(b.rule) - priority(a.rule));
  }
  const allRows = [
    ...scope.map(({ field, value }, i) => ({ rule: { field, operator: 'is' as const, value }, index: -1 - i })),
    ...rows,
  ];

  function clear() {
    setEditor(null);
    if (onClearAll) onClearAll();
    else onChange(undefined);
    trigger.current?.focus();
  }

  return <TableToolbar count={count} padded={padded}>
    <header aria-label={label} className="ui-divider-bottom-fade flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1.5 px-3 py-2">
      {prefix}
      {search}
      <QueryBuilderPopover fields={fields} value={value} onApply={onChange}
        allowOr={logic === 'or'} presentation="quiet" triggerLabel="Filters" triggerVariant="ghost"
        triggerClassName="h-8 gap-1.5 rounded-md px-2 text-sm text-quiet-text-primary"
        emptyDescription="Add a condition to start filtering."
        quick={{
          triggerRef: trigger, count, onClearAll, uniqueFields,
          onAdd: field => setEditor({ index: rules.length, part: 'value', draft: newRule(field) }),
        }} />
      {children}
    </header>
    {allRows.length > 0 && (
      <section data-filter-row aria-label="Applied filters" className="ui-divider-bottom-fade flex max-h-[34dvh] shrink-0 flex-wrap items-center gap-[7px] overflow-y-auto px-3 py-[7px]">
        {allRows.map(({ rule, index }) => {
          const fixed = scope[-index - 1];
          const field = fieldMap.get(rule.field) ?? missingField(rule);
          const target = editor?.vacant && index > editor.index ? index - 1 : index;
          const vacant = editor?.index === index && editor.vacant;
          const available = uniqueFields ? fields.filter(f => !display.some((r, i) => i !== index && r.field === f.field)) : fields;
          return <div key={index} className="contents">
            {logic === 'or' && index > 0 && <span className="text-xs text-quiet-text-secondary">or</span>}
            <FilterPill field={field} fields={available} rule={rule} fixed={!!fixed}
              restoreFocus={() => trigger.current?.focus()}
              editing={editor?.index === index ? editor.part : undefined}
              edit={(part, draft) => setEditor(prev => draft ? { index: target, part, draft, vacant } :
                prev?.index === index && prev.part === part ? null : prev)}
              commit={next => {
                const editingList = editor?.index === index && editor.part === 'value' && operatorUsesValueList(next.operator);
                setEditor(editingList ? { index, part: 'value', draft: next, vacant: !next.values?.length } : null);
                if (fixed) return fixed.setValue(next.value);
                const updated = [...rules];
                updated.splice(target, vacant ? 0 : 1, next);
                onChange(normalizeQueryFilterGroup({ logic, rules: updated }));
              }}
              remove={() => {
                setEditor(null);
                if (fixed) fixed.setValue();
                else if (!vacant && target < rules.length) onChange(normalizeQueryFilterGroup({ logic, rules: rules.filter((_, i) => i !== target) }));
                trigger.current?.focus();
              }} />
          </div>;
        })}
        {count > 0 && <button type="button" className="rounded-md px-1.5 py-1 text-ui font-medium text-quiet-text-secondary hover:bg-quiet-hover" onClick={clear}>Clear all</button>}
      </section>
    )}
    {footer}
  </TableToolbar>;
}
