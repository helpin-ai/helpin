import { reloadToUpdate, useAppUpdate } from '@/lib/appUpdates';
import { useCallback, useEffect, useMemo, useRef, useState, type ComponentType } from 'react';
import { useNavigate } from '@tanstack/react-router';
import {
  ArrowReloadHorizontalIcon,
  BookOpen01Icon,
  Briefcase01Icon,
  BubbleChatIcon,
  Building03Icon,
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
  const [results, setResults] = useState<WorkspaceSearchItem[]>([]);
  const [searching, setSearching] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const slug = workspace?.slug ?? '';

  // Each opening starts in the app the user is in, unless the opener chose a scope.
  useEffect(() => {
    if (open) {
      const current = searchAppFromPath(window.location.pathname, slug);
      setApps(initialApps ?? (current ? [current] : []));
      return;
    }
    setQuery('');
    setResults([]);
    setSearching(false);
  }, [open, initialApps, slug]);

  const types = useMemo(() => searchTypesForApps(apps), [apps]);

  useEffect(() => {
    const q = query.trim();
    if (!workspace?.id || !q) {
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
      const { data, error } = await searchService.searchWorkspace(
        workspace.id,
        { q, types, limit: PALETTE_RESULT_LIMIT, perType: PALETTE_ITEMS_PER_GROUP },
        { signal: controller.signal },
      );
      if (controller.signal.aborted) return;
      setResults(error || !data ? [] : data.results);
      setSearching(false);
    }, 300);

    return () => {
      clearTimeout(timerRef.current ?? undefined);
      abortRef.current?.abort();
    };
  }, [query, types, workspace?.id]);

  const toggleApp = (app: SearchAppId | 'all') => {
    if (app === 'all') {
      setApps([]);
      return;
    }
    setApps((current) => (current.includes(app) ? current.filter((id) => id !== app) : [...current, app]));
  };

  const openResultsPage = useCallback(() => {
    const q = query.trim();
    onOpenChange(false);
    const here = `${window.location.pathname}${window.location.search}`;
    if (!window.location.pathname.startsWith(`/w/${slug}/search`)) {
      window.sessionStorage.setItem(searchReturnKey(slug), here);
    }
    // Support alone opens straight into the full conversation search and its filters.
    const type = apps.length === 1 && apps[0] === 'support' ? 'support_conversation' : undefined;
    void navigate({
      to: '/w/$slug/search',
      params: { slug },
      search: { q: q || undefined, apps: serializeSearchApps(apps), type } as never,
    });
  }, [apps, navigate, onOpenChange, query, slug]);

  const openResult = useCallback(
    (item: WorkspaceSearchItem) => {
      onOpenChange(false);
      const { href, fullReload } = searchResultHref(slug, item);
      if (fullReload) {
        window.location.assign(href);
        return;
      }
      void navigate({ to: href });
    },
    [navigate, onOpenChange, slug],
  );

  const quickNavItems = [
    { label: 'Projects', icon: FolderKanbanIcon, path: `/w/${slug}/pm/my-work` },
    { label: 'CRM', icon: Briefcase01Icon, path: `/w/${slug}/crm/contacts` },
    { label: 'Support', icon: Message01Icon, path: `/w/${slug}/support` },
    { label: 'Docs', icon: File01Icon, path: `/w/${slug}/docs` },
  ].filter((item) => matchesQuery(item.label, query));

  const settingsNavItems = getSettingsSidebarGroups(
    permissions.canManageSettings, permissions.permissionSet, permissions.modules,
  ).flatMap(group => group.sections).map((s) => ({
    label: s.label,
    icon: s.icon,
    path: `/w/${slug}/settings/${s.id}`,
  })).filter((item) => matchesQuery(item.label, query));

  const groups = groupSearchResults(results);
  const hasQuery = query.trim().length > 0;
  const scopeLabel = searchScopeLabel(apps);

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
        onValueChange={setQuery}
      />
      <div data-slot="search-scope" role="group" aria-label="Search in" className="flex items-center gap-3 border-b px-4 py-2 text-[12.5px]">
        <span className="text-muted-foreground">Search in</span>
        <ScopeOption label="All" active={apps.length === 0} onClick={() => toggleApp('all')} />
        {SEARCH_APPS.map((app) => (
          <ScopeOption key={app.id} label={app.label} active={apps.includes(app.id)} onClick={() => toggleApp(app.id)} />
        ))}
      </div>
      <CommandList>
        {hasQuery && (
          <CommandGroup>
            <CommandItem value="__search_results" onSelect={openResultsPage} className="cursor-pointer">
              <Search01Icon className="h-4 w-4 text-muted-foreground" />
              <span className="truncate">
                Search “{query.trim()}” in {scopeLabel}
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

        {!searching && <CommandEmpty>No results found.</CommandEmpty>}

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

        {updateAvailable && matchesQuery('Reload to update Helpin refresh', query) && (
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
        {quickNavItems.length > 0 && (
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
        {settingsNavItems.length > 0 && (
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
          {hasQuery ? 'All results' : 'Open'}
        </span>
        <span>
          <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">Esc</kbd>{' '}
          Close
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
      onMouseDown={(event) => event.preventDefault()}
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
