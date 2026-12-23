import { settingsPanel, settingsToolbar } from './settingsStyles';
import { useCallback, useEffect, useRef, useState } from 'react';
import { docsRedirectService, type DocsRedirect, type RedirectPair } from '@/lib/services/docsRedirectService';
import { redirectSourceLabel, redirectSourceOptions } from '@/lib/docsRedirectSources';
import { PMFilterBar } from '@/components/pm/PMFilterControls';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Delete01Icon, FilterHorizontalIcon, PlusSignIcon, PencilEdit01Icon, ArrowDown01Icon, Clock03Icon, Download04Icon, Upload01Icon } from '@/lib/icons';
import { QuietDropdown, QuietSearchInput } from '@/components/design-system/quiet';
import { toast } from 'sonner';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { ConfirmDialog } from '@/components/pm/ConfirmDialog';
import { formatRedirectTargetPath, normalizeRedirectSourcePathForDisplay } from '@/lib/docsRedirectPaths';

import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { downloadRedirectFile, redirectCsv } from '@/lib/docsRedirectCsv';
import { RedirectPath, RedirectDestination } from './RedirectLinks';
import { RedirectEditor } from './RedirectEditor';
import { RedirectImportPanel, RedirectHistory } from './RedirectImports';

const PER_PAGE = 20;

function formatTarget(redirect: DocsRedirect): string {
  return redirect.target_path ?? formatRedirectTargetPath(redirect.target_collection_slug, redirect.target_article_slug);
}

const sourceOptions = [{ value: '', label: 'All sources' }, ...redirectSourceOptions];
const sourceDefinition = {
  key: 'source', label: 'Source', options: redirectSourceOptions, singleSelect: true, searchableValues: true,
} as const;

export function RedirectsTab(props: { workspaceId: string; editable: boolean }) {
  return <WorkspaceRedirects key={props.workspaceId} {...props} />;
}

function WorkspaceRedirects({ workspaceId, editable }: { workspaceId: string; editable: boolean }) {
  const [redirects, setRedirects] = useState<DocsRedirect[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [sourceFilter, setSourceFilter] = useState('');
  const latestListRequest = useRef(0);
  const [createOpen, setCreateOpen] = useState(false);
  const [editRedirect, setEditRedirect] = useState<DocsRedirect | null>(null);
  const [base, setBase] = useState('');
  const [counts, setCounts] = useState({ published: 0, missing: 0 });
  const [status, setStatus] = useState('all');
  const [view, setView] = useState<'list' | 'import' | 'history'>('list');
  const [exporting, setExporting] = useState(false);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [deleteConfirmId, setDeleteConfirmId] = useState<string | null>(null);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());
  const [bulkDeleteConfirm, setBulkDeleteConfirm] = useState(false);
  const [bulkDeleting, setBulkDeleting] = useState(false);

  const changeSource = (value: string) => {
    if (value === sourceFilter) return;
    setSourceFilter(value);
    setPage(1);
    setSelectedIds(new Set());
  };

  const toggleSelect = (id: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  };

  const toggleSelectAll = () => {
    if (selectedIds.size === redirects.length) {
      setSelectedIds(new Set());
    } else {
      setSelectedIds(new Set(redirects.map((r) => r.id)));
    }
  };

  const handleBulkDelete = async () => {
    setBulkDeleting(true);
    let failed = 0;
    for (const id of selectedIds) {
      const { error } = await docsRedirectService.delete(workspaceId, id);
      if (error) failed++;
    }
    setBulkDeleting(false);
    setBulkDeleteConfirm(false);
    setSelectedIds(new Set());
    loadRedirects();
    if (failed === 0) {
      toast.success(`Deleted ${selectedIds.size} redirect${selectedIds.size === 1 ? '' : 's'}`);
    } else {
      toast.warning(`Deleted ${selectedIds.size - failed}, ${failed} failed`);
    }
  };

  // Don't schedule a page reset on mount or after clearing a pending
  // search. It can otherwise race pagination and a new source filter.
  useEffect(() => {
    if (search === debouncedSearch) return;
    const timer = setTimeout(() => {
      setDebouncedSearch(search);
      setSelectedIds(new Set());
      setPage(1);
    }, 300);
    return () => clearTimeout(timer);
  }, [search, debouncedSearch]);

  const loadRedirects = useCallback(async () => {
    const request = ++latestListRequest.current;
    setLoading(true);
    setLoadError(false);
    try {
      const { data, error } = await docsRedirectService.list(workspaceId, {
        search: debouncedSearch || undefined,
        source: sourceFilter || undefined,
        status: status === 'all' ? undefined : status,
        page,
        per_page: PER_PAGE,
      });
      if (request !== latestListRequest.current) return;
      if (error || !data) throw new Error(error || 'No response');
      setRedirects(data.items ?? []);
      setTotal(data.total);
      setBase(data.base_url || '');
      setCounts({ published: data.published ?? 0, missing: data.missing ?? 0 });
      if (page > 1 && data.items.length === 0) setPage(Math.max(1, Math.ceil(data.total / PER_PAGE)));
    } catch {
      if (request !== latestListRequest.current) return;
      setRedirects([]);
      setTotal(0);
      setSelectedIds(new Set());
      setLoadError(true);
    } finally {
      if (request === latestListRequest.current) setLoading(false);
    }
  }, [workspaceId, debouncedSearch, sourceFilter, page, status]);

  useEffect(() => { loadRedirects(); }, [loadRedirects]);

  const totalPages = Math.max(1, Math.ceil(total / PER_PAGE));

  const openCreate = () => { setEditRedirect(null); setCreateOpen(true); };
  const openEdit = (rule: DocsRedirect) => { setEditRedirect(rule); setCreateOpen(true); };
  const closeEditor = () => { setCreateOpen(false); setEditRedirect(null); };

  const handleSave = async (pair: RedirectPair) => {
    const { error } = editRedirect
      ? await docsRedirectService.update(workspaceId, editRedirect.id, pair)
      : await docsRedirectService.create(workspaceId, pair);
    if (error) throw new Error(error);
    toast.success(editRedirect ? 'Redirect updated.' : 'Redirect created.');
    closeEditor();
    await loadRedirects();
  };

  const handleExport = async () => {
    setExporting(true);
    try {
      const pairs: RedirectPair[] = [];
      for (let cursor = 1; ; cursor++) {
        const { data, error } = await docsRedirectService.list(workspaceId, {
          search: debouncedSearch, source: sourceFilter, status: status === 'all' ? undefined : status, page: cursor, per_page: 100,
        });
        if (error || !data) throw new Error(error || 'Couldn’t load redirects.');
        if (data.total !== total || (!data.items.length && pairs.length < total)) throw new Error('The list changed. Refresh and export again.');
        pairs.push(...data.items.map(rule => ({ source_path: rule.source_path, target_path: formatTarget(rule) })));
        if (pairs.length >= total) break;
      }
      if (new Set(pairs.map(item => item.source_path)).size !== total) throw new Error('The list changed. Refresh and export again.');
      downloadRedirectFile('redirects.csv', redirectCsv(pairs));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Couldn’t export redirects.');
    } finally { setExporting(false); }
  };

  const handleDelete = async (id: string) => {
    setDeletingId(id);
    try {
      const { error } = await docsRedirectService.delete(workspaceId, id);
      if (error) {
        toast.error(error);
      } else {
        toast.success('Redirect deleted.');
        loadRedirects();
      }
    } finally {
      setDeletingId(null);
    }
  };



  const hasFilters = Boolean(sourceFilter || debouncedSearch || status !== 'all');
  const back = (changed = false) => {
    setView('list');
    if (changed) {
      setSelectedIds(new Set());
      void loadRedirects();
    }
  };
  if (view === 'import' && editable) return <RedirectImportPanel workspaceId={workspaceId} base={base} onBack={back} />;
  if (view === 'history') return <RedirectHistory workspaceId={workspaceId} base={base} editable={editable} onBack={back} />;

  return (
    <>
      <div className="space-y-4">
        <div className={`${settingsToolbar} justify-between`}>
          <Tabs value={status} onValueChange={value => { setStatus(value); setPage(1); setSelectedIds(new Set()); }}>
            <TabsList variant="quiet" className="max-w-full overflow-x-auto">
              <TabsTrigger value="all">All {counts.published + counts.missing}</TabsTrigger>
              <TabsTrigger value="published">Published {counts.published}</TabsTrigger>
              <TabsTrigger value="missing">Missing target {counts.missing}</TabsTrigger>
            </TabsList>
          </Tabs>
          <div className="flex flex-wrap items-center gap-1">
            <Button size="sm" variant="ghost" onClick={() => setView('history')}><Clock03Icon className="size-4" />History</Button>
            <Button size="sm" variant="ghost" disabled={!total || exporting || loading} onClick={handleExport}>
              <Download04Icon className="size-4" />{exporting ? 'Exporting…' : 'Export'}
            </Button>
            {editable && <>
              <Button size="sm" variant="outline" onClick={() => setView('import')}><Upload01Icon className="size-4" />Import CSV</Button>
              <Button size="sm" onClick={openCreate}><PlusSignIcon className="size-4" />Add redirect</Button>
            </>}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <QuietSearchInput toolbar placeholder="Search by old path" value={search} onValueChange={setSearch} />
          <QuietDropdown
            label="Source"
            options={sourceOptions}
            selected={[sourceFilter]}
            onSelect={changeSource}
            searchPlaceholder="Find a source"
            contentProps={{ align: 'end' }}
            trigger={
              <Button type="button" size="sm" variant="ghost" aria-label="Filter by source">
                <FilterHorizontalIcon className="size-4" /> Source <ArrowDown01Icon className="size-3.5" />
              </Button>
            }
          />
          {editable && selectedIds.size > 0 && (
            <Button size="sm" variant="destructive" disabled={bulkDeleting} onClick={() => setBulkDeleteConfirm(true)}>
              {bulkDeleting ? (
                <><span className="h-4 w-4 mr-1 animate-spin rounded-full border-2 border-current border-t-transparent" /> Deleting...</>
              ) : (
                <><Delete01Icon className="h-4 w-4 mr-1" /> Delete {selectedIds.size}</>
              )}
            </Button>
          )}
        </div>
        {sourceFilter && (
          <PMFilterBar
            definitions={[sourceDefinition]}
            values={{ source: [sourceFilter] }}
            visibleKeys={new Set(['source'] as const)}
            onToggle={(_, value) => changeSource(value === sourceFilter ? '' : value)}
            onRemove={() => changeSource('')}
            onClearAll={() => changeSource('')}
          />
        )}

        {loading ? <Skeleton className="h-96" /> : loadError ? (
          <div className="flex min-h-48 flex-col items-center justify-center gap-3">
            <p className="text-sm text-muted-foreground" role="alert">Couldn’t load redirects.</p>
            <Button size="sm" variant="outline" onClick={loadRedirects}>Retry</Button>
          </div>
        ) : redirects.length === 0 ? (
          <div className="flex min-h-[320px] flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-border text-center">
            <div className="space-y-1">
              <p className="font-medium">{hasFilters ? 'No matching redirects' : 'No redirects yet'}</p>
              <p className="text-sm text-muted-foreground max-w-md">
                {hasFilters
                  ? 'Try another old path or change the source filter.'
                  : 'Redirects are created automatically when importing from external tools or when article slugs change.'}
              </p>
            </div>
            {hasFilters ? (
              <Button size="sm" variant="outline" onClick={() => { changeSource(''); setSearch(''); setStatus('all'); setPage(1); }}>
                Clear search and filters
              </Button>
            ) : editable && (
              <Button onClick={openCreate}>
                <PlusSignIcon className="h-4 w-4 mr-1" />
                Add redirect
              </Button>
            )}
          </div>
        ) : (
          <div className={settingsPanel}>
            <Table
              aria-label="Redirects"
              scrollColumns={editable ? [38, 286, 304, 118, 116, 105, 84] : [286, 304, 118, 116, 105]}
              stickyColumn={editable ? 1 : 0}
              className="[&_code]:whitespace-normal [&_.truncate]:whitespace-normal [&_.truncate]:[overflow-wrap:anywhere]"
            >
              <TableHeader>
                <TableRow className="bg-muted/40 hover:bg-muted/40">
                  {editable && (
                    <TableHead>
                      <Checkbox
                        aria-label="Select this page"
                        checked={redirects.length > 0 && selectedIds.size === redirects.length}
                        onCheckedChange={toggleSelectAll}
                        className="h-3.5 w-3.5"
                      />
                    </TableHead>
                  )}
                  <TableHead>Old path</TableHead>
                  <TableHead>Destination</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Source</TableHead>
                  <TableHead>Created</TableHead>
                  {editable && <TableHead />}
                </TableRow>
              </TableHeader>
              <TableBody>
                {redirects.map((r) => (
                  <TableRow key={r.id} data-state={selectedIds.has(r.id) ? 'selected' : undefined}>
                    {editable && (
                      <TableCell data-cell="select">
                        <Checkbox
                          aria-label={"Select " + r.source_path}
                          checked={selectedIds.has(r.id)}
                          onCheckedChange={() => toggleSelect(r.id)}
                          className="h-3.5 w-3.5"
                        />
                      </TableCell>
                    )}
                    <TableCell>
                      <RedirectPath base={base} path={normalizeRedirectSourcePathForDisplay(r.source_path)} />
                    </TableCell>
                    <TableCell className="whitespace-normal [overflow-wrap:anywhere]">
                      <RedirectDestination base={base} path={formatTarget(r)} page={r.destination} showPath />
                    </TableCell>
                    <TableCell data-cell="status">
                      {r.status === 'missing'
                        ? <span className="text-xs text-amber-700 dark:text-amber-400">Missing target</span>
                        : r.status === 'published' ? <span className="text-xs text-teal-700 dark:text-teal-400">Published</span> : '—'}
                    </TableCell>
                    <TableCell data-cell="meta" className="text-sm text-muted-foreground">{redirectSourceLabel(r)}</TableCell>
                    <TableCell data-cell="date" className="text-sm text-muted-foreground">
                      {new Date(r.created_at).toLocaleDateString()}
                    </TableCell>
                    {editable && (
                      <TableCell data-cell="actions">
                        <div className="flex items-center gap-0.5">
                          <QuickTooltip label="Edit redirect">
                            <Button
                              size="icon"
                              variant="ghost"
                              className="h-7 w-7"
                              aria-label={"Edit redirect " + r.source_path}
                              onClick={() => openEdit(r)}
                            >
                              <PencilEdit01Icon className="h-3 w-3" />
                            </Button>
                          </QuickTooltip>
                          <QuickTooltip label="Delete redirect">
                            <Button
                              size="icon"
                              variant="ghost"
                              className="h-7 w-7"
                              disabled={deletingId === r.id}
                              aria-label={"Delete redirect " + r.source_path}
                              onClick={() => setDeleteConfirmId(r.id)}
                            >
                              <Delete01Icon className="h-3 w-3" />
                            </Button>
                          </QuickTooltip>
                        </div>
                      </TableCell>
                    )}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}

        {totalPages > 1 && (
          <div className="flex items-center justify-between pt-2">
            <span className="text-sm text-muted-foreground">
              Page {page} of {totalPages}
            </span>
            <div className="flex gap-2">
              <Button size="sm" variant="outline" disabled={page <= 1} onClick={() => { setSelectedIds(new Set()); setPage(p => p - 1); }}>
                Previous
              </Button>
              <Button size="sm" variant="outline" disabled={page >= totalPages} onClick={() => { setSelectedIds(new Set()); setPage(p => p + 1); }}>
                Next
              </Button>
            </div>
          </div>
        )}
      </div>

      {createOpen && (
        <RedirectEditor workspaceId={workspaceId} base={base} redirectId={editRedirect?.id} current={editRedirect?.destination}
          initial={editRedirect ? { source_path: editRedirect.source_path, target_path: formatTarget(editRedirect) } : undefined}
          onClose={closeEditor} onSave={handleSave} />
      )}

      <ConfirmDialog
        open={!!deleteConfirmId}
        onOpenChange={(open) => { if (!open) setDeleteConfirmId(null); }}
        title="Delete redirect"
        description="This redirect may be serving live traffic. Deleting it could cause broken links for visitors. This action cannot be undone."
        confirmLabel="Delete"
        variant="destructive"
        onConfirm={() => {
          if (deleteConfirmId) handleDelete(deleteConfirmId);
          setDeleteConfirmId(null);
        }}
      />

      <ConfirmDialog
        open={bulkDeleteConfirm}
        onOpenChange={(open) => { if (!open && !bulkDeleting) setBulkDeleteConfirm(false); }}
        title={`Delete ${selectedIds.size} redirect${selectedIds.size === 1 ? '' : 's'}?`}
        description={bulkDeleting
          ? `Deleting ${selectedIds.size} redirect${selectedIds.size === 1 ? '' : 's'}…`
          : 'These redirects may be serving live traffic. Deleting them could cause broken links for visitors. This action cannot be undone.'}
        confirmLabel={bulkDeleting ? 'Deleting...' : `Delete ${selectedIds.size}`}
        variant="destructive"
        onConfirm={handleBulkDelete}
      />
    </>
  );
}
