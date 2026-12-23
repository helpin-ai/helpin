import { useEffect, useState, type FormEvent } from 'react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { QuietDropdown } from '@/components/design-system/quiet';
import { ArrowDown01Icon, CheckmarkCircle02Icon, Copy01Icon } from '@/lib/icons';
import { redirectCsv } from '@/lib/docsRedirectCsv';
import { docsRedirectService, type RedirectPair, type RedirectReviewRow, type RedirectTarget } from '@/lib/services/docsRedirectService';
import { RedirectLink, RedirectPath } from './RedirectLinks';

interface Props {
  workspaceId: string;
  base: string;
  initial?: RedirectPair;
  redirectId?: string;
  current?: RedirectTarget;
  onClose: () => void;
  onSave: (pair: RedirectPair) => Promise<void>;
}

function PageField({ label, value, options, onSelect, placeholder }: {
  label: string;
  value: string;
  options: { value: string; label: string; keywords?: string[] }[];
  onSelect: (value: string) => void;
  placeholder: string;
}) {
  const selected = options.find(item => item.value === value);
  return (
    <div className="min-w-0 space-y-1">
      <Label className="text-xs text-muted-foreground">{label}</Label>
      <QuietDropdown label={label} options={options} selected={selected ? [value] : []} onSelect={onSelect}
        searchPlaceholder={'Find ' + label.split(' ')[0].toLowerCase()} searchMode="auto"
        contentProps={{ align: 'start' }}
        trigger={
          <Button type="button" aria-label={label} variant="ghost" disabled={!options.length}
            className="w-full justify-between rounded-none border-b px-1 font-normal">
            <span className="truncate">{selected?.label || placeholder}</span><ArrowDown01Icon className="size-3.5" />
          </Button>
        } />
    </div>
  );
}

function PagePicker({ pages, path, onChange }: { pages: RedirectTarget[]; path: string; onChange: (path: string) => void }) {
  const current = pages.find(page => page.path === path);
  const [pickedSpace, setPickedSpace] = useState('');
  const [pickedCollection, setPickedCollection] = useState('');
  const spaceId = pickedSpace || current?.space_id || pages[0]?.space_id;
  const spaces = [...new Map(pages.map(page => [page.space_id, { label: page.space_name, value: page.space_id }])).values()];
  const inSpace = pages.filter(page => page.space_id === spaceId);
  const collections = inSpace.filter(page => page.kind === 'collection');
  const collection = collections.find(page => page.path === pickedCollection || page.path === current?.path ||
    (current?.kind === 'article' && page.public_id === current.collection_public_id && page.locale === current.locale));
  const articles = inSpace.filter(page => page.kind === 'article' &&
    (!collection || (page.collection_public_id === collection.public_id && page.locale === collection.locale)));
  const options = (items: RedirectTarget[]) => items.map(page => ({
    value: page.path, label: page.title + ' · ' + page.public_id + (page.path.startsWith('/' + page.locale + '/') ? ' · ' + page.locale : ''),
    keywords: [page.path],
  }));
  return (
    <div className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-[2fr_3fr]">
        <PageField label="Space" value={spaceId} options={spaces} placeholder="Choose a space" onSelect={id => {
          setPickedSpace(id); setPickedCollection(''); onChange('');
        }} />
        <PageField label="Collection" value={collection?.path || ''} placeholder="Choose a collection"
          options={[{ value: 'all', label: 'All collections' }, ...options(collections)]}
          onSelect={choice => {
            const next = choice === 'all' ? '' : choice;
            setPickedCollection(next); onChange(next);
          }} />
      </div>
      <PageField label="Article · Optional" value={current?.kind === 'article' ? current.path : ''}
        options={[...(collection ? [{ value: 'none', label: 'Use the collection' }] : []), ...options(articles)]}
        placeholder={articles.length ? 'Choose an article' : 'No published articles'}
        onSelect={choice => onChange(choice === 'none' ? collection?.path || '' : choice)} />
    </div>
  );
}

export function RedirectEditor({ workspaceId, base, initial, redirectId, current, onClose, onSave }: Props) {
  const fixing = !!initial && !redirectId;
  const [source, setSource] = useState(initial?.source_path || '');
  const [target, setTarget] = useState(initial?.target_path || '');
  const [mode, setMode] = useState(initial && !current ? 'paste' : 'pick');
  const [pages, setPages] = useState<RedirectTarget[]>();
  const [failed, setFailed] = useState(false);
  const [saving, setSaving] = useState(false);
  const [preview, setPreview] = useState<{ csv: string; row?: RedirectReviewRow; error?: string }>();
  const csv = redirectCsv([{ source_path: source.trim(), target_path: target.trim() }]);
  const result = preview?.csv === csv ? preview : undefined;
  const row = result?.row;
  const page = row?.destination;
  const duplicate = !fixing && row?.before && row.before.id !== redirectId;
  const problem = result?.error || (duplicate ? 'A redirect already exists for this old path.' : row?.problem);
  const ready = !!page && !problem && !saving;
  useEffect(() => {
    let active = true;
    docsRedirectService.targets(workspaceId).then(({ data, error }) => {
      if (!active) return;
      if (error || !data) setFailed(true);
      else setPages(data);
    }).catch(() => { if (active) setFailed(true); });
    return () => { active = false; };
  }, [workspaceId]);

  useEffect(() => {
    if (!source.trim() || !target.trim()) return;
    let active = true;
    const timer = setTimeout(async () => {
      try {
        const { data, error } = await docsRedirectService.preview(workspaceId, csv);
        if (active) setPreview({ csv, row: data?.rows[0], error: error || undefined });
      } catch {
        if (active) setPreview({ csv, error: 'Couldn’t check this destination.' });
      }
    }, 250);
    return () => { active = false; clearTimeout(timer); };
  }, [workspaceId, csv, source, target]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!ready || !row || !page) return;
    setSaving(true);
    try {
      await onSave({ source_path: row.source_path, target_path: page.path });
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Couldn’t save this redirect.');
    } finally { setSaving(false); }
  };
  return (
    <Dialog open onOpenChange={open => { if (!open && !saving) onClose(); }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <form onSubmit={submit}>
          <DialogHeader>
            <DialogTitle creation={!initial}>{fixing ? 'Choose destination' : redirectId ? 'Edit redirect' : 'Add redirect'}</DialogTitle>
            <DialogDescription className="sr-only">Choose a published article or collection for this old path.</DialogDescription>
          </DialogHeader>
          <div data-form-body="inline" className="space-y-4 pb-4">
            <div className="space-y-1.5">
              <Label htmlFor="source-path">Old path</Label>
              <div className="flex items-center gap-1">
                <Input id="source-path" required className="min-w-0 font-mono text-xs" placeholder="/old-path"
                  value={source} onChange={event => setSource(event.target.value)} />
                <RedirectLink base={base} path={source.trim()} />
              </div>
              {current && source === initial?.source_path && (
                <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
                  Currently in {current.space_name}<RedirectPath base={base} path={current.path} />
                </div>
              )}
              {row?.current_page && !row.before && (
                <p className="text-xs text-amber-700 dark:text-amber-400">This will redirect a live page in {row.current_page.space_name}.</p>
              )}
            </div>
            <Tabs value={mode} onValueChange={setMode}>
              <TabsList variant="quiet"><TabsTrigger value="pick">Pick a page</TabsTrigger><TabsTrigger value="paste">Paste a path</TabsTrigger></TabsList>
            </Tabs>
            {mode === 'pick' ? (
              failed ? <p role="alert">Couldn’t load pages. Paste the destination path to continue.</p>
                : !pages ? <p className="text-sm text-muted-foreground">Loading pages…</p>
                  : !pages.length ? <p className="text-sm text-muted-foreground">No published pages found.</p>
                    : <PagePicker pages={pages} path={target} onChange={setTarget} />
            ) : (
              <div className="space-y-2">
                <Label htmlFor="redirect-target">Destination path or URL</Label>
                <div className="flex items-center gap-1">
                  <Input id="redirect-target" className="min-w-0 font-mono text-xs" placeholder="/articles/getting-started-1234abcd"
                    value={target} onChange={event => setTarget(event.target.value)} />
                  <RedirectLink base={base} path={target.trim()} />
                </div>
              </div>
            )}
            <div aria-live="polite" className="space-y-1 text-sm">
              {problem && <p className="text-amber-700 dark:text-amber-400">{problem}</p>}
              {row?.candidates?.map(candidate => (
                <div className="flex items-center gap-2 border-b py-2" key={candidate.path}>
                  <Button variant="ghost" type="button" disabled={candidate.path === row.source_path}
                    className="h-auto min-w-0 flex-1 justify-start px-1 text-left" onClick={() => setTarget(candidate.path)}>
                    <span className="min-w-0">
                      <span className="block truncate">{candidate.title} · {candidate.space_name}</span>
                      <code className="block truncate text-xs font-normal text-muted-foreground">{candidate.path}</code>
                      {candidate.path === row.source_path && <span>Same as old path</span>}
                    </span>
                  </Button>
                  <RedirectLink base={base} path={candidate.path} label={candidate.title} />
                </div>
              ))}
              {row && page && !problem && (
                <div className="flex items-start gap-2 pt-1">
                  <CheckmarkCircle02Icon className="mt-0.5 size-4 shrink-0 text-teal-700 dark:text-teal-400" />
                  <div className="min-w-0 flex-1">
                    <span className="text-teal-700 dark:text-teal-400">Published {page.kind}</span>
                    <span className="ml-2 text-xs text-muted-foreground">301 · {row.redirects_to ? 'Redirect chain' : 'One hop'} · {page.space_name}</span>
                    <RedirectPath base={base} path={page.path} />
                    {row.redirects_to && (
                      <div className="text-xs text-amber-700 dark:text-amber-400">
                        This page redirects again to <RedirectPath base={base} path={row.redirects_to} />
                      </div>
                    )}
                  </div>
                  <Button variant="ghost" size="icon" type="button" aria-label="Copy destination path"
                    onClick={() => navigator.clipboard.writeText(page.path).then(() => toast.success('Path copied.'), () => toast.error('Couldn’t copy path.'))}>
                    <Copy01Icon className="size-4" />
                  </Button>
                </div>
              )}
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="ghost" disabled={saving} onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={!ready}>{saving ? 'Saving…' : fixing ? 'Use destination' : redirectId ? 'Save changes' : 'Add redirect'}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
