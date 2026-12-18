import { useCallback, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { LockIcon, PlusSignIcon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { SupportTagBadge } from './SupportTagPicker';
import type { SupportTag, SupportInboxScope } from '@/lib/pmTypes';
import type { NavFilter } from '@/stores/supportInboxStore';
import { CONVERSATION_PRIORITY_OPTIONS, defaultStatesForNav, isFixedStateView, WAITING_STATES, type ConversationListFilters, type ConversationStateFilter, type ConversationAssignmentFilter, type ConversationAIStateFilter, type ConversationSortOrder } from '@/lib/supportInboxFilters';

function FilterPill({
  children,
  selected,
  onClick,
  disabled = false,
  disabledReason,
}: {
  children: ReactNode;
  selected: boolean;
  onClick: () => void;
  disabled?: boolean;
  disabledReason?: string;
}) {
  return (
    <button
      type="button"
      className={cn(
        'inline-flex h-8 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium transition-colors disabled:opacity-50 disabled:cursor-not-allowed',
        selected
          ? 'border-border bg-primary/10 text-primary'
          : 'border-border bg-background text-foreground enabled:hover:bg-muted',
        selected && disabledReason && 'disabled:opacity-80',
      )}
      disabled={disabled}
      aria-pressed={selected}
      title={disabledReason ?? (disabled ? 'Enable SLA in Support settings to use this filter.' : undefined)}
      onClick={onClick}
    >
      {children}
    </button>
  );
}

function FilterSection({ title, children, lockReason }: { title: string; children: ReactNode; lockReason?: string }) {
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-1 text-[11px] font-semibold uppercase tracking-normal text-muted-foreground" title={lockReason}>
        {title}
        {lockReason && <LockIcon className="size-3" aria-label={lockReason} />}
      </div>
      <div className="flex flex-wrap gap-2">{children}</div>
    </div>
  );
}

function TagFilterSelector({
  tags,
  selectedTagIds,
  onToggleTag,
}: {
  tags: SupportTag[];
  selectedTagIds: string[];
  onToggleTag: (tagId: string) => void;
}) {
  const selectedTags = tags.filter((tag) => selectedTagIds.includes(tag.id));

  return (
    <>
      {selectedTags.map((tag) => (
        <SupportTagBadge
          key={tag.id}
          name={tag.name}
          color={tag.color}
          onRemove={() => onToggleTag(tag.id)}
        />
      ))}
      <Popover>
        <PopoverTrigger asChild>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-5 gap-1 rounded-sm border-[0.5px] px-1.5 text-[11px] font-medium leading-none"
          >
            <PlusSignIcon className="h-3 w-3" />
            Add
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-64 p-0">
          <Command shouldFilter>
            <CommandInput placeholder="Search tags..." className="h-8 text-xs" />
            <CommandList className="max-h-56">
              <CommandEmpty className="py-3 text-center text-xs text-muted-foreground">
                No tags found
              </CommandEmpty>
              {tags.length > 0 && (
                <CommandGroup>
                  {tags.map((tag) => (
                    <CommandItem
                      key={tag.id}
                      value={tag.name}
                      data-checked={selectedTagIds.includes(tag.id)}
                      onSelect={() => onToggleTag(tag.id)}
                    >
                      <span
                        className="h-2 w-2 rounded-full"
                        style={{ backgroundColor: tag.color || 'var(--muted-foreground)' }}
                      />
                      <span className="truncate">{tag.name}</span>
                    </CommandItem>
                  ))}
                </CommandGroup>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
    </>
  );
}

interface SupportViewFiltersProps {
  conversationListFilters: ConversationListFilters;
  navFilter: NavFilter;
  selectedMailboxId: string;
  setConversationListFilter: <K extends keyof ConversationListFilters>(key: K, value: ConversationListFilters[K]) => void;
  setConversationMailboxFilters: (ids: string[]) => void;
  supportTags: SupportTag[];
  teamInboxFilterOptions: Pick<SupportInboxScope, 'id' | 'name'>[];
  slaEnabled: boolean;
  /** Request types to filter by; the section hides when there are none. */
  requestTypes?: { id: string; name: string }[];
}

export function SupportViewFilters({ conversationListFilters, navFilter, selectedMailboxId, setConversationListFilter, setConversationMailboxFilters, supportTags, teamInboxFilterOptions, slaEnabled, requestTypes = [] }: SupportViewFiltersProps) {
  const stateLocked = isFixedStateView(navFilter);
  const lockReason = stateLocked ? 'State is fixed for this inbox.' : undefined;
  const splitWaiting = stateLocked || navFilter === 'inbox' || navFilter === 'snoozed';
  const toggleStateFilter = useCallback((state: ConversationStateFilter | 'waiting') => {
    if (stateLocked) return;
    const currentStates = conversationListFilters.states;
    const targets: readonly ConversationStateFilter[] = state === 'waiting' ? WAITING_STATES : [state];
    const nextStates = targets.some((value) => currentStates.includes(value))
      ? currentStates.filter((value) => !targets.includes(value))
      : [...currentStates, ...targets];
    if (nextStates.length === 0) return;
    const defaults = defaultStatesForNav(navFilter);
    const backToDefault = defaults.length === nextStates.length && defaults.every(s => nextStates.includes(s));
    setConversationListFilter('states', backToDefault ? defaults : nextStates);
  }, [conversationListFilters.states, navFilter, setConversationListFilter, stateLocked]);

  const toggleAssignmentFilter = useCallback((assignment: ConversationAssignmentFilter) => {
    const currentAssignments = conversationListFilters.assignment;
    const nextAssignments = currentAssignments.includes(assignment)
      ? currentAssignments.filter((value) => value !== assignment)
      : [...currentAssignments, assignment];
    if (navFilter === 'mine' && nextAssignments.length === 0) return;
    setConversationListFilter('assignment', nextAssignments);
  }, [conversationListFilters.assignment, navFilter, setConversationListFilter]);

  const toggleMailboxFilter = useCallback((mailboxId: string) => {
    if (mailboxId === 'all') {
      setConversationMailboxFilters(navFilter === 'inbox' ? ['all'] : []);
      return;
    }
    const currentMailboxIds = conversationListFilters.mailboxIds.length > 0
      ? conversationListFilters.mailboxIds
      : selectedMailboxId !== 'all'
        ? [selectedMailboxId]
        : navFilter === 'inbox'
          ? ['shared']
          : [];
    if (currentMailboxIds.length === 0) {
      setConversationMailboxFilters([mailboxId]);
      return;
    }
    const scopedMailboxIds = currentMailboxIds.filter((value) => value !== 'all');
    const nextMailboxIds = scopedMailboxIds.includes(mailboxId)
      ? scopedMailboxIds.filter((value) => value !== mailboxId)
      : [...scopedMailboxIds, mailboxId];
    if (nextMailboxIds.length === 0) return;
    setConversationMailboxFilters(nextMailboxIds);
  }, [conversationListFilters.mailboxIds, navFilter, selectedMailboxId, setConversationMailboxFilters]);

  const toggleTagFilter = useCallback((tagId: string) => {
    const currentTags = conversationListFilters.tagIds;
    const nextTags = currentTags.includes(tagId)
      ? currentTags.filter((value) => value !== tagId)
      : [...currentTags, tagId];
    setConversationListFilter('tagIds', nextTags);
  }, [conversationListFilters.tagIds, setConversationListFilter]);

  const toggleAIStateFilter = useCallback((aiState: ConversationAIStateFilter) => {
    const currentStates = conversationListFilters.aiStates;
    const nextStates = currentStates.includes(aiState)
      ? currentStates.filter((value) => value !== aiState)
      : [...currentStates, aiState];
    setConversationListFilter('aiStates', nextStates);
  }, [conversationListFilters.aiStates, setConversationListFilter]);

  return <div className="space-y-4">
    <FilterSection title="State" lockReason={lockReason}>
      {[
        ['Open', 'open'],
        ...(splitWaiting ? [
          ['Waiting on customer', 'waiting_on_customer'],
          ['Waiting on team', 'waiting_on_team'],
        ] : [['Waiting', 'waiting']]),
        ['Resolved', 'resolved'],
        ['Spam', 'spam'],
      ].map(([label, value]) => (
        <FilterPill
          key={value}
          selected={value === 'waiting'
            ? WAITING_STATES.some((state) => conversationListFilters.states.includes(state))
            : conversationListFilters.states.includes(value as ConversationStateFilter)}
          disabled={stateLocked}
          disabledReason={lockReason}
          onClick={() => toggleStateFilter(value as ConversationStateFilter | 'waiting')}
        >
          {label}
        </FilterPill>
      ))}
    </FilterSection>
    <FilterSection title="Priority">
      {CONVERSATION_PRIORITY_OPTIONS.map(({ value, label }) => (
        <FilterPill
          key={value}
          selected={(conversationListFilters.priorities ?? []).includes(value)}
          onClick={() => {
            const selected = conversationListFilters.priorities ?? [];
            setConversationListFilter('priorities', selected.includes(value)
              ? selected.filter(priority => priority !== value)
              : [...selected, value]);
          }}
        >
          {label}
        </FilterPill>
      ))}
    </FilterSection>
    {requestTypes.length > 0 ? (
      <FilterSection title="Request type">
        {[...requestTypes, { id: 'none', name: 'No type' }].map(({ id, name }) => (
          <FilterPill
            key={id}
            selected={(conversationListFilters.requestTypeIds ?? []).includes(id)}
            onClick={() => {
              const selected = conversationListFilters.requestTypeIds ?? [];
              setConversationListFilter('requestTypeIds', selected.includes(id) ? selected.filter((value) => value !== id) : [...selected, id]);
            }}
          >
            {name}
          </FilterPill>
        ))}
      </FilterSection>
    ) : null}
    <FilterSection title="AI state">
      {([
        ['AI handling', 'handling'],
        ['AI handoff', 'handoff'],
        ['AI resolved', 'resolved'],
      ] as Array<[string, ConversationAIStateFilter]>).map(([label, value]) => (
        <FilterPill
          key={value}
          selected={conversationListFilters.aiStates.includes(value)}
          onClick={() => toggleAIStateFilter(value)}
        >
          {label}
        </FilterPill>
      ))}
    </FilterSection>
    <FilterSection title="Assignment">
      {[
        ['Assigned to me', 'me'],
        ['Mentioned me', 'mentioned_me'],
        ['Opened by me', 'opened_by_me'],
        ['Unassigned', 'unassigned'],
        ['Assigned to others', 'others'],
      ].map(([label, value]) => (
        <FilterPill
          key={value}
          selected={conversationListFilters.assignment.includes(value as ConversationAssignmentFilter)}
          onClick={() => toggleAssignmentFilter(value as ConversationAssignmentFilter)}
        >
          {label}
        </FilterPill>
      ))}
    </FilterSection>
    <FilterSection title="Tags">
      <TagFilterSelector
        tags={supportTags}
        selectedTagIds={conversationListFilters.tagIds}
        onToggleTag={toggleTagFilter}
      />
    </FilterSection>
    <FilterSection title="Team inbox">
      <FilterPill
        selected={
          conversationListFilters.mailboxIds.includes('all') ||
          (selectedMailboxId === 'all' && conversationListFilters.mailboxIds.length === 0 && navFilter !== 'inbox')
        }
        onClick={() => toggleMailboxFilter('all')}
      >
        All
      </FilterPill>
      <FilterPill
        selected={
          conversationListFilters.mailboxIds.length > 0
            ? conversationListFilters.mailboxIds.includes('shared')
            : selectedMailboxId === 'all' && navFilter === 'inbox'
        }
        onClick={() => toggleMailboxFilter('shared')}
      >
        Main inbox
      </FilterPill>
      {teamInboxFilterOptions.map((mailbox) => (
        <FilterPill
          key={mailbox.id}
          selected={
            conversationListFilters.mailboxIds.length > 0
              ? conversationListFilters.mailboxIds.includes(mailbox.id)
              : selectedMailboxId === mailbox.id
          }
          onClick={() => toggleMailboxFilter(mailbox.id)}
        >
          {mailbox.name}
        </FilterPill>
      ))}
    </FilterSection>
    <FilterSection title="SLA">
      {([
        ['Breached', 'breached'],
        ['Due within an hour', 'due_soon'],
      ] as const).map(([label, value]) => (
        <FilterPill
          key={value}
          disabled={!slaEnabled}
          selected={conversationListFilters.sla === value}
          onClick={() => setConversationListFilter('sla', conversationListFilters.sla === value ? undefined : value)}
        >
          {label}
        </FilterPill>
      ))}
    </FilterSection>
    <FilterSection title="Sort">
      {[
        [navFilter === 'waiting' ? 'Longest waiting' : 'Newest', 'newest'],
        [navFilter === 'waiting' ? 'Shortest waiting' : 'Oldest', 'oldest'],
        ['Next SLA due', 'sla'],
      ].map(([label, value]) => (
        <FilterPill
          key={value}
          disabled={value === 'sla' && !slaEnabled}
          selected={conversationListFilters.sort === value}
          onClick={() => setConversationListFilter('sort', value as ConversationSortOrder)}
        >
          {label}
        </FilterPill>
      ))}
    </FilterSection>
  </div>;
}
