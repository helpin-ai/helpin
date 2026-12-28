import { TeamLabel } from '@/components/workspace/TeamLabel';
import { useCallback, useDeferredValue, useMemo, useState } from 'react';
import { createColumnHelper } from '@tanstack/react-table';
import { MoreHorizontalIcon, PencilEdit01Icon, PlusSignIcon, Tag01Icon, Delete01Icon } from '@/lib/icons';
import { ConfirmDialog } from '@/components/pm/ConfirmDialog';
import { useTitle } from '@/hooks/useTitle';
import { Card, CardContent } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { QuietSearchInput } from '@/components/design-system/quiet';
import { Checkbox } from '@/components/ui/checkbox';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/design-system/quiet-dropdown-select';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { PMDataTable } from '@/components/pm/PMDataTable';
import { TABLE_NAME_TEXT } from '@/lib/tableStyles';
import { StatCell } from '@/components/pm/LabelsSettings';
import { LabelDialog } from '@/components/pm/LabelDialog';
import { useDeleteLabel, useLabelsWithStats } from '@/hooks/queries/useLabels';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import type { LabelWithStats } from '@/lib/pmTypes';
import { useAccessibleTeams } from '@/hooks/useAccessibleTeams';

// ── Column helper ───────────────────────────────────────────────────

const columnHelper = createColumnHelper<LabelWithStats>();

// ── Main page ───────────────────────────────────────────────────────

export function LabelsPage() {
  useTitle('Labels');
  const workspace = useWorkspaceStore((state) => state.currentWorkspace);
  const { teams } = useAccessibleTeams(workspace?.id ?? '');

  // Filter state
  const [search, setSearch] = useState('');
  const deferredSearch = useDeferredValue(search);
  const [onlyArchived, setOnlyArchived] = useState(false);
  const [scopeFilter, setScopeFilter] = useState<string>('__all__');

  // Dialog state
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editingLabel, setEditingLabel] = useState<LabelWithStats | null>(null);
  const [deleteLabelConfirm, setDeleteLabelConfirm] = useState<LabelWithStats | null>(null);

  const workspaceId = workspace?.id ?? '';
  const { data: labels, isLoading: loading, error: loadError } = useLabelsWithStats(workspaceId, {
    teamId: scopeFilter === '__all__' || scopeFilter === '__shared__' ? undefined : scopeFilter,
    includeShared: scopeFilter !== '__shared__',
    archived: onlyArchived,
  });
  const remove = useDeleteLabel(workspaceId);
  const error = loadError || remove.error;

  // Filtered data
  const filteredLabels = useMemo(() => {
    let result = labels ?? [];

    if (deferredSearch.trim()) {
      const q = deferredSearch.trim().toLowerCase();
      result = result.filter((entry) => entry.label.name.toLowerCase().includes(q));
    }

    return result;
  }, [deferredSearch, labels]);

  // Create / edit handlers
  const handleCreate = () => {
    setEditingLabel(null);
    setDialogOpen(true);
  };

  const handleEdit = useCallback((entry: LabelWithStats) => {
    setEditingLabel(entry);
    setDialogOpen(true);
  }, []);

  const columns = useMemo(
    () => [
      columnHelper.display({
        id: 'name',
        header: 'Name',
        size: 340,
        cell: (info) => {
          const entry = info.row.original;
          return (
            <div className="flex items-center gap-2.5 min-w-0">
              <span
                className="size-2.5 rounded-full shrink-0"
                style={{ backgroundColor: entry.label.color || '#64748b' }}
              />
              <div className="min-w-0">
                <div title={entry.label.name} className={`[overflow-wrap:anywhere] font-medium leading-[18px] ${TABLE_NAME_TEXT}`}>{entry.label.name}</div>
                <div className="text-xs text-muted-foreground">
                  {entry.label.team_id ? 'Team' : 'Shared'}
                </div>
              </div>
            </div>
          );
        },
      }),
      columnHelper.display({
        id: 'tasks',
        header: 'Tasks',
        size: 194,
        cell: (info) => {
          const { stats } = info.row.original;
          return <StatCell done={stats.done_task_count} total={stats.task_count} entity="Tasks" />;
        },
      }),
      columnHelper.display({
        id: 'epics',
        header: 'Epics',
        size: 194,
        cell: (info) => {
          const { stats } = info.row.original;
          return <StatCell done={stats.done_epic_count} total={stats.epic_count} entity="Epics" />;
        },
      }),
      columnHelper.display({
        id: 'actions',
        header: '',
        size: 50,
        cell: (info) => {
          const entry = info.row.original;
          return (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Actions for ${entry.label.name}`}
                  className="text-muted-foreground hover:text-foreground"
                  onClick={(e) => e.stopPropagation()}
                >
                  <MoreHorizontalIcon className="h-4 w-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" onClick={(e) => e.stopPropagation()}>
                <DropdownMenuItem onClick={() => handleEdit(entry)}>
                  <PencilEdit01Icon className="h-4 w-4" />
                  Edit
                </DropdownMenuItem>
                <DropdownMenuItem
                  className="text-destructive focus:text-destructive"
                  onClick={() => setDeleteLabelConfirm(entry)}
                >
                  <Delete01Icon className="h-4 w-4" />
                  Delete
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          );
        },
      }),
    ],
    [handleEdit],
  );

  if (!workspace) {
    return <p className="text-sm text-muted-foreground">Workspace not found.</p>;
  }

  return (
    <div className="space-y-4">
      <header className="grid grid-cols-[1fr_auto] items-center gap-x-3 gap-y-1">
        <h2 className="pl-10 text-xl font-semibold md:pl-0">Labels</h2>
        <p className="col-span-2 row-start-2 text-xs text-muted-foreground md:col-span-1 md:text-sm">
          Organize and track work across tasks and epics with labels.
        </p>
        <Button className="col-start-2 row-start-1 md:row-span-2" size="sm" onClick={handleCreate}>
          <PlusSignIcon className="mr-1.5 h-4 w-4" />
          Create Label
        </Button>
      </header>

      {/* Filter bar */}
      <div className="flex flex-wrap items-center gap-2">
        <QuietSearchInput toolbar placeholder="Search labels" value={search} onValueChange={setSearch} />
        <div className="flex max-w-full items-center gap-2 max-sm:w-full">
          <Select value={scopeFilter} onValueChange={setScopeFilter}>
            <SelectTrigger className="h-8 w-[220px] min-w-0 text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">All labels</SelectItem>
              <SelectItem value="__shared__">For everyone</SelectItem>
              {teams.map((team) => (
                <SelectItem key={team.id} value={team.id}>
                  <TeamLabel team={team} /> labels
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Checkbox
            id="only-archived"
            checked={onlyArchived}
            onCheckedChange={(checked) => setOnlyArchived(checked === true)}
          />
          <label htmlFor="only-archived" className="shrink-0 text-sm text-muted-foreground cursor-pointer select-none">
            Only Archived
          </label>
        </div>
      </div>

      {error ? (
        <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm text-destructive">
          {error.message}
        </div>
      ) : null}

      {loading ? (
        <p className="text-sm text-muted-foreground">Loading labels...</p>
      ) : filteredLabels.length === 0 ? (
        <Card>
          <CardContent className="flex flex-col items-center gap-3 py-12 text-center">
            <Tag01Icon className="h-10 w-10 text-muted-foreground/40" />
            <div>
              <p className="text-sm font-medium text-muted-foreground">No labels found</p>
              <p className="text-xs text-muted-foreground/70">
                {search || onlyArchived
                  ? 'Try adjusting your filters.'
                  : 'Create your first label to get started.'}
              </p>
            </div>
            {!search && !onlyArchived && (
              <Button size="sm" variant="outline" onClick={handleCreate}>
                <PlusSignIcon className="mr-1.5 h-4 w-4" />
                Create Label
              </Button>
            )}
          </CardContent>
        </Card>
      ) : (
        <PMDataTable
          label="Labels table"
          getRowId={(entry) => entry.label.id}
          containerClassName="label-table max-h-[calc(100dvh-208px)] overflow-auto md:max-h-[calc(100dvh-163px)]"
          data={filteredLabels}
          columns={columns}
        />
      )}

      {/* Create / Edit dialog */}
      <LabelDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        label={editingLabel?.label}
        teams={teams}
        workspaceId={workspaceId}
      />

      <ConfirmDialog
        open={deleteLabelConfirm !== null}
        onOpenChange={(open) => { if (!open) setDeleteLabelConfirm(null); }}
        title="Delete label"
        description={`This will permanently delete "${deleteLabelConfirm?.label.name ?? ''}". It will be removed from all tasks. This action cannot be undone.`}
        confirmLabel="Delete"
        variant="destructive"
        onConfirm={() => { if (deleteLabelConfirm) remove.mutate(deleteLabelConfirm.label.id); setDeleteLabelConfirm(null); }}
      />
    </div>
  );
}
