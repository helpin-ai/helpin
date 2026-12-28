import type { MouseEvent } from 'react';
import { QuietFilterDropdown } from '@/components/design-system/quiet';
import { UserAvatar } from '@/components/pm/UserAvatar';
import { Cancel01Icon } from '@/lib/icons';
import {
  searchFilterOptions,
  type SearchFilter,
  type SearchFilterDef,
  type SearchFilterKey,
  type SearchFilterOption,
  type SearchFilterSources,
} from '@/lib/searchFilters';
import { cn } from '@/lib/utils';

/** One dropdown per filter, plus "Clear filters" once any applies. */
export function SearchFilterBar({
  defs,
  filters,
  sources,
  typeOptions,
  showClear,
  onChange,
  onClear,
  onEditText,
  className,
}: {
  defs: SearchFilterDef[];
  filters: SearchFilter[];
  sources: SearchFilterSources;
  /** Type values limited to the types in scope. */
  typeOptions?: SearchFilterOption[];
  showClear: boolean;
  onChange: (key: SearchFilterKey, values: string[]) => void;
  onClear: () => void;
  /** Free-text filters are typed in the search box; clicking one starts `key:` there. */
  onEditText?: (key: SearchFilterKey) => void;
  className?: string;
}) {
  if (defs.length === 0) return null;
  const valuesOf = (key: SearchFilterKey) => filters.filter((f) => f.key === key).map((f) => f.value);
  return (
    <div data-slot="search-filters" role="group" aria-label="Filters" className={cn('flex flex-wrap items-center gap-0.5', className)}>
      {defs.map((def) => {
        const selected = valuesOf(def.key);
        if (def.input === 'text') {
          return onEditText ? (
            <TextFilter
              key={def.key}
              label={def.label}
              value={selected[0]}
              onEdit={() => onEditText(def.key)}
              onClear={() => onChange(def.key, [])}
            />
          ) : null;
        }
        const options = def.key === 'type' && typeOptions ? typeOptions : searchFilterOptions(def.key, sources);
        const common = {
          label: def.label, emptyLabel: def.label, showLabel: selected.length > 0 ? 'inline' : false,
        } as const;
        if (def.input === 'single') {
          return <QuietFilterDropdown key={def.key} {...common} options={options} value={selected[0] ?? ''}
            onChange={value => onChange(def.key, [value])}
            onClear={selected.length ? () => onChange(def.key, []) : undefined} />;
        }
        const people = ['assignee', 'task_assignee', 'deal_owner', 'contact_owner'].includes(def.key);
        const members = people && new Map(sources.members.map(member =>
          [def.key === 'assignee' ? member.userId : member.id, member.name],
        ));
        return (
          <QuietFilterDropdown
            key={def.key}
            multiple
            {...common}
            people={people}
            options={options.map(({ value, label }) => {
              const name = members && members.get(value);
              return { value, label, leading: name ? <UserAvatar name={name} className="size-5" /> : undefined };
            })}
            selected={selected}
            onChange={values => onChange(def.key, values)}
          />
        );
      })}
      {showClear && (
        <button
          type="button"
          onClick={onClear}
          className="ml-auto rounded-sm px-2 text-[12.5px] text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          Clear filters
        </button>
      )}
    </div>
  );
}

// Keep focus in the search box so typing continues after a click.
const keepInputFocus = (event: MouseEvent) => event.preventDefault();

/** A free-text filter beside the dropdowns: clicking it starts typing `key:` in the search box. */
function TextFilter({ label, value, onEdit, onClear }: { label: string; value?: string; onEdit: () => void; onClear: () => void }) {
  return (
    <span className="inline-flex min-w-0 items-center">
      <button
        type="button"
        onMouseDown={keepInputFocus}
        onClick={onEdit}
        aria-label={value ? `${label}: ${value}` : `Filter by ${label.toLowerCase()}`}
        className="inline-flex h-8 min-w-0 items-center gap-1.5 rounded-md px-2 text-ui text-quiet-text-secondary hover:bg-quiet-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-quiet-field"
      >
        {value ? (
          <>
            <span className="shrink-0 text-quiet-text-tertiary">{label}:</span>
            <span className="max-w-40 truncate">{value}</span>
          </>
        ) : label}
      </button>
      {value && (
        <button
          type="button"
          aria-label={`Clear ${label} filter`}
          onClick={onClear}
          className="inline-flex size-8 shrink-0 items-center justify-center rounded-md text-quiet-text-secondary hover:bg-quiet-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-quiet-field"
        >
          <Cancel01Icon aria-hidden="true" className="size-3.5" />
        </button>
      )}
    </span>
  );
}
