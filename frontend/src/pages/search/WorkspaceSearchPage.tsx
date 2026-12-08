import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useNavigate, useRouter, useSearch } from '@tanstack/react-router';
import { ArrowLeft02Icon, ArrowRight02Icon, Cancel01Icon, Search01Icon } from '@/lib/icons';
import { Button } from '@/components/ui/button';
import { QuietSearchInput } from '@/components/design-system/quiet';
import { useTitle } from '@/hooks/useTitle';
import { useWorkspaceSearch } from '@/hooks/queries/useSearch';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { SupportSearchPage } from '@/pages/pm/SupportSearch';
import type { WorkspaceSearchEntityType, WorkspaceSearchItem } from '@/lib/services/searchService';
import {
  SEARCH_APPS,
  SEARCH_ENTITY_LABELS,
  groupSearchResults,
  isSearchEntityType,
  parseSearchApps,
  searchResultHref,
  searchReturnKey,
  searchScopeLabel,
  searchTypesForApps,
  serializeSearchApps,
  showContext,
  type SearchAppId,
} from '@/lib/workspaceSearch';
import { cn } from '@/lib/utils';

const OVERVIEW_LIMIT = 50;
const OVERVIEW_ITEMS_PER_GROUP = 5;
const TYPE_PAGE_SIZE = 25;
// The shared search ranks at most 500 + limit results per request.
const MAX_OFFSET = 500;

export interface WorkspaceSearchRouteSearch {
  q?: string;
  apps?: string;
  type?: string;
  offset?: number;
  [key: string]: unknown;
}

export function WorkspaceSearchPage() {
  const workspace = useWorkspaceStore((state) => state.currentWorkspace);
  const slug = workspace?.slug ?? '';
  const navigate = useNavigate();
  const router = useRouter();
  const search = useSearch({ strict: false }) as WorkspaceSearchRouteSearch;
  const q = typeof search.q === 'string' ? search.q.trim() : '';
  const apps = useMemo(() => parseSearchApps(search.apps), [search.apps]);
  const types = useMemo(() => searchTypesForApps(apps), [apps]);
  const type = isSearchEntityType(search.type) && types.includes(search.type) ? search.type : undefined;
  const [draft, setDraft] = useState(q);

  useTitle('Search');
  useEffect(() => setDraft(q), [q]);

  const update = (patch: Partial<WorkspaceSearchRouteSearch>, keepFilters = true) => {
    const next: Record<string, unknown> = keepFilters ? { ...search } : { q: search.q, apps: search.apps, type: search.type };
    Object.assign(next, patch);
    Object.keys(next).forEach((key) => {
      if (next[key] === undefined || next[key] === '') delete next[key];
    });
    void navigate({ to: '/w/$slug/search', params: { slug }, search: next as never });
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    update({ q: draft.trim() || undefined, offset: undefined, page: undefined });
  };

  const setApps = (nextApps: SearchAppId[]) => {
    const nextTypes = searchTypesForApps(nextApps);
    const onlySupport = nextApps.length === 1 && nextApps[0] === 'support';
    const nextType = onlySupport ? 'support_conversation' : type && nextTypes.includes(type) ? type : undefined;
    update({ apps: serializeSearchApps(nextApps), type: nextType, offset: undefined, page: undefined }, nextType === 'support_conversation');
  };

  const toggleApp = (app: SearchAppId) => {
    setApps(apps.includes(app) ? apps.filter((id) => id !== app) : [...apps, app]);
  };

  const setType = (nextType: WorkspaceSearchEntityType | undefined) => {
    update({ type: nextType, offset: undefined, page: undefined }, nextType === 'support_conversation');
  };

  const close = () => {
    const returnTo = window.sessionStorage.getItem(searchReturnKey(slug));
    if (returnTo && returnTo.startsWith(`/w/${slug}/`) && !returnTo.startsWith(`/w/${slug}/search`)) {
      router.history.push(returnTo);
      return;
    }
    if (window.history.length > 1) {
      window.history.back();
      return;
    }
    void navigate({ to: '/w/$slug', params: { slug } });
  };

  if (!workspace) {
    return <p className="p-4 text-sm text-muted-foreground">Workspace not found.</p>;
  }

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <form onSubmit={submit} className="flex flex-col gap-2 border-b px-4 pb-2 pt-3 md:px-6">
        <div className="flex items-center gap-2">
          <div className="min-w-0 flex-1">
            <QuietSearchInput
              autoFocus
              value={draft}
              maxLength={256}
              onChange={(event) => setDraft(event.target.value)}
              placeholder={`Search ${searchScopeLabel(apps)}`}
              aria-label="Search"
            />
          </div>
          <Button type="submit" className="h-10 gap-2">
            <Search01Icon className="h-4 w-4" />
            Search
          </Button>
          <Button type="button" variant="ghost" size="icon" className="h-10 w-10" onClick={close} aria-label="Close search" title="Close search">
            <Cancel01Icon className="h-4 w-4" />
          </Button>
        </div>
        <div role="group" aria-label="Search in" className="flex flex-wrap items-center gap-3 text-[12.5px]">
          <span className="text-muted-foreground">Search in</span>
          <TextToggle label="All" active={apps.length === 0} onClick={() => setApps([])} />
          {SEARCH_APPS.map((app) => (
            <TextToggle key={app.id} label={app.label} active={apps.includes(app.id)} onClick={() => toggleApp(app.id)} />
          ))}
        </div>
        <div role="group" aria-label="Result types" className="flex flex-wrap items-center gap-3 text-[12.5px] md:hidden">
          <TextToggle label="All results" active={!type} onClick={() => setType(undefined)} />
          {types.map((entityType) => (
            <TextToggle key={entityType} label={SEARCH_ENTITY_LABELS[entityType]} active={type === entityType} onClick={() => setType(entityType)} />
          ))}
        </div>
      </form>

      <div className="flex min-h-0 flex-1">
        <nav aria-label="Result types" className="hidden w-48 shrink-0 flex-col gap-0.5 border-r px-3 py-3 md:flex">
          <RailItem label="All results" active={!type} onClick={() => setType(undefined)} />
          {types.map((entityType) => (
            <RailItem key={entityType} label={SEARCH_ENTITY_LABELS[entityType]} active={type === entityType} onClick={() => setType(entityType)} />
          ))}
        </nav>

        <div className="min-h-0 min-w-0 flex-1">
          {type === 'support_conversation' ? (
            <SupportSearchPage embedded />
          ) : !q ? (
            <EmptyState title={`Search ${searchScopeLabel(apps)}`} description="Type a query and press Enter. Pick Support to search conversations with filters only." />
          ) : type ? (
            <TypeResults workspaceId={workspace.id} slug={slug} q={q} type={type} offset={Number(search.offset) || 0} onOffset={(offset) => update({ offset: offset || undefined })} />
          ) : (
            <OverviewResults workspaceId={workspace.id} slug={slug} q={q} types={types} onShowAll={setType} />
          )}
        </div>
      </div>
    </div>
  );
}

function OverviewResults({ workspaceId, slug, q, types, onShowAll }: {
  workspaceId: string;
  slug: string;
  q: string;
  types: WorkspaceSearchEntityType[];
  onShowAll: (type: WorkspaceSearchEntityType) => void;
}) {
  const { data, isFetching, error } = useWorkspaceSearch(workspaceId, { q, types, limit: OVERVIEW_LIMIT, perType: OVERVIEW_ITEMS_PER_GROUP });
  const groups = groupSearchResults(data?.results ?? []);

  if (error) return <EmptyState title="Search failed" description={error.message} />;
  if (!data && isFetching) return <p className="px-6 py-4 text-sm text-muted-foreground">Searching…</p>;
  if (groups.length === 0) return <EmptyState title="No results" description="Try a broader query or search all apps." />;

  return (
    <div data-slot="search-overview" className="h-full overflow-y-auto pb-6">
      {groups.map((group) => (
        <section key={group.type} className="border-b last:border-b-0">
          <div className="flex items-center justify-between px-6 pb-1 pt-4">
            <h2 className="text-[12.5px] font-semibold text-foreground">{SEARCH_ENTITY_LABELS[group.type]}</h2>
            <button type="button" className="text-[12.5px] text-muted-foreground hover:text-foreground" onClick={() => onShowAll(group.type)}>
              Show all
            </button>
          </div>
          <ResultRows slug={slug} items={group.items.slice(0, OVERVIEW_ITEMS_PER_GROUP)} />
        </section>
      ))}
    </div>
  );
}

function TypeResults({ workspaceId, slug, q, type, offset, onOffset }: {
  workspaceId: string;
  slug: string;
  q: string;
  type: WorkspaceSearchEntityType;
  offset: number;
  onOffset: (offset: number) => void;
}) {
  const safeOffset = Math.min(Math.max(0, offset), MAX_OFFSET);
  const { data, isFetching, error } = useWorkspaceSearch(workspaceId, { q, types: [type], limit: TYPE_PAGE_SIZE, offset: safeOffset });
  const items = data?.results ?? [];

  if (error) return <EmptyState title="Search failed" description={error.message} />;
  if (!data && isFetching) return <p className="px-6 py-4 text-sm text-muted-foreground">Searching…</p>;
  if (items.length === 0) return <EmptyState title={`No ${SEARCH_ENTITY_LABELS[type].toLowerCase()} found`} description="Try a broader query." />;

  const canNext = !!data?.has_more && safeOffset + TYPE_PAGE_SIZE <= MAX_OFFSET;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto">
        <ResultRows slug={slug} items={items} />
      </div>
      {(safeOffset > 0 || canNext) && (
        <div className="flex h-14 shrink-0 items-center justify-between border-t px-6">
          <Button type="button" variant="outline" size="sm" disabled={safeOffset === 0 || isFetching} onClick={() => onOffset(Math.max(0, safeOffset - TYPE_PAGE_SIZE))}>
            <ArrowLeft02Icon className="h-4 w-4" />
            Previous
          </Button>
          <Button type="button" variant="outline" size="sm" disabled={!canNext || isFetching} onClick={() => onOffset(safeOffset + TYPE_PAGE_SIZE)}>
            Next
            <ArrowRight02Icon className="h-4 w-4" />
          </Button>
        </div>
      )}
    </div>
  );
}

function ResultRows({ slug, items }: { slug: string; items: WorkspaceSearchItem[] }) {
  const navigate = useNavigate();
  const open = (item: WorkspaceSearchItem) => {
    const { href, fullReload } = searchResultHref(slug, item);
    if (fullReload) {
      window.location.assign(href);
      return;
    }
    void navigate({ to: href });
  };

  return (
    <div className="divide-y">
      {items.map((item) => (
        <button
          key={`${item.entity_type}:${item.id}`}
          type="button"
          data-slot="search-result-row"
          className="group flex w-full min-w-0 items-center gap-3 px-6 py-2.5 text-left transition-colors hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          onClick={() => open(item)}
        >
          {item.key && (
            <span className="shrink-0 font-mono text-[11px] text-muted-foreground">
              {item.entity_type === 'support_conversation' ? `#${item.key}` : item.key}
            </span>
          )}
          <span className="min-w-0 truncate text-sm font-medium text-foreground">{item.title}</span>
          {showContext(item) && <span className="ml-auto min-w-0 max-w-[50%] truncate text-xs text-muted-foreground">{item.context}</span>}
          <ArrowRight02Icon className={cn('h-4 w-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5', !showContext(item) && 'ml-auto')} />
        </button>
      ))}
    </div>
  );
}

function TextToggle({ label, active, onClick }: { label: string; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn('rounded-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring', active ? 'font-semibold text-foreground' : 'text-muted-foreground hover:text-foreground')}
    >
      {label}
    </button>
  );
}

function RailItem({ label, active, onClick }: { label: string; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-current={active ? 'page' : undefined}
      onClick={onClick}
      className={cn('rounded-md px-2 py-1.5 text-left text-[13px] transition-colors hover:bg-muted/50', active ? 'bg-muted font-semibold text-foreground' : 'text-muted-foreground')}
    >
      {label}
    </button>
  );
}

function EmptyState({ title, description }: { title: string; description: string }) {
  return (
    <div className="flex h-full min-h-[320px] items-center justify-center px-6">
      <div className="max-w-md text-center">
        <h2 className="text-base font-semibold">{title}</h2>
        <p className="mt-1 text-sm leading-6 text-muted-foreground">{description}</p>
      </div>
    </div>
  );
}
