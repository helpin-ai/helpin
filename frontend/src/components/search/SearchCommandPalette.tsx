import { reloadToUpdate, useAppUpdate } from '@/lib/appUpdates';
import { useCallback, useEffect, useMemo, useRef, useState, type ComponentType, type KeyboardEvent, type MouseEvent } from 'react';
import { useNavigate } from '@tanstack/react-router';
import {
  ArrowReloadHorizontalIcon,
  BookOpen01Icon,
  Briefcase01Icon,
  BubbleChatIcon,
  Building03Icon,
  Cancel01Icon,
  Clock01Icon,
  DollarCircleIcon,
  File01Icon,
  FolderKanbanIcon,
  Loading01Icon,
  Message01Icon,
  RecordIcon,
  Search01Icon,
  Target01Icon,
  Target02Icon,
  UserIcon,
} from '@/lib/icons';
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { useSearchCommandStore } from '@/stores/searchCommandStore';
import { getSettingsSidebarGroups } from '@/lib/settingsSections';
import { usePermissions, useWorkspaceAccess } from '@/hooks/queries';
import {
  searchService,
  type WorkspaceSearchEntityType,
  type WorkspaceSearchItem,
} from '@/lib/services/searchService';
import { supportService } from '@/lib/services/supportService';
import { useSupportMailboxes, useSupportTags } from '@/hooks/queries/useSupport';
import type { SupportConversationSearchResult } from '@/lib/pmTypes';
import {
  SEARCH_FILTER_KEYS,
  activeSearchFilterToken,
  addSearchFilter,
  appsForSearchFilters,
  describeSearchFilters,
  effectiveSearchFilters,
  extractSearchFilterTokens,
  hasSupportSearchFilters,
  loadRecentSearches,
  matchSearchFilterOptions,
  recentSearchId,
  saveRecentSearch,
  searchFilterOptions,
  searchFilterTypes,
  setSearchFilterValues,
  supportSearchFiltersApply,
  supportSearchParams,
  type RecentSearch,
  type SearchFilter,
  type SearchFilterKey,
  type SearchFilterOption,
} from '@/lib/searchFilters';
import { QuietFilterDropdown } from '@/components/design-system/quiet';
import {
  SEARCH_APPS,
  SEARCH_ENTITY_LABELS,
  groupSearchResults,
  searchAppFromPath,
  searchResultHref,
  searchReturnKey,
  searchScopeLabel,
  searchTypesForApps,
  serializeSearchApps,
  showContext,
  type SearchAppId,
} from '@/lib/workspaceSearch';
import { normalizeCommandSearchText } from '@/components/search/searchCommandPaletteModel';
import { cn } from '@/lib/utils';

const PALETTE_RESULT_LIMIT = 40;
const PALETTE_ITEMS_PER_GROUP = 5;

const ENTITY_ICONS: Record<WorkspaceSearchEntityType, { icon: ComponentType<{ className?: string }>; className: string }> = {
  support_conversation: { icon: BubbleChatIcon, className: 'text-sky-500' },
  task: { icon: RecordIcon, className: 'text-blue-500' },
  epic: { icon: BookOpen01Icon, className: 'text-purple-500' },
  sprint: { icon: Target02Icon, className: 'text-green-500' },
  objective: { icon: Target01Icon, className: 'text-orange-500' },
  document: { icon: File01Icon, className: 'text-blue-400' },
  crm_contact: { icon: UserIcon, className: 'text-emerald-500' },
  crm_company: { icon: Building03Icon, className: 'text-emerald-600' },
  crm_deal: { icon: DollarCircleIcon, className: 'text-amber-500' },
  workspace_member: { icon: UserIcon, className: 'text-cyan-500' },
};

const PALETTE_SUGGESTION_LIMIT = 8;

/** Same title fallback as the workspace search endpoint uses for conversations. */
function conversationSearchItem(result: SupportConversationSearchResult): WorkspaceSearchItem {
  const { conversation } = result;
  return {
    entity_type: 'support_conversation',
    id: conversation.id,
    key: result.display_id > 0 ? String(result.display_id) : undefined,
    title: conversation.subject?.trim() || conversation.customer_name?.trim() || conversation.customer_email?.trim() || 'Conversation',
    context: result.snippet?.trim() || undefined,
  };
}

function addApps(current: SearchAppId[], next: SearchAppId[]) {
  return next.reduce((acc, app) => (acc.includes(app) ? acc : [...acc, app]), current);
}

function matchesQuery(label: string, query: string) {
  const needle = normalizeCommandSearchText(query);
  return !needle || normalizeCommandSearchText(label).includes(needle);
}

export function SearchCommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const updateAvailable = useAppUpdate(state => state.available);
  const navigate = useNavigate();
  const workspace = useWorkspaceStore((s) => s.currentWorkspace);
  const initialApps = useSearchCommandStore((s) => s.initialApps);
  const { data: access } = useWorkspaceAccess(workspace?.id ?? '');
  const permissions = usePermissions(access);
  const [query, setQuery] = useState('');
  const [apps, setApps] = useState<SearchAppId[]>([]);
  const [filters, setFilters] = useState<SearchFilter[]>([]);
  const [recent, setRecent] = useState<RecentSearch[]>([]);
  const [results, setResults] = useState<WorkspaceSearchItem[]>([]);
  const [searching, setSearching] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const slug = workspace?.slug ?? '';
  const canSearchSupport = access?.modules?.includes('support') ?? false;
  // Tag and inbox names are only needed to resolve support filters, so load them while the box is open.
  const { data: tags = [] } = useSupportTags(open && canSearchSupport ? workspace?.id ?? '' : '');
  const { data: mailboxes = [] } = useSupportMailboxes(open && canSearchSupport ? workspace?.id ?? '' : '');
  const sources = useMemo(() => ({ tags, mailboxes }), [tags, mailboxes]);

  // Each opening starts in the app the user is in, unless the opener chose a scope.
  useEffect(() => {
    if (open) {
      const current = searchAppFromPath(window.location.pathname, slug);
      setApps(initialApps ?? (current ? [current] : []));
      setRecent(workspace?.id ? loadRecentSearches(workspace.id) : []);
      return;
    }
    setQuery('');
    setFilters([]);
    setResults([]);
    setSearching(false);
  }, [open, initialApps, slug, workspace?.id]);

  const activeToken = activeSearchFilterToken(query);
  const text = (activeToken ? query.slice(0, activeToken.start) : query).trim();
  const suggestions = activeToken
    ? matchSearchFilterOptions(activeToken.key, activeToken.partial, sources)
        .filter((option) => activeToken.key === 'in' || !filters.some((f) => f.key === activeToken.key && f.value === option.value))
        .slice(0, PALETTE_SUGGESTION_LIMIT)
    : [];
  // Filters outside the current scope stay in state but stop applying until the scope includes them again.
  const supportApplies = supportSearchFiltersApply(filters, apps, canSearchSupport);
  const active = effectiveSearchFilters(filters, apps, canSearchSupport);
  const supportFiltered = hasSupportSearchFilters(active);
  const supportParams = supportSearchParams(active);
  const activeTypes = searchFilterTypes(active);
  // Support filters only apply to conversations; a type filter narrows to those types.
  const types: WorkspaceSearchEntityType[] = supportFiltered
    ? ['support_conversation']
    : activeTypes.length ? activeTypes : searchTypesForApps(apps);
  // The search effect keys on these strings so it reruns only when the request changes.
  const typesKey = types.join(',');
  const supportParamsKey = JSON.stringify(supportParams);

  // A typed filter brings its app into scope (from "All" it narrows to that app), so it always applies.
  const applyFilters = useCallback((nextFilters: SearchFilter[], nextApps: SearchAppId[]) => {
    if (nextFilters.length) setFilters((current) => nextFilters.reduce(addSearchFilter, current));
    const needed = [...nextApps, ...appsForSearchFilters(nextFilters)];
    if (needed.length) setApps((current) => addApps(current, needed));
  }, []);

  const setFilterValues = (key: SearchFilterKey, values: string[]) => {
    setFilters((current) => setSearchFilterValues(current, key, values, sources));
  };

  const handleQueryChange = (next: string) => {
    const extracted = extractSearchFilterTokens(next, sources);
    applyFilters(extracted.filters, extracted.apps);
    setQuery(extracted.text);
  };

  const pickSuggestion = (option: SearchFilterOption) => {
    if (!activeToken) return;
    if (activeToken.key === 'in') applyFilters([], [option.value as SearchAppId]);
    else applyFilters([{ key: activeToken.key, value: option.value, label: option.label }], []);
    setQuery(query.slice(0, activeToken.start));
  };

  const startFilter = (key: SearchFilterKey) => {
    setQuery((current) => `${current && !current.endsWith(' ') ? `${current} ` : current}${key}:`);
    inputRef.current?.focus();
  };

  useEffect(() => {
    const q = text;
    const isSupportSearch = supportParamsKey !== '{}';
    if (!workspace?.id || (!q && !isSupportSearch)) {
      setResults([]);
      setSearching(false);
      return;
    }

    setSearching(true);
    clearTimeout(timerRef.current ?? undefined);
    abortRef.current?.abort();

    timerRef.current = setTimeout(async () => {
      const controller = new AbortController();
      abortRef.current = controller;
      let items: WorkspaceSearchItem[] = [];
      if (isSupportSearch) {
        const { data } = await supportService.searchConversations(workspace.id, {
          q: q || undefined,
          ...(JSON.parse(supportParamsKey) as ReturnType<typeof supportSearchParams>),
          sort: q ? undefined : 'newest',
          per_page: PALETTE_ITEMS_PER_GROUP,
        });
        items = data?.data.map(conversationSearchItem) ?? [];
      } else {
        const { data, error } = await searchService.searchWorkspace(
          workspace.id,
          { q, types: typesKey.split(',') as WorkspaceSearchEntityType[], limit: PALETTE_RESULT_LIMIT, perType: PALETTE_ITEMS_PER_GROUP },
          { signal: controller.signal },
        );
        items = error || !data ? [] : data.results;
      }
      if (controller.signal.aborted) return;
      setResults(items);
      setSearching(false);
    }, 300);

    return () => {
      clearTimeout(timerRef.current ?? undefined);
      abortRef.current?.abort();
    };
  }, [text, typesKey, supportParamsKey, workspace?.id]);

  const toggleApp = (app: SearchAppId | 'all') => {
    if (app === 'all') {
      setApps([]);
      return;
    }
    setApps((current) => (current.includes(app) ? current.filter((id) => id !== app) : [...current, app]));
  };

  const workspaceId = workspace?.id;
  const rememberSearch = () => {
    if (workspaceId) saveRecentSearch(workspaceId, { q: text, apps, filters: active });
  };

  const openResultsPage = () => {
    const q = text;
    rememberSearch();
    onOpenChange(false);
    const here = `${window.location.pathname}${window.location.search}`;
    if (!window.location.pathname.startsWith(`/w/${slug}/search`)) {
      window.sessionStorage.setItem(searchReturnKey(slug), here);
    }
    // Support alone, or any support filter, opens straight into the full conversation search with those filters.
    const type = supportFiltered || (apps.length === 1 && apps[0] === 'support')
      ? 'support_conversation'
      : activeTypes.length === 1 ? activeTypes[0] : undefined;
    void navigate({
      to: '/w/$slug/search',
      params: { slug },
      search: { q: q || undefined, apps: serializeSearchApps(apps), type, ...(supportFiltered ? supportParams : {}) } as never,
    });
  };

  const openResult = (item: WorkspaceSearchItem) => {
    rememberSearch();
    onOpenChange(false);
    const { href, fullReload } = searchResultHref(slug, item);
    if (fullReload) {
      window.location.assign(href);
      return;
    }
    void navigate({ to: href });
  };

  const restoreRecent = (entry: RecentSearch) => {
    setQuery(entry.q);
    setApps(entry.apps);
    setFilters(entry.filters);
  };

  const handleInputKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Tab' && suggestions.length > 0) {
      event.preventDefault();
      pickSuggestion(suggestions[0]);
    }
  };

  const quickNavItems = [
    { label: 'Projects', icon: FolderKanbanIcon, path: `/w/${slug}/pm/my-work` },
    { label: 'CRM', icon: Briefcase01Icon, path: `/w/${slug}/crm/contacts` },
    { label: 'Support', icon: Message01Icon, path: `/w/${slug}/support` },
    { label: 'Docs', icon: File01Icon, path: `/w/${slug}/docs` },
  ].filter((item) => matchesQuery(item.label, text));

  const settingsNavItems = getSettingsSidebarGroups(
    permissions.canManageSettings, permissions.permissionSet, permissions.modules,
  ).flatMap(group => group.sections).map((s) => ({
    label: s.label,
    icon: s.icon,
    path: `/w/${slug}/settings/${s.id}`,
  })).filter((item) => matchesQuery(item.label, text));

  const groups = groupSearchResults(results);
  const hasQuery = text.length > 0 || supportFiltered;
  const scopeLabel = searchScopeLabel(apps);
  const resultsLabel = supportFiltered ? 'Support' : activeTypes.length ? activeTypes.map((type) => SEARCH_ENTITY_LABELS[type]).join(', ') : scopeLabel;
  const showNav = !activeToken && active.length === 0;
  const showRecent = !query && active.length === 0 && recent.length > 0;
  const scopeTypes = searchTypesForApps(apps) as string[];
  const typeOptions = searchFilterOptions('type', sources).filter((option) => scopeTypes.includes(option.value));
  // Conversation filters show once conversations are the focus: Support selected, or Type set to Conversations.
  const filterDefs = SEARCH_FILTER_KEYS.filter((def) => (def.supportOnly ? supportApplies : typeOptions.length > 1));
  const filterValues = (key: SearchFilterKey) => filters.filter((f) => f.key === key).map((f) => f.value);

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Search"
      description={`Search across ${workspace?.name ?? 'workspace'}`}
      className="self-start justify-self-center border-border/70 shadow-xl sm:mt-[12vh] sm:max-w-2xl"
      showCloseButton={false}
      shouldFilter={false}
    >
      <CommandInput
        placeholder={`Search ${scopeLabel}…`}
        value={query}
        onValueChange={handleQueryChange}
        onKeyDown={handleInputKeyDown}
        ref={inputRef}
      />
      <div data-slot="search-scope" role="group" aria-label="Search in" className="flex flex-wrap items-center gap-x-3 gap-y-1 whitespace-nowrap border-b px-4 py-2 text-[12.5px]">
        <span className="text-muted-foreground">Search in</span>
        <ScopeOption label="All" active={apps.length === 0} onClick={() => toggleApp('all')} />
        {SEARCH_APPS.map((app) => (
          <ScopeOption key={app.id} label={app.label} active={apps.includes(app.id)} onClick={() => toggleApp(app.id)} />
        ))}
      </div>
      {filterDefs.length > 0 && (
        <div data-slot="search-filters" role="group" aria-label="Filters" className="flex flex-wrap items-center gap-0.5 border-b px-2 py-1">
          {filterDefs.map((def) => {
            const selected = filterValues(def.key);
            if (def.input === 'text') {
              return (
                <TextFilter
                  key={def.key}
                  label={def.label}
                  value={selected[0]}
                  onEdit={() => startFilter(def.key)}
                  onClear={() => setFilterValues(def.key, [])}
                />
              );
            }
            const options = def.key === 'type' ? typeOptions : searchFilterOptions(def.key, sources);
            return (
              <QuietFilterDropdown
                key={def.key}
                multiple
                label={def.label}
                emptyLabel={def.label}
                showLabel={selected.length > 0 ? 'inline' : false}
                searchable={options.length > 7}
                options={options.map(({ value, label }) => ({ value, label }))}
                selected={selected}
                // Single-value filters reuse the multi-select menu for its clear button and keep the latest pick.
                onChange={(values) => setFilterValues(def.key, def.input === 'single' ? values.slice(-1) : values)}
              />
            );
          })}
          {active.length > 0 && (
            <button
              type="button"
              onClick={() => setFilters([])}
              className="ml-auto rounded-sm px-2 text-[12.5px] text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              Clear filters
            </button>
          )}
        </div>
      )}
      <CommandList>
        {suggestions.length > 0 && activeToken && (
          <CommandGroup heading={activeToken.key === 'in' ? 'Search in' : SEARCH_FILTER_KEYS.find((f) => f.key === activeToken.key)?.label}>
            {suggestions.map((option) => (
              <CommandItem
                key={option.value}
                value={`__filter:${activeToken.key}:${option.value}`}
                onSelect={() => pickSuggestion(option)}
                className="cursor-pointer"
              >
                <span className="font-mono text-xs text-muted-foreground">{activeToken.key}:{option.token}</span>
                <span className="truncate">{activeToken.key === 'from' ? `Customer email contains “${option.label}”` : option.label}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {showRecent && (
          <CommandGroup heading="Recent">
            {recent.map((entry) => (
              <CommandItem
                key={recentSearchId(entry)}
                value={`__recent:${recentSearchId(entry)}`}
                onSelect={() => restoreRecent(entry)}
                className="cursor-pointer"
              >
                <Clock01Icon className="h-4 w-4 text-muted-foreground" />
                <span className="truncate">{entry.q || 'Filters only'}</span>
                <span className="ml-auto max-w-[55%] shrink truncate text-xs text-muted-foreground">
                  {[searchScopeLabel(entry.apps), ...describeSearchFilters(entry.filters)].join(' · ')}
                </span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {hasQuery && !activeToken && (
          <CommandGroup>
            <CommandItem value="__search_results" onSelect={openResultsPage} className="cursor-pointer">
              <Search01Icon className="h-4 w-4 text-muted-foreground" />
              <span className="truncate">
                {text ? `Search “${text}” in ${resultsLabel}` : 'Show conversations matching these filters'}
              </span>
              <span className="ml-auto shrink-0 text-xs text-muted-foreground">All results</span>
            </CommandItem>
          </CommandGroup>
        )}

        {hasQuery && searching && results.length === 0 && (
          <div className="flex items-center justify-center gap-2 py-6 text-sm text-muted-foreground">
            <Loading01Icon className="h-4 w-4 animate-spin" />
            Searching...
          </div>
        )}

        {!searching && !activeToken && <CommandEmpty>No results found.</CommandEmpty>}

        {groups.map((group) => {
          const { icon: Icon, className } = ENTITY_ICONS[group.type];
          return (
            <CommandGroup key={group.type} heading={SEARCH_ENTITY_LABELS[group.type]}>
              {group.items.slice(0, PALETTE_ITEMS_PER_GROUP).map((item) => (
                <CommandItem
                  key={`${item.entity_type}:${item.id}`}
                  value={`${item.entity_type}:${item.id}`}
                  onSelect={() => openResult(item)}
                  className="cursor-pointer"
                >
                  <Icon className={cn('h-4 w-4', className)} />
                  {item.key && (
                    <span className="mr-1 shrink-0 whitespace-nowrap font-mono text-xs text-muted-foreground">
                      {item.entity_type === 'support_conversation' ? `#${item.key}` : item.key}
                    </span>
                  )}
                  <span className="truncate">{item.title}</span>
                  {showContext(item) && (
                    <span className="ml-auto max-w-[45%] shrink truncate text-xs text-muted-foreground">{item.context}</span>
                  )}
                </CommandItem>
              ))}
            </CommandGroup>
          );
        })}

        {showNav && updateAvailable && matchesQuery('Reload to update Helpin refresh', text) && (
          <CommandGroup heading="Helpin">
            <CommandItem value="Reload to update Helpin refresh" onSelect={() => {
              onOpenChange(false);
              void reloadToUpdate();
            }}>
              <ArrowReloadHorizontalIcon className="h-4 w-4 text-muted-foreground" />
              Reload to update
            </CommandItem>
          </CommandGroup>
        )}
        {showNav && quickNavItems.length > 0 && (
          <CommandGroup heading="Go to">
            {quickNavItems.map((item) => (
              <CommandItem
                key={item.label}
                value={`nav-${item.label}`}
                onSelect={() => {
                  onOpenChange(false);
                  navigate({ to: item.path });
                }}
                className="cursor-pointer"
              >
                <item.icon className="h-4 w-4 text-muted-foreground" />
                <span>{item.label}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}
        {showNav && settingsNavItems.length > 0 && (
          <CommandGroup heading="Settings">
            {settingsNavItems.map((item) => (
              <CommandItem
                key={item.label}
                value={`settings-${item.label}`}
                onSelect={() => {
                  onOpenChange(false);
                  navigate({ to: item.path });
                }}
                className="cursor-pointer"
              >
                <item.icon className="h-4 w-4 text-muted-foreground" />
                <span>{item.label}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}
      </CommandList>

      <div className="border-t px-3 py-2 text-xs text-muted-foreground flex items-center gap-3">
        <span>
          <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">↑↓</kbd>{' '}
          Navigate
        </span>
        <span>
          <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">↵</kbd>{' '}
          {suggestions.length > 0 ? 'Add filter' : hasQuery ? 'All results' : 'Open'}
        </span>
        {suggestions.length > 0 && (
          <span>
            <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">Tab</kbd>{' '}
            First match
          </span>
        )}
        <span>
          <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">Esc</kbd>{' '}
          Close
        </span>
        <span className="ml-auto hidden sm:inline">
          Type <kbd className="rounded border bg-muted px-1 py-0.5 text-[10px] font-mono">in:</kbd>{' '}
          <kbd className="rounded border bg-muted px-1 py-0.5 text-[10px] font-mono">type:</kbd>
          {canSearchSupport && <> <kbd className="rounded border bg-muted px-1 py-0.5 text-[10px] font-mono">is:</kbd>{' '}
            <kbd className="rounded border bg-muted px-1 py-0.5 text-[10px] font-mono">from:</kbd></>} to filter
        </span>
      </div>
    </CommandDialog>
  );
}

function ScopeOption({ label, active, onClick }: { label: string; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      // Keep focus in the search box so typing and Enter keep working after a scope change.
      onMouseDown={keepInputFocus}
      onClick={onClick}
      className={cn(
        'rounded-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        active ? 'font-semibold text-foreground' : 'font-normal text-muted-foreground hover:text-foreground',
      )}
    >
      {label}
    </button>
  );
}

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
