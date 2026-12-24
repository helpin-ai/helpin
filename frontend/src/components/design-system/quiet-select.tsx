import { useId, useRef, useState, type ReactNode } from 'react';

import { FilterSelection, FilterSelectionFooter, SelectionDetails } from './filter-selection';
import { selectedChoices, selectionDescription } from './filterChoices';
import { QuietDropdown } from './quiet-dropdown';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './quiet-dropdown-select';
import { ArrowDown01Icon, Cancel01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';

const quietSelectTriggerClassName = 'min-w-0 max-w-full rounded-md border-0 bg-transparent text-quiet-text-secondary hover:bg-quiet-hover focus-visible:ring-2 focus-visible:ring-quiet-field focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50';

export interface QuietSelectOption {
  value: string;
  label: string;
  leading?: ReactNode;
  labelClassName?: string;
  tooltip?: string;
  disabled?: boolean;
}

export interface QuietSelectProps {
  label: string;
  /** Underlined settings choices fit the current value and keep the menu wide enough for all options. */
  variant?: 'ghost' | 'underline';
  placeholder?: string;
  value: string;
  options: QuietSelectOption[];
  onChange: (value: string) => void;
  disabled?: boolean;
  id?: string;
}

/** Compact single-value form control. Use QuietFilterDropdown for searchable list filters. */
export function QuietSelect({ label, placeholder, value, options, onChange, disabled, id, variant = 'ghost' }: QuietSelectProps) {
  return (
    <Select value={value} onValueChange={onChange} disabled={disabled} size="ui">
      <SelectTrigger
        id={id}
        aria-label={label}
        variant={variant}
        className={variant === 'underline'
          ? 'w-fit max-w-full gap-3 border-quiet-field px-0.5 text-quiet-text-primary focus-visible:border-b-2 data-[state=open]:border-quiet-text-primary'
          : quietSelectTriggerClassName}
      >
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent className={variant === 'underline' ? 'w-max' : undefined}>
        {options.map((option) => (
          <SelectItem key={option.value} value={option.value} disabled={option.disabled} title={option.tooltip}>
            {option.leading}
            <span className={cn('truncate', option.labelClassName)}>{option.label}</span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

interface QuietFilterDropdownBaseProps {
  label: string;
  options: QuietSelectOption[];
  icon?: ReactNode;
  disabled?: boolean;
  id?: string;
  /** Show the category above the trigger, or inline before the selected value. */
  showLabel?: boolean | 'inline';
  /** Context shown when no values are selected, e.g. "All states". */
  emptyLabel?: string;
  /** Search matches option labels; enabled by default in both selection modes. */
  searchable?: boolean;
  popoverClassName?: string;
  footer?: ReactNode;
  /** Hairline border for a filter that stands alone beside content rather than in a filter toolbar. */
  bordered?: boolean;
  /** Name selected items in a form where the field already has a visible label. */
  showSelectedNames?: boolean;
  people?: boolean;
}

export type QuietFilterDropdownProps = QuietFilterDropdownBaseProps & (
  | { multiple?: false; value: string; onChange: (value: string) => void; onClear?: () => void }
  | { multiple: true; selected: string[]; onChange: (values: string[]) => void }
);

/**
 * Shared list-filter picker. Callers own values, defaults, URL state and filtering.
 * Single selections close the menu; multiple selections toggle and keep it open.
 */
export function QuietFilterDropdown(props: QuietFilterDropdownProps) {
  const { label, options, icon, disabled = false, id, showLabel = false, emptyLabel = 'All', searchable = true, popoverClassName, bordered = false } = props;
  const generatedId = useId();
  const triggerId = id ?? generatedId;
  const triggerRef = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const selected = props.multiple ? props.selected : [props.value];
  const items = selectedChoices(options, selected, props.people ? 'Unknown member' : undefined);
  const clear = props.multiple ? (selected.length ? () => props.onChange([]) : undefined) : props.onClear;
  const summary = selected.length === 0
    ? emptyLabel
    : selected.length === 1
      ? items[0].label || emptyLabel
      : props.showSelectedNames
        ? items.map(item => item.label).join(', ')
        : `${selected.length} selected`;

  const select = (value: string) => {
    if (props.multiple) {
      props.onChange(selected.includes(value) ? selected.filter((entry) => entry !== value) : [...selected, value]);
    } else {
      props.onChange(value);
      setOpen(false);
    }
  };

  return (
    <div className="flex min-w-0 max-w-full flex-col gap-0.5">
      {showLabel === true && <label htmlFor={triggerId} className="text-xs font-medium text-quiet-text-tertiary">{label}</label>}
      <div className="flex min-w-0 items-center">
        <QuietDropdown label={label} open={open} onOpenChange={setOpen} disabled={disabled}
          selected={selected} options={options.map(option => ({ ...option, className: option.labelClassName }))}
          triggerWrapper={props.multiple ? button => <SelectionDetails open={open} items={items}>{button}</SelectionDetails> : undefined}
          selectedFirst multiple={props.multiple} onSelect={select} searchMode={searchable ? 'auto' : 'off'}
          searchPlaceholder={`Search ${label.toLowerCase()}…`} contentClassName={popoverClassName} footer={props.footer ?? (props.multiple &&
            <FilterSelectionFooter label={label} count={selected.length} onClear={() => props.onChange([])} onDone={() => setOpen(false)} />)}
          trigger={(
            <button
              ref={triggerRef}
              id={triggerId}
              type="button"
              disabled={disabled}
              aria-label={`${label}: ${summary}`}
              aria-description={selected.length > 1 ? selectionDescription(items) : undefined}
              className={cn(quietSelectTriggerClassName, 'inline-flex h-7 items-center justify-between gap-1.5 px-2 text-xs', bordered && 'border border-quiet-divider-strong')}
            >
              {icon && <span className="shrink-0" aria-hidden="true">{icon}</span>}
              {selected.length === 1 && items[0].leading}
              {showLabel === 'inline' && <span className="shrink-0 text-quiet-text-tertiary">{label}:</span>}
              {props.multiple && items.length > 1 ? <>
                {!showLabel && !props.showSelectedNames && <span className="shrink-0">{label}: </span>}
                <FilterSelection items={items} people={props.people && items.every(item => !!item.leading)} />
              </> : <span className="truncate">{summary}</span>}
              <ArrowDown01Icon aria-hidden="true" className="size-3.5 shrink-0 text-quiet-text-tertiary" />
            </button>
          )} />
        {clear && (
          <button
            type="button"
            disabled={disabled}
            aria-label={`Clear ${label} filter`}
            className={cn(quietSelectTriggerClassName, 'inline-flex size-8 shrink-0 items-center justify-center')}
            onClick={() => { clear(); triggerRef.current?.focus(); }}
          >
            <Cancel01Icon aria-hidden="true" className="size-3.5" />
          </button>
        )}
      </div>
    </div>
  );
}
