import { useEffect, useState, type FormEvent } from 'react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { FormActions } from '@/components/design-system/form-actions';
import { FormDialogBody, FormDialogContent, FormDropdown, FormField } from '@/components/design-system/overlay-layout';
import { Dialog, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { QuietTextAction, QuietUnderlineInput } from '@/components/design-system/quiet';
import { redirectPageURL } from '@/lib/docsRedirectPaths';
import { ArrowDown01Icon, CheckmarkCircle02Icon } from '@/lib/icons';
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

function DestinationActions({ base, page, url }: { base: string; page: RedirectTarget; url: string | null }) {
  const copy = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      toast.success(value === url ? 'URL copied.' : 'Path copied.');
    } catch {
      toast.error('Couldn’t copy. Select the destination text to copy it.');
    }
  };

  if (!url) return <QuietTextAction type="button" onClick={() => void copy(page.path)}>Copy path</QuietTextAction>;
  return (
    <div className="flex shrink-0 items-center gap-2 pointer-coarse:gap-1">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <QuietTextAction type="button" aria-label="Copy destination" className="h-6 gap-[3px] px-[3px] font-medium pointer-coarse:h-8">
            Copy <ArrowDown01Icon className="size-[13px]" />
          </QuietTextAction>
        </DropdownMenuTrigger>
        <DropdownMenuContent side="top" align="end" className="min-w-36">
          <DropdownMenuItem onSelect={() => void copy(url)}>Copy URL</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => void copy(page.path)}>Copy path</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <RedirectLink base={base} path={page.path} label="destination" />
    </div>
  );
}

function PublishedMark({ page }: { page: RedirectTarget }) {
  return (
    <span className="inline-flex shrink-0 text-quiet-positive">
      <CheckmarkCircle02Icon className="size-3.5" aria-hidden />
      <span className="sr-only">Published {page.kind}</span>
    </span>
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
    value: page.path,
    label: page.title,
    keywords: [page.path, page.public_id, page.locale],
    trailing: (
      <span className="shrink-0 font-mono text-xs text-quiet-text-secondary">
        {page.path.startsWith('/' + page.locale + '/') && page.locale + ' '}{page.public_id}
      </span>
    ),
  }));
  const articleOptions = [...(collection ? [{ value: 'none', label: 'Use the collection' }] : []), ...options(articles)];
  return (
    <>
      <div className="form-pair">
        <FormDropdown id="redirect-space" label="Space" selected={[spaceId]} options={spaces} placeholder="Choose a space" onSelect={id => {
          setPickedSpace(id); setPickedCollection(''); onChange('');
        }} />
        <FormDropdown id="redirect-collection" label="Collection" selected={[collection?.path || 'all']} placeholder="Choose a collection"
          options={[{ value: 'all', label: 'All collections' }, ...options(collections)]}
          onSelect={choice => {
            const next = choice === 'all' ? '' : choice;
            setPickedCollection(next); onChange(next);
          }} />
      </div>
      <FormDropdown id="redirect-article" label="Article" optional={!!collection}
        selected={current?.kind === 'article' ? [current.path] : collection ? ['none'] : []}
        options={articleOptions} disabled={!articleOptions.length}
        placeholder={articles.length ? 'Choose an article' : 'No published articles'}
        onSelect={choice => onChange(choice === 'none' ? collection?.path || '' : choice)} />
    </>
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
  const url = page ? redirectPageURL(base, page.path) : null;
  const showCheck = Boolean(source.trim() && target.trim());
  const resolved = showCheck && !problem && page;
  const alreadyShown = resolved && mode === 'paste' && target.trim() === (url ?? resolved.path);
  const actions = resolved && <DestinationActions base={base} page={resolved} url={url} />;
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
      <FormDialogContent size="wide">
        <DialogHeader>
          <DialogTitle creation={!initial}>{fixing ? 'Choose destination' : redirectId ? 'Edit redirect' : 'Add redirect'}</DialogTitle>
          <DialogDescription className="sr-only">Choose a published article or collection for this old path.</DialogDescription>
        </DialogHeader>
        <form onSubmit={submit}>
          <FormDialogBody>
            <FormField id="source-path" label="Old path">
              <div className="flex min-w-0 items-center gap-1.5">
                <QuietUnderlineInput id="source-path" required autoFocus className="min-w-0 flex-1" placeholder="/old-path"
                  value={source} onChange={event => setSource(event.target.value)} aria-invalid={Boolean(duplicate)} />
                <RedirectLink base={base} path={source.trim()} />
              </div>
              {current && source === initial?.source_path && target.trim() !== current.path && target.trim() !== base + current.path && (
                <div className="flex flex-wrap items-center gap-x-2 text-xs text-quiet-text-secondary">
                  Current destination <RedirectPath base={base} path={current.path} />
                </div>
              )}
              {row?.current_page && !row.before && (
                <p className="text-xs text-amber-700 dark:text-amber-400">This will redirect a live page in {row.current_page.space_name}.</p>
              )}
            </FormField>
            <Tabs value={mode} onValueChange={setMode}>
              <TabsList aria-label="Destination" variant="quiet" className="w-full gap-5 rounded-none border-b border-quiet-divider-strong">
                <TabsTrigger value="pick">Pick a page</TabsTrigger>
                <TabsTrigger value="paste">Paste a path</TabsTrigger>
              </TabsList>
            </Tabs>
            {mode === 'pick' ? (
              failed ? <p role="alert">Couldn’t load pages. Paste the destination path to continue.</p>
                : !pages ? <p className="text-sm text-quiet-text-secondary">Loading pages…</p>
                  : !pages.length ? <p className="text-sm text-quiet-text-secondary">No published pages found.</p>
                    : <PagePicker pages={pages} path={target} onChange={setTarget} />
            ) : (
              <FormField id="redirect-target" label={<>Destination path or URL{alreadyShown && <PublishedMark page={resolved} />}</>}>
                <div className="flex min-w-0 items-center gap-1.5">
                  <QuietUnderlineInput id="redirect-target" className="min-w-0 flex-1" placeholder="/articles/getting-started-1234abcd"
                    value={target} onChange={event => setTarget(event.target.value)} />
                  {alreadyShown ? actions : !resolved && <RedirectLink base={base} path={target.trim()} />}
                </div>
              </FormField>
            )}
            {showCheck && !result && <p role="status" className="text-xs text-quiet-text-secondary">Checking destination…</p>}
            {row?.candidates?.length ? (
              <div>
                <h3 className="text-[13px] font-semibold">Suggested destinations</h3>
              {row?.candidates?.map(candidate => (
                <div className="flex items-center gap-2 border-b py-2" key={candidate.path}>
                  <Button variant="ghost" type="button" disabled={candidate.path === row.source_path}
                    className="h-auto min-w-0 flex-1 justify-start px-1 text-left" onClick={() => setTarget(candidate.path)}>
                    <span className="min-w-0">
                      <span className="block truncate">{candidate.title}<span className="ml-2 text-xs text-quiet-text-secondary">{candidate.space_name}</span></span>
                      <code className="block truncate text-xs font-normal text-muted-foreground">{candidate.path}</code>
                      {candidate.path === row.source_path && <span>Same as old path</span>}
                    </span>
                  </Button>
                  <RedirectLink base={base} path={candidate.path} label={candidate.title} />
                </div>
              ))}
              </div>
            ) : null}
            {resolved && !alreadyShown && (
              <div aria-live="polite" className="min-w-0">
                <div className="-mt-[3px] mb-[3px] flex items-center justify-between gap-2 pointer-coarse:-mt-1.5 pointer-coarse:mb-0">
                  <h3 className="flex items-center gap-1.5 text-[13px] leading-[18px] font-[560]">
                    {url ? 'Destination URL' : 'Destination path'} <PublishedMark page={resolved} />
                  </h3>
                  {actions}
                </div>
                <span className="block cursor-text text-[12.5px] leading-[19px] tracking-[-0.01em] text-balance wrap-anywhere text-quiet-text-secondary select-all">
                  {url ?? resolved.path}
                </span>
              </div>
            )}
            {resolved && row?.redirects_to && (
              <div className="text-xs text-amber-700 dark:text-amber-400">
                This page redirects again to <RedirectPath base={base} path={row.redirects_to} />
              </div>
            )}
          </FormDialogBody>
          <FormActions type="submit" pending={saving} pendingLabel="Saving…" disabled={!ready} onCancel={onClose}
            feedback={problem && <p role="alert" className="text-xs leading-[18px] text-quiet-danger-action">{problem}</p>}>
            {fixing ? 'Use destination' : redirectId ? 'Save changes' : 'Add redirect'}
          </FormActions>
        </form>
      </FormDialogContent>
    </Dialog>
  );
}
