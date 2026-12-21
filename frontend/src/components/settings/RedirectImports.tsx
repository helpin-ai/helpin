import { useEffect, useState } from 'react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ConfirmDialog } from '@/components/pm/ConfirmDialog';
import { ArrowLeft01Icon, Download04Icon, PencilEdit01Icon, Upload01Icon } from '@/lib/icons';
import { downloadRedirectFile, redirectCsv } from '@/lib/docsRedirectCsv';
import { redirectSourceLabel } from '@/lib/docsRedirectSources';
import { formatRedirectTargetPath } from '@/lib/docsRedirectPaths';
import {
  docsRedirectService, type DocsRedirect, type RedirectBackup, type RedirectImport, type RedirectPair,
  type RedirectPreview, type RedirectReviewRow,
} from '@/lib/services/docsRedirectService';
import { RedirectDestination, RedirectPath } from './RedirectLinks';
import tableStyles from './RedirectTables.module.css';
import { RedirectEditor } from './RedirectEditor';

interface PanelProps {
  workspaceId: string;
  base: string;
  onBack: (changed?: boolean) => void;
}

const canApply = (row: RedirectReviewRow) => row.action === 'update' || row.action === 'create';
const target = (rule: DocsRedirect) => rule.target_path || formatRedirectTargetPath(rule.target_collection_slug, rule.target_article_slug);
const sample = 'source_path,target_path\r\n/old-article,/articles/getting-started-1234abcd\r\n/old-category,/c/guides-5678efab\r\n';

export function RedirectImportPanel({ workspaceId, base, onBack }: PanelProps) {
  const [review, setReview] = useState<(RedirectPreview & { csv: string; filename: string })>();
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [tab, setTab] = useState('all');
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const [editing, setEditing] = useState<RedirectReviewRow>();
  const [confirm, setConfirm] = useState(false);
  const [limit, setLimit] = useState(50);
  const rows = review?.rows ?? [];
  const ready = rows.filter(canApply);
  const blocked = rows.filter(row => row.problem);
  const visible = tab === 'ready' ? ready : tab === 'blocked' ? blocked : rows;
  const chosen = ready.filter(row => selected.has(row.row));
  const updates = chosen.filter(row => row.action === 'update').length;
  const live = chosen.filter(row => row.current_page && !row.before).length;

  const preview = async (csv: string, filename: string, editedRow?: number) => {
    const { data, error } = await docsRedirectService.preview(workspaceId, csv);
    if (!data || error) throw new Error(error || 'Couldn’t preview this CSV.');
    setReview({ ...data, csv, filename });
    setSelected(new Set(data.rows.filter(row => canApply(row) &&
      (!editedRow || row.row === editedRow || selected.has(row.row))).map(row => row.row)));
    setFailure('');
    setTab('all');
  };

  const readFile = async (file: File) => {
    setBusy(true);
    setFailure('');
    try {
      if (file.size > 1024 * 1024) throw new Error('Choose a CSV of up to 1 MiB.');
      const csv = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
      await preview(csv, file.name);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : 'Couldn’t read this file.');
    } finally { setBusy(false); }
  };

  const fixRow = async (pair: RedirectPair) => {
    if (!review || !editing) return;
    await preview(redirectCsv(rows.map(row => row.row === editing.row ? pair : row)), review.filename, editing.row);
    setEditing(undefined);
  };

  const apply = async () => {
    if (!review || !chosen.length || busy) return;
    setBusy(true);
    try {
      const { error } = await docsRedirectService.apply(workspaceId, review.csv, review.filename, review.token, chosen.map(row => row.row));
      if (error) throw new Error(error);
      toast.success('Redirects applied. Backup saved in History.');
      onBack(true);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : 'Couldn’t apply redirects.');
    } finally { setBusy(false); }
  };

  return (
    <div className="space-y-5">
      <Button size="sm" variant="ghost" disabled={busy} onClick={() => onBack()}><ArrowLeft01Icon className="size-4" />Redirects</Button>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <h3 className="text-xl font-semibold">{review ? 'Review redirects' : 'Import redirects'}</h3>
          <p className="text-sm text-muted-foreground">{review
            ? 'Select changes to apply' + (base ? ' to ' + base.replace(/^https:\/\//, '') : '') + '. Blocked rows will be skipped.'
            : 'Use a UTF-8 CSV with source_path and target_path columns. Up to 2,000 rows and 1 MiB.'}</p>
        </div>
        <Button size="sm" variant="outline" onClick={() => downloadRedirectFile('sample-redirects.csv', sample)}>
          <Download04Icon className="size-4" />Download sample CSV
        </Button>
      </div>
      {failure && <div role="alert" className="flex flex-wrap items-center gap-2 text-sm text-destructive">
        {failure}
        {review && <Button variant="outline" size="sm" disabled={busy} onClick={async () => {
          setBusy(true);
          try { await preview(review.csv, review.filename, -1); }
          catch { setFailure('Couldn’t refresh the preview. Try again.'); }
          finally { setBusy(false); }
        }}>Refresh preview</Button>}
      </div>}
      {!review ? (
        <label className="flex min-h-52 cursor-pointer flex-col items-center justify-center gap-3 rounded-lg border border-dashed p-6 text-center hover:bg-muted/30 focus-within:ring-2">
          <Upload01Icon className="size-6 text-muted-foreground" />
          <span className="text-sm font-medium">{busy ? 'Checking redirects…' : 'Choose CSV file'}</span>
          <span className="text-xs text-muted-foreground">Review changes before anything is saved.</span>
          <input type="file" className="sr-only" accept=".csv,text/csv" disabled={busy} onChange={event => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (file) void readFile(file);
          }} />
        </label>
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Tabs value={tab} onValueChange={value => { setTab(value); setLimit(50); }}>
              <TabsList variant="quiet">
                <TabsTrigger value="all">All rows {rows.length}</TabsTrigger>
                <TabsTrigger value="ready">Ready {ready.length}</TabsTrigger>
                <TabsTrigger value="blocked">Blocked {blocked.length}</TabsTrigger>
              </TabsList>
            </Tabs>
            <span className="max-w-60 truncate text-xs text-muted-foreground">{review.filename}</span>
          </div>
          <div className={tableStyles.panel + " overflow-hidden rounded-lg border"}>
            <Table className="min-w-[790px] table-fixed">
              <TableHeader>
                <TableRow className="bg-muted/40">
                  <TableHead className="w-10">
                    <Checkbox aria-label="Select all ready rows" disabled={!ready.length || busy}
                      checked={!!ready.length && chosen.length === ready.length}
                      onCheckedChange={checked => setSelected(new Set(checked ? ready.map(row => row.row) : []))} />
                  </TableHead>
                  <TableHead className="w-24">Action</TableHead><TableHead>Old path</TableHead>
                  <TableHead>Proposed destination</TableHead><TableHead className="w-44">Check</TableHead><TableHead className="w-14" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {visible.slice(0, limit).map(row => (
                  <TableRow key={row.row}>
                    <TableCell data-cell="select">
                      <Checkbox aria-label={'Select row ' + row.row} checked={selected.has(row.row)} disabled={!canApply(row) || busy}
                        onCheckedChange={checked => {
                          const next = new Set(selected);
                          if (checked) next.add(row.row); else next.delete(row.row);
                          setSelected(next);
                        }} />
                    </TableCell>
                    <TableCell>{row.action === 'unchanged' ? 'Unchanged' : row.before ? 'Update' : 'Create'}</TableCell>
                    <TableCell>
                      <RedirectPath base={base} path={row.source_path || 'Missing path'} />
                      <span className="text-xs text-muted-foreground">
                        {row.before ? redirectSourceLabel(row.before) : row.current_page ? 'Live page · ' + row.current_page.space_name : ''}
                      </span>
                    </TableCell>
                    <TableCell>
                      <RedirectDestination base={base} path={row.target_path || 'Choose a page'} page={row.destination} />
                      {row.redirects_to && <div className="text-xs text-amber-700 dark:text-amber-400">
                        Redirects again to <RedirectPath base={base} path={row.redirects_to} />
                      </div>}
                    </TableCell>
                    <TableCell data-cell="status" className="whitespace-normal text-xs">
                      {row.problem ? <span className="text-amber-700 dark:text-amber-400">{row.problem}</span>
                        : canApply(row) ? <span className="text-teal-700 dark:text-teal-400">Ready</span> : 'No change'}
                    </TableCell>
                    <TableCell data-cell="actions">
                      <Button disabled={busy} size="sm" variant="ghost" aria-label={'Edit row ' + row.row} onClick={() => setEditing(row)}>
                        {row.problem ? 'Fix' : <PencilEdit01Icon className="size-3.5" />}
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
                {!visible.length && <TableRow><TableCell colSpan={6} className="text-center text-muted-foreground">No matching rows</TableCell></TableRow>}
              </TableBody>
            </Table>
          </div>
          {limit < visible.length && <Button size="sm" variant="outline" onClick={() => setLimit(limit + 50)}>Show more</Button>}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="space-y-1">
              <p className="text-sm font-medium">{chosen.length} selected · {updates} {updates === 1 ? 'update' : 'updates'} · {chosen.length - updates} new</p>
              <p className="text-xs text-muted-foreground">A backup will be saved before applying changes.</p>
            </div>
            <div className="flex gap-2">
              <Button variant="ghost" disabled={busy} onClick={() => onBack()}>Cancel</Button>
              <Button disabled={!chosen.length || busy || !!failure} onClick={() => setConfirm(true)}>
                {busy ? 'Applying…' : 'Apply ' + chosen.length + (chosen.length === 1 ? ' redirect' : ' redirects')}
              </Button>
            </div>
          </div>
          <ConfirmDialog open={confirm} onOpenChange={setConfirm} title="Apply redirects?" variant="default" confirmLabel="Apply changes"
            description={'This will create ' + (chosen.length - updates) + ' and update ' + updates + ' redirects.' +
              (live ? ' ' + live + (live === 1 ? ' live page will redirect.' : ' live pages will redirect.') : '') + ' A backup will be available in History.'}
            onConfirm={apply} />
          {editing && <RedirectEditor workspaceId={workspaceId} base={base} initial={editing} current={editing.before?.destination}
            onSave={fixRow} onClose={() => setEditing(undefined)} />}
        </>
      )}
    </div>
  );
}

export function RedirectHistory({ workspaceId, base, editable, onBack }: PanelProps & { editable: boolean }) {
  const [history, setHistory] = useState<RedirectImport[]>();
  const [backup, setBackup] = useState<RedirectBackup>();
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const [limit, setLimit] = useState(50);
  const conflicts = backup?.changes.some(change => change.conflict);
  useEffect(() => {
    let active = true;
    docsRedirectService.history(workspaceId).then(({ data, error }) => {
      if (!active) return;
      if (data) setHistory(data); else setFailure(error || 'Couldn’t load import history.');
    }).catch(() => { if (active) setFailure('Couldn’t load import history.'); });
    return () => { active = false; };
  }, [workspaceId]);

  const open = async (id: string) => {
    setBusy(true);
    setFailure('');
    setLimit(50);
    try {
      const { data, error } = await docsRedirectService.backup(workspaceId, id);
      if (!data || error) throw new Error(error || 'Couldn’t load backup.');
      setBackup(data);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : 'Couldn’t load backup.');
    } finally { setBusy(false); }
  };

  const restore = async () => {
    if (!backup || busy || conflicts || backup.restored_at || !editable) return;
    setBusy(true);
    try {
      const { error } = await docsRedirectService.restore(workspaceId, backup.id);
      if (error) throw new Error(error);
      toast.success('Redirects restored.');
      onBack(true);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : 'Couldn’t restore redirects.');
    } finally { setBusy(false); }
  };

  return (
    <div className="space-y-5">
      <Button variant="ghost" size="sm" disabled={busy} onClick={() => {
        if (backup) { setBackup(undefined); setFailure(''); } else onBack();
      }}><ArrowLeft01Icon className="size-4" />{backup ? 'History' : 'Redirects'}</Button>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-xl font-semibold">{backup ? backup.restored_at ? 'Restored import' : 'Review restore' : 'Import history'}</h3>
          {backup && <p className="mt-1 break-all text-sm text-muted-foreground">{backup.filename} · {new Date(backup.created_at).toLocaleString()}</p>}
        </div>
        {backup && <Button size="sm" variant="outline" onClick={() => downloadRedirectFile('redirect-backup-' + backup.id + '.json', JSON.stringify(backup, null, 2), 'application/json')}>
          <Download04Icon className="size-4" />Download backup
        </Button>}
      </div>
      {failure && <p role="alert" className="text-sm text-destructive">{failure}</p>}
      {!backup ? (
        <div className="divide-y rounded-lg border">
          {!history && !failure && <p className="p-4 text-sm text-muted-foreground">Loading history…</p>}
          {history?.length === 0 && <p className="p-6 text-sm text-muted-foreground">No redirect imports yet.</p>}
          {history?.map(item => (
            <div key={item.id} className="flex flex-wrap items-center justify-between gap-3 p-4">
              <div className="min-w-0">
                <p className="truncate text-sm font-medium">{item.filename}</p>
                <p className="text-xs text-muted-foreground">{new Date(item.created_at).toLocaleString()} · {item.created} new · {item.updated} updated{item.restored_at && ' · Restored'}</p>
              </div>
              <Button size="sm" variant="outline" disabled={busy} onClick={() => open(item.id)}>View backup</Button>
            </div>
          ))}
        </div>
      ) : (
        <>
          {conflicts && <p role="alert" className="text-sm text-amber-700 dark:text-amber-400">A redirect changed after import. Restore is blocked to protect later edits.</p>}
          <div className={tableStyles.panel + " overflow-hidden rounded-lg border"}>
            <Table className="min-w-[740px] table-fixed">
              <TableHeader><TableRow className="bg-muted/40">
                <TableHead>Old path</TableHead><TableHead>After import</TableHead><TableHead>After restore</TableHead><TableHead className="w-28">Action</TableHead>
              </TableRow></TableHeader>
              <TableBody>
                {backup.changes.slice(0, limit).map(({ before, after, conflict }) => (
                  <TableRow key={after.id}>
                    <TableCell data-caption="Old path"><RedirectPath base={base} path={after.source_path} /></TableCell>
                    <TableCell data-caption="After import"><RedirectPath base={base} path={target(after)} /></TableCell>
                    <TableCell data-caption="After restore">{before ? <RedirectPath base={base} path={target(before)} /> : 'No redirect'}</TableCell>
                    <TableCell className={conflict ? 'text-amber-700 dark:text-amber-400' : ''}>{conflict ? 'Changed' : before ? 'Restore' : 'Remove'}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
          {limit < backup.changes.length && <Button size="sm" variant="outline" onClick={() => setLimit(limit + 50)}>Show more</Button>}
          {editable && !backup.restored_at && <div className="flex justify-end gap-2">
            <Button variant="ghost" disabled={busy} onClick={() => { setBackup(undefined); setFailure(''); }}>Cancel</Button>
            <Button disabled={busy || conflicts || !!failure} onClick={() => setConfirm(true)}>Restore backup</Button>
          </div>}
          <ConfirmDialog open={confirm} onOpenChange={setConfirm} title="Restore this backup?" confirmLabel="Restore"
            description={'Restore ' + backup.updated + ' previous destinations and remove ' + backup.created + ' new redirects from this import?'}
            onConfirm={restore} />
        </>
      )}
    </div>
  );
}
