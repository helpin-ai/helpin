import { useQuietDropdownFocusReturn } from '@/components/design-system/use-quiet-dropdown-focus-return';
import { useMemo, useState } from 'react';
import type { ReactElement, ReactNode } from 'react';

import {
  QuietDropdownOptions,
  QuietDropdownEmpty,
  QuietDropdownGroup,
  QuietDropdownItem,
} from '@/components/design-system/quiet-dropdown';
import {
  QuietDropdownRoot as Popover,
  QuietDropdownTrigger as PopoverTrigger,
} from '@/components/design-system/quiet-dropdown';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { PMDropdownContent } from './PMDropdownContent';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { UserAvatar } from '@/components/pm/UserAvatar';
import {
  findAssignableMember,
  isDeactivatedMember,
  formatAssignableMemberName,
  matchesAssignableMemberValue,
} from '@/lib/assignableMembers';
import { Cancel01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import type { AssignableMember } from '@/lib/types';

type PopoverAlign = 'start' | 'center' | 'end';
type MemberValueGetter = (member: AssignableMember) => string;

interface BaseMemberPickerProps {
  members: AssignableMember[];
  renderTrigger: () => ReactNode;
  triggerClassName?: string;
  triggerLabel?: string;
  contentClassName?: string;
  align?: PopoverAlign;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  getMemberValue?: MemberValueGetter;
  disabled?: boolean;
  lazyMount?: boolean;
}

interface MemberPickerPopoverProps extends BaseMemberPickerProps {
  getDisabledReason?: (member: AssignableMember) => string | null | undefined;
  triggerTooltip?: string;
  triggerShortcut?: string;
  value: string;
  onChange: (memberId: string) => void;
  noneLabel?: string;
}

interface MultiMemberPickerPopoverProps extends BaseMemberPickerProps {
  values: string[];
  onChange: (memberIds: string[]) => void;
  /** IDs that appear on some but not all items in the selection (rendered italic + muted). */
  partialIds?: string[];
  allowRemoveUnavailable?: boolean;
}

const DEFAULT_TRIGGER_CLASSNAME =
  'inline-flex max-w-full min-w-0 items-center overflow-hidden rounded-md px-1.5 py-0.5 text-ui transition-colors hover:bg-accent cursor-pointer';

function TooltipWrappedTrigger({
  label,
  shortcut,
  popoverOpen,
  children,
}: {
  label?: string;
  shortcut?: string;
  popoverOpen: boolean;
  children: ReactElement;
}) {
  if (!label) return children;

  return (
    <QuickTooltip label={label} shortcut={shortcut} hideContent={popoverOpen}>
      {children}
    </QuickTooltip>
  );
}

function defaultGetMemberValue(member: AssignableMember) {
  return member.id;
}

type MemberRow = { value: string; member?: AssignableMember };

function memberRows(members: AssignableMember[], getMemberValue: MemberValueGetter, assigned?: string[]) {
  const rows: MemberRow[] = members
    .filter(member => member.status === 'active')
    .map(member => ({ member, value: getMemberValue(member) }));

  const activeCount = rows.length;
  for (const value of assigned ?? []) {
    const member = findAssignableMember(members, value, getMemberValue);
    if (member?.status !== 'active') rows.push({ member, value });
  }

  // The historical directory is appended separately. Merge existing owners back
  // into the same alphabetical list without changing other pickers' ordering.
  if (rows.length > activeCount) {
    const name = ({ member }: MemberRow) => member?.display_name || member?.email || 'Unknown owner';
    rows.sort((a, b) => name(a).localeCompare(name(b)));
  }
  return rows;
}

function UnavailableOwnerRow({ value, member, onRemove }: MemberRow & { onRemove: (value: string) => void }) {
  const name = member?.display_name || member?.email || 'Unknown owner';
  const status = isDeactivatedMember(member) ? 'Deactivated' : 'Unavailable';

  // Let the disabled option participate in search. Its sibling button is the
  // only removal action, so Enter in the search field cannot remove an owner.
  return (
    <div className="group/owner relative rounded-md hover:bg-accent focus-within:bg-accent" title={name}>
      <QuietDropdownItem
        value={value}
        keywords={[name, status]}
        disabled
        data-checked
        className="text-ui text-muted-foreground data-[disabled=true]:opacity-100"
      >
        <UserAvatar
          name={name}
          avatarUrl={member?.avatar_url}
          avatarStyle={member?.avatar_style}
          avatarSeed={member?.avatar_seed}
          avatarBackgroundMode={member?.avatar_background_mode}
          avatarBackgroundColor={member?.avatar_background_color}
          className="h-5 w-5 grayscale"
          fallbackClassName="text-[8px]"
        />
        <span className="flex min-w-0 flex-1 items-baseline gap-1">
          <span className="truncate">{name}</span>
          <span className="shrink-0 text-xs"> ({status})</span>
        </span>
      </QuietDropdownItem>
      <button
        type="button"
        aria-label={`Remove ${name}`}
        title="Remove from task"
        className="absolute right-1 top-1/2 inline-flex size-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-md bg-accent text-muted-foreground opacity-0 only:hidden group-hover/owner:opacity-100 hover:text-foreground focus-visible:opacity-100 focus-visible:ring-1 focus-visible:ring-ring [@media(hover:none)]:opacity-100"
        onKeyDown={event => event.stopPropagation()}
        onClick={() => onRemove(value)}
      >
        <Cancel01Icon className="size-4" />
      </button>
    </div>
  );
}

function MemberList({
  allowRemoveUnavailable,
  members,
  selectedValues,
  partialValues,
  onToggle,
  noneLabel,
  multiple,
  getMemberValue,
  getDisabledReason,
}: {
  allowRemoveUnavailable?: boolean;
  members: AssignableMember[];
  selectedValues: string[];
  partialValues?: string[];
  onToggle: (value: string) => void;
  noneLabel?: string;
  multiple: boolean;
  getMemberValue: MemberValueGetter;
  getDisabledReason?: (member: AssignableMember) => string | null | undefined;
}) {
  const assigned = allowRemoveUnavailable ? selectedValues : undefined;
  const rows = useMemo(() => memberRows(members, getMemberValue, assigned), [members, getMemberValue, assigned]);
  return (
    <QuietDropdownOptions searchPlaceholder="Search members...">
      <QuietDropdownEmpty className="py-3 text-center text-ui text-muted-foreground">
        No members found
      </QuietDropdownEmpty>
      <QuietDropdownGroup>
        {!multiple && noneLabel ? (
          <QuietDropdownItem
            data-checked={selectedValues.includes('__none__')}
            value="__none__"
            keywords={[noneLabel]}
            onSelect={() => onToggle('__none__')}
            className={cn(
              'flex min-w-0 items-center gap-2 text-ui',
              selectedValues.includes('__none__') &&
                'font-medium text-foreground',
            )}
          >
            <span className="min-w-0 flex-1 truncate">{noneLabel}</span>
          </QuietDropdownItem>
        ) : null}

        {rows.map(({ member, value: memberId }) => {
          if (member?.status !== 'active') {
            return <UnavailableOwnerRow key={memberId} value={memberId} member={member} onRemove={onToggle} />;
          }
          const optionValue = `${formatAssignableMemberName(member)} ${member.email}`;
          const isSelected = selectedValues.some((value) =>
            matchesAssignableMemberValue(member, value, getMemberValue),
          );

          const isPartial = !!partialValues?.includes(memberId);
          const disabledReason = getDisabledReason?.(member);
          const item = (
            <QuietDropdownItem
              data-checked={isSelected}
              key={memberId}
              value={memberId}
              keywords={[optionValue]}
              disabled={Boolean(disabledReason)}
              onSelect={() => {
                if (!disabledReason) onToggle(memberId);
              }}
              className={cn(
                'flex min-w-0 items-center gap-2 text-ui',
                isPartial && 'italic text-muted-foreground',
              )}
            >
              <UserAvatar
                name={member.display_name || member.email}
                avatarUrl={member.avatar_url}
                avatarStyle={member.avatar_style}
                avatarSeed={member.avatar_seed}
                avatarBackgroundMode={member.avatar_background_mode}
                avatarBackgroundColor={member.avatar_background_color}
                className="h-5 w-5"
                fallbackClassName="text-[8px]"
              />
              <span className="min-w-0 flex-1 truncate">
                {member.display_name || member.email}
              </span>
            </QuietDropdownItem>
          );
          if (!disabledReason) return item;
          return (
            <Tooltip key={memberId}>
              <TooltipTrigger asChild>
                <div tabIndex={0} aria-label={`${member.display_name || member.email}: ${disabledReason}`}>{item}</div>
              </TooltipTrigger>
              <TooltipContent side="right" className="z-[70] max-w-64">{disabledReason}</TooltipContent>
            </Tooltip>
          );
        })}
      </QuietDropdownGroup>
    </QuietDropdownOptions>
  );
}

export function MemberPickerPopover({
  value,
  members,
  onChange,
  renderTrigger,
  noneLabel = 'None',
  triggerClassName,
  triggerLabel,
  contentClassName,
  align = 'start',
  open,
  onOpenChange,
  getMemberValue = defaultGetMemberValue,
  getDisabledReason,
  triggerTooltip,
  triggerShortcut,
  disabled = false,
  lazyMount = false,
}: MemberPickerPopoverProps) {
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const isOpen = open ?? uncontrolledOpen;
  const triggerRef = useQuietDropdownFocusReturn(isOpen, lazyMount);
  const setOpen = onOpenChange ?? setUncontrolledOpen;

  const handleToggle = (selectedValue: string) => {
    onChange(selectedValue);
    setOpen(false);
  };

  const trigger = (
    <button
      ref={triggerRef}
      type="button"
      disabled={disabled}
      aria-label={triggerLabel}
      className={cn(
        DEFAULT_TRIGGER_CLASSNAME,
        disabled && 'cursor-default hover:bg-transparent',
        triggerClassName,
      )}
      onClick={(event) => {
        event.stopPropagation();
        if (lazyMount && !disabled && !isOpen) {
          setOpen(true);
        }
      }}
      onKeyDown={(event) => event.stopPropagation()}
    >
      <span className="flex min-w-0 max-w-full items-center gap-1.5 overflow-hidden [&_span:last-child]:truncate [&_span:last-child]:whitespace-nowrap">
        {renderTrigger()}
      </span>
    </button>
  );

  if (lazyMount && !disabled && !isOpen) {
    return (
      <TooltipWrappedTrigger label={triggerTooltip ?? triggerLabel} shortcut={triggerShortcut} popoverOpen={isOpen}>
        {trigger}
      </TooltipWrappedTrigger>
    );
  }

  return (
    <Popover open={isOpen} onOpenChange={setOpen}>
      <TooltipWrappedTrigger label={triggerTooltip ?? triggerLabel} shortcut={triggerShortcut} popoverOpen={isOpen}>
        <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      </TooltipWrappedTrigger>
      {!disabled ? (
        <PMDropdownContent
          className={cn('z-[60] w-[240px] p-0', contentClassName)}
          align={align}
          onClick={(event) => event.stopPropagation()}
          onKeyDown={(event) => event.stopPropagation()}
        >
          <MemberList
            members={members}
            selectedValues={[value || '__none__']}
            onToggle={handleToggle}
            noneLabel={noneLabel}
            multiple={false}
            getMemberValue={getMemberValue}
            getDisabledReason={getDisabledReason}
          />
        </PMDropdownContent>
      ) : null}
    </Popover>
  );
}

export function MultiMemberPickerPopover({
  values,
  members,
  onChange,
  renderTrigger,
  triggerClassName,
  triggerLabel,
  contentClassName,
  align = 'start',
  open,
  onOpenChange,
  getMemberValue = defaultGetMemberValue,
  disabled = false,
  lazyMount = false,
  partialIds,
  allowRemoveUnavailable = false,
}: MultiMemberPickerPopoverProps) {
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const isOpen = open ?? uncontrolledOpen;
  const triggerRef = useQuietDropdownFocusReturn(isOpen, lazyMount);
  const setOpen = onOpenChange ?? setUncontrolledOpen;

  const handleToggle = (selectedValue: string) => {
    const member = findAssignableMember(members, selectedValue, getMemberValue);
    const remaining = values.filter(value => member
      ? !matchesAssignableMemberValue(member, value, getMemberValue)
      : value !== selectedValue);
    onChange(remaining.length < values.length ? remaining : [...values, selectedValue]);
  };

  const trigger = (
    <button
      ref={triggerRef}
      type="button"
      disabled={disabled}
      aria-label={triggerLabel}
      className={cn(
        DEFAULT_TRIGGER_CLASSNAME,
        disabled && 'cursor-default hover:bg-transparent',
        triggerClassName,
      )}
      onClick={(event) => {
        event.stopPropagation();
        if (lazyMount && !disabled && !isOpen) {
          setOpen(true);
        }
      }}
      onKeyDown={(event) => event.stopPropagation()}
    >
      <span className="flex min-w-0 max-w-full items-center gap-1.5 overflow-hidden [&_span:last-child]:truncate [&_span:last-child]:whitespace-nowrap">
        {renderTrigger()}
      </span>
    </button>
  );

  if (lazyMount && !disabled && !isOpen) {
    return (
      <TooltipWrappedTrigger label={triggerLabel} popoverOpen={isOpen}>
        {trigger}
      </TooltipWrappedTrigger>
    );
  }

  return (
    <Popover open={isOpen} onOpenChange={setOpen}>
      <TooltipWrappedTrigger label={triggerLabel} popoverOpen={isOpen}>
        <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      </TooltipWrappedTrigger>
      {!disabled ? (
        <PMDropdownContent
          className={cn('z-[60] w-[240px] p-0', allowRemoveUnavailable && 'w-72', contentClassName)}
          align={align}
          onClick={(event) => event.stopPropagation()}
          onKeyDown={(event) => event.stopPropagation()}
        >
          <MemberList
            allowRemoveUnavailable={allowRemoveUnavailable}
            members={members}
            selectedValues={values}
            partialValues={partialIds}
            onToggle={handleToggle}
            multiple
            getMemberValue={getMemberValue}
          />
        </PMDropdownContent>
      ) : null}
    </Popover>
  );
}
