import {
  useState,
  type ComponentProps,
  type ReactElement,
  type ReactNode,
} from 'react';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/command';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { cn } from '@/lib/utils';
import { MinusSignIcon, Tick01Icon } from '@/lib/icons';
import { useSelectedFirst } from './filterChoices';

export type QuietDropdownSearchMode = 'auto' | 'always' | 'off';
export interface QuietDropdownOption {
  value: string;
  label: string;
  keywords?: string[];
  tooltip?: string;
  leading?: ReactNode;
  content?: ReactNode;
  trailing?: ReactNode;
  /** Replaces the checkmark slot on unselected rows, e.g. with a submenu arrow. */
  indicator?: ReactNode;
  disabled?: boolean;
  partial?: boolean;
  className?: string;
}
export interface QuietDropdownOptionGroup {
  id: string;
  label?: ReactNode;
  options: QuietDropdownOption[];
}

/** Compound hosts for pickers with additional domain controls (e.g. filter navigation). */
export const QuietDropdownRoot = Popover;
export const QuietDropdownTrigger = PopoverTrigger;
export const QuietDropdownGroup = CommandGroup;
export const QuietDropdownEmpty = CommandEmpty;
export const QuietDropdownSeparator = CommandSeparator;

export function QuietDropdownContent({
  className,
  ...props
}: ComponentProps<typeof PopoverContent>) {
  return (
    <PopoverContent
      data-dropdown-content=""
      collisionPadding={8}
      align="start"
      className={cn(
        'flex flex-col w-60 max-w-[calc(100vw-2rem)] max-h-[var(--radix-popover-content-available-height)] overflow-hidden p-0',
        className,
      )}
      {...props}
    />
  );
}

export function QuietDropdownItem({
  value,
  keywords,
  children,
  fullText,
  checkbox,
  onPointerEnter,
  ...props
}: ComponentProps<typeof CommandItem> & { value: string; fullText?: string; checkbox?: boolean | 'mixed' }) {
  return (
    <CommandItem value={value} keywords={keywords} {...props}
      aria-checked={checkbox} indicator={checkbox === undefined ? props.indicator : false}
      className={cn(checkbox !== undefined && 'pointer-coarse:min-h-9', props.className)}
      onPointerEnter={(event) => {
        onPointerEnter?.(event);
        const item = event.currentTarget;
        // Measure on hover so resizing and custom option content are covered without
        // an observer or a state update for every item in a large dropdown.
        const truncated = [item, ...item.querySelectorAll<HTMLElement>('*')].some(
          (element) => element.clientWidth > 0 && Boolean(element.textContent?.trim()) &&
            (element.scrollWidth > element.clientWidth || element.scrollHeight > element.clientHeight),
        );
        if (truncated) item.title = fullText ?? item.textContent?.trim() ?? '';
        else item.removeAttribute('title');
      }}
    >
      {checkbox !== undefined && (
        <span aria-hidden="true" data-slot="selection-checkbox" className={cn(
          'inline-flex size-[15px] shrink-0 items-center justify-center rounded-[4px] border border-quiet-text-primary/50 bg-quiet-surface',
          checkbox && 'border-quiet-text-primary bg-quiet-text-primary text-quiet-surface',
        )}>
          {checkbox === 'mixed' ? <MinusSignIcon className="size-3" /> : checkbox && <Tick01Icon className="size-3" />}
        </span>
      )}
      {children}
    </CommandItem>
  );
}

type OptionsProps = ComponentProps<typeof Command> & {
  multiple?: boolean;
  searchMode?: QuietDropdownSearchMode;
  searchPlaceholder?: string;
  searchLabel?: string;
  query?: string;
  onQueryChange?: (query: string) => void;
  listClassName?: string;
  listProps?: ComponentProps<typeof CommandList>;
  inputProps?: ComponentProps<typeof CommandInput>;
  header?: ReactNode;
  footer?: ReactNode;
};

/** One search, scrolling and keyboard implementation for every option-selection surface. */
export function QuietDropdownOptions({
  multiple,
  searchMode = 'auto',
  searchPlaceholder = 'Search...',
  searchLabel,
  query,
  onQueryChange,
  listClassName,
  listProps,
  inputProps,
  header,
  footer,
  children,
  className,
  ...props
}: OptionsProps) {
  return (
    <Command
      tabIndex={searchMode === 'off' && !multiple ? 0 : undefined}
      className={cn('min-h-0', className)}
      {...props}
    >
      {header}
      {searchMode !== 'off' && (
        <CommandInput
          presentation="quiet"
          placeholder={searchPlaceholder}
          aria-label={searchLabel ?? searchPlaceholder}
          value={query}
          onValueChange={onQueryChange}
          {...inputProps}
          hideWhenFits={searchMode === 'auto'}
        />
      )}
      <CommandList
        aria-multiselectable={multiple || undefined}
        tabIndex={multiple && searchMode === 'off' ? 0 : undefined}
        {...listProps}
        onKeyDown={event => {
          listProps?.onKeyDown?.(event);
          // Keep spaces available for text input when focus is in search.
          if (!multiple || event.defaultPrevented || event.key !== ' ' || event.target !== event.currentTarget) return;
          event.preventDefault();
          if (!event.repeat) event.currentTarget.querySelector<HTMLElement>('[cmdk-item][data-selected=true]:not([data-disabled=true])')?.click();
        }}
        className={cn('min-h-0', listProps?.className, listClassName)}
      >
        {children}
      </CommandList>
      {footer}
    </Command>
  );
}

/** Keep the opening order while checking and unchecking rows. */
function DropdownGroup({ group, selected, children }: {
  group: QuietDropdownOptionGroup;
  selected: string[];
  children: (option: QuietDropdownOption) => ReactNode;
}) {
  const options = useSelectedFirst(group.options, selected);
  return <QuietDropdownGroup heading={group.label}>{options.map(children)}</QuietDropdownGroup>;
}

export interface QuietDropdownProps {
  label: string;
  trigger: ReactElement;
  triggerWrapper?: (trigger: ReactElement) => ReactNode;
  options?: QuietDropdownOption[];
  groups?: QuietDropdownOptionGroup[];
  selected?: string[];
  onSelect: (value: string) => void;
  multiple?: boolean;
  selectedFirst?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  disabled?: boolean;
  searchMode?: QuietDropdownSearchMode;
  searchPlaceholder?: string;
  query?: string;
  onQueryChange?: (query: string) => void;
  empty?: ReactNode;
  footer?: ReactNode;
  contentClassName?: string;
  contentProps?: ComponentProps<typeof QuietDropdownContent>;
  listClassName?: string;
  loading?: boolean;
  error?: ReactNode;
}

/** Domain adapters own values and saves; this component owns the dropdown interaction. */
export function QuietDropdown({
  label,
  trigger,
  triggerWrapper,
  options = [],
  groups,
  selected = [],
  onSelect,
  multiple = false,
  selectedFirst = false,
  open: controlledOpen,
  onOpenChange,
  disabled = false,
  searchMode = 'auto',
  searchPlaceholder = `Search ${label.toLowerCase()}...`,
  query,
  onQueryChange,
  empty = 'No results',
  footer,
  contentClassName,
  contentProps,
  listClassName,
  loading,
  error,
}: QuietDropdownProps) {
  const [localOpen, setLocalOpen] = useState(false);
  const open = controlledOpen ?? localOpen;
  const setOpen = (next: boolean) => {
    if (disabled && next) return;
    if (controlledOpen === undefined) setLocalOpen(next);
    onOpenChange?.(next);
  };
  const resolvedGroups = groups ?? [{ id: 'options', options }];
  return (
    <QuietDropdownRoot open={open && !disabled} onOpenChange={setOpen}>
      {triggerWrapper ? (
        triggerWrapper(
          <QuietDropdownTrigger asChild>{trigger}</QuietDropdownTrigger>,
        )
      ) : (
        <QuietDropdownTrigger asChild>{trigger}</QuietDropdownTrigger>
      )}
      <QuietDropdownContent
        aria-label={`${label} options`}
        className={contentClassName}
        onClick={(event) => event.stopPropagation()}
        onKeyDown={(event) => event.stopPropagation()}
        {...contentProps}
      >
        <QuietDropdownOptions
          // Reset search and ordering even if reopened before the exit animation finishes.
          key={selectedFirst && multiple ? String(open) : undefined}
          multiple={multiple}
          label={`${label} options`}
          defaultValue={selected[0] === '' ? '__quiet_empty__' : selected[0]}
          searchMode={searchMode}
          searchPlaceholder={searchPlaceholder}
          query={query}
          onQueryChange={onQueryChange}
          listClassName={listClassName}
          filter={(_value, search, keywords) =>
            keywords?.some((keyword) =>
              keyword.toLowerCase().includes(search.trim().toLowerCase()),
            )
              ? 1
              : 0
          }
        >
          {loading ? (
            <div role="status" className="px-3 py-4 text-muted-foreground">
              Loading...
            </div>
          ) : null}
          {error ? (
            <div role="alert" className="px-3 py-4">
              {error}
            </div>
          ) : null}
          {!loading && !error && (
            <QuietDropdownEmpty className="px-3 py-3 text-center">
              {empty}
            </QuietDropdownEmpty>
          )}
          {resolvedGroups
            .filter((group) => group.options.length > 0)
            .map((group) => (
              <DropdownGroup key={group.id} group={group} selected={selectedFirst && multiple ? selected : []}>
                {option => {
                  const checked = selected.includes(option.value);
                  return (
                    <QuietDropdownItem
                      key={option.value}
                      fullText={option.label}
                      aria-description={option.tooltip}
                      value={option.value || '__quiet_empty__'}
                      keywords={[
                        option.label,
                        ...(typeof group.label === 'string'
                          ? [group.label]
                          : []),
                        ...(option.keywords ?? []),
                      ]}
                      disabled={loading || Boolean(error) || option.disabled}
                      data-checked={checked}
                      checkbox={multiple ? (option.partial ? 'mixed' : checked) : undefined}
                      indicator={checked ? undefined : option.indicator}
                      data-partial={option.partial || undefined}
                      aria-label={`${option.label}${checked ? ', selected' : option.partial ? ', partially selected' : ''}`}
                      className={cn(
                        option.partial && 'italic text-muted-foreground',
                        option.disabled && option.tooltip && 'data-[disabled=true]:pointer-events-auto data-[disabled=true]:cursor-not-allowed',
                        option.className,
                      )}
                      onSelect={() => {
                        onSelect(option.value);
                        if (!multiple) setOpen(false);
                      }}
                    >
                      {option.leading && (
                        <span
                          className="flex shrink-0 items-center"
                          aria-hidden="true"
                        >
                          {option.leading}
                        </span>
                      )}
                      {option.tooltip ? (
                        <QuickTooltip label={option.tooltip} side="right">
                          <span
                            className="min-w-0 flex-1 truncate rounded-sm focus-visible:outline-2 focus-visible:outline-ring"
                            tabIndex={option.disabled ? 0 : undefined}
                            onKeyDown={option.disabled ? (event) => {
                              // Focusing a disabled explanation must not activate
                              // another option via the command list's Enter handler.
                              if (event.key === 'Enter' || event.key === ' ') {
                                event.preventDefault();
                                event.stopPropagation();
                              }
                            } : undefined}
                          >{option.content ?? option.label}</span>
                        </QuickTooltip>
                      ) : option.content ?? (
                        <span className="min-w-0 flex-1 truncate">
                          {option.label}
                        </span>
                      )}
                      {option.trailing}
                    </QuietDropdownItem>
                  );
                }}
              </DropdownGroup>
            ))}
        </QuietDropdownOptions>
        {footer && (
          <div className="shrink-0 border-t border-border/60 p-1">{footer}</div>
        )}
      </QuietDropdownContent>
    </QuietDropdownRoot>
  );
}
