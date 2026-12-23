import { billingEnabled } from '@edition/config';
import { SettingsSaveBar } from './SettingsSaveBar';
import { useEffect, useMemo, useState } from 'react';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { workspacesService } from '@/lib/services/workspacesService';
import { findWorkspaceWebsiteContentSource, buildWorkspaceWebsiteContentSourcePayload } from '@/lib/workspaceWebsiteSource';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Favicon } from '@/components/ui/favicon';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { QuietUnderlineInput } from '@/components/design-system/quiet';
import { SettingsGroup } from './SettingsSection';
import { SettingsImage } from './SettingsBranding';
import { SettingsRow, SettingsSwitch } from './SettingsFields';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { cn } from '@/lib/utils';
import { Building03Icon, Clock01Icon, Link01Icon, Loading01Icon, Delete01Icon } from '@/lib/icons';
import { TimezoneSelector } from './TimezoneSelector';
import { useNavigate } from '@tanstack/react-router';
import { useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { useCreateSupportContentSource, useSupportContentSources } from '@/hooks/queries/useSupport';
import { LINEAR_CARD_CLASS } from './settingsConstants';

interface GeneralTabProps {
  workspaceId: string;
  editable: boolean;
  /** Only the workspace owner can delete it; the server enforces the same rule. */
  canDeleteWorkspace: boolean;
}

export function GeneralTab(props: GeneralTabProps) {
  return <GeneralSettings key={props.workspaceId} {...props} />;
}

function GeneralSettings({ workspaceId, editable, canDeleteWorkspace }: GeneralTabProps) {
  const workspace = useWorkspaceStore((s) => s.currentWorkspace);
  const { data: contentSources = [] } = useSupportContentSources(workspaceId);
  const createWebsiteSource = useCreateSupportContentSource(workspaceId);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  // Logo uploads save immediately. Keep the other fields editable across those store updates.
  const saved = {
    name: workspace?.name ?? '',
    websiteUrl: workspace?.website_url ?? '',
    workspaceKeyInput: workspace?.workspace_key ?? '',
    timezone: workspace?.timezone ?? 'UTC',
    linkPreviewsEnabled: workspace?.link_previews_enabled ?? true,
  };
  const [draft, setDraft] = useState<Partial<typeof saved>>({});
  const { name, websiteUrl, workspaceKeyInput, timezone, linkPreviewsEnabled } = { ...saved, ...draft };
  const dirty = Object.entries(draft).some(([field, value]) => value !== saved[field as keyof typeof saved]);
  const setWorkspaceKeyInput = (value: string) => setDraft(prev => ({ ...prev, workspaceKeyInput: value }));
  const [uploadingLogo, setUploadingLogo] = useState(false);
  const [saving, setSaving] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleteConfirmText, setDeleteConfirmText] = useState('');
  const [deleting, setDeleting] = useState(false);
  const [keyChangeOpen, setKeyChangeOpen] = useState(false);
  const [pendingKey, setPendingKey] = useState('');
  const [keyHistory, setKeyHistory] = useState<{ old_key: string; new_key: string; changed_at: string }[]>([]);

  useEffect(() => {
    if (!workspaceId) return;
    workspacesService.getKeyHistory(workspaceId).then((res) => {
      if (res.data) {
        setKeyHistory(res.data.map((h) => ({ old_key: h.old_key, new_key: h.new_key, changed_at: h.changed_at })));
      }
    });
  }, [workspaceId, workspace?.updated_at]);

  const savedWebsiteUrl = workspace?.website_url;
  const websiteContentSource = useMemo(
    () => findWorkspaceWebsiteContentSource(savedWebsiteUrl, contentSources),
    [savedWebsiteUrl, contentSources],
  );

  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(id);
  }, []);
  const currentTime = new Intl.DateTimeFormat('en-US', {
    timeZone: timezone,
    month: 'short', day: 'numeric',
    hour: 'numeric', minute: '2-digit',
    hour12: true,
  }).format(now);

  const handleLogoUpload = async (file: File) => {
    if (!file.type.startsWith('image/')) {
      toast.error('Please select an image file');
      return;
    }
    if (file.size > 2 * 1024 * 1024) {
      toast.error('Image must be under 2MB');
      return;
    }
    setUploadingLogo(true);
    const { data, error } = await workspacesService.uploadLogo(workspaceId, file);
    setUploadingLogo(false);
    if (error || !data) {
      toast.error(error ?? 'Upload failed');
      return;
    }
    toast.success('Logo updated');
    useWorkspaceStore.getState().setCurrentWorkspace(data);
  };

  const handleRemoveLogo = async () => {
    setSaving(true);
    const { data, error } = await workspacesService.deleteLogo(workspaceId);
    setSaving(false);
    if (error) {
      toast.error(error);
    } else {
      toast.success('Logo removed');
      if (data) useWorkspaceStore.getState().setCurrentWorkspace(data);
    }
  };

  const handleSave = async () => {
    if (!name.trim()) {
      toast.error('Workspace name is required');
      return;
    }
    const trimmedKey = workspaceKeyInput.trim().toUpperCase();
    if (trimmedKey && trimmedKey !== workspace?.workspace_key) {
      setPendingKey(trimmedKey);
      setKeyChangeOpen(true);
      return;
    }
    await performSave();
  };

  const performSave = async (keyOverride?: string) => {
    setSaving(true);
    const updates: Record<string, unknown> = {
      name: name.trim(),
      website_url: websiteUrl.trim(),
      timezone,
      link_previews_enabled: linkPreviewsEnabled,
    };
    const trimmedKey = (keyOverride || workspaceKeyInput.trim().toUpperCase());
    if (trimmedKey && trimmedKey !== workspace?.workspace_key) {
      updates.workspace_key = trimmedKey;
    }
    const { data, error } = await workspacesService.update(workspaceId, updates);
    setSaving(false);
    if (error) {
      toast.error(error);
    } else {
      toast.success('Workspace updated');
      if (data) {
        useWorkspaceStore.getState().setCurrentWorkspace(data);
        setDraft({});
      }
    }
  };

  const confirmKeyChange = async () => {
    setKeyChangeOpen(false);
    await performSave(pendingKey);
    setPendingKey('');
  };

  const handleDelete = async () => {
    setDeleting(true);
    const { error } = await workspacesService.delete(workspaceId);
    setDeleting(false);
    if (error) {
      toast.error(error);
      return;
    }
    toast.success('Workspace deleted');
    queryClient.invalidateQueries({ queryKey: ['workspaces'] });
    navigate({ to: '/workspaces' });
  };

  const handleAddWebsiteSource = async () => {
    if (!workspace || !workspace.website_url) {
      return;
    }

    await createWebsiteSource.mutateAsync(
      buildWorkspaceWebsiteContentSourcePayload(workspace.name, workspace.website_url),
    );
    toast.success('Website source added and syncing');
  };

  const openKnowledgeSettings = () => {
    if (!workspace || !workspace.slug) {
      return;
    }
    navigate({
      to: '/w/$slug/settings/$section',
      params: { slug: workspace.slug, section: 'knowledge' },
    });
  };

  const websiteSourceStatusLabel = useMemo(() => {
    switch (websiteContentSource?.sync_status) {
      case 'queued':
        return 'Queued';
      case 'running':
        return 'Syncing';
      case 'ready':
        return 'Ready';
      case 'failed':
        return 'Failed';
      case 'stale':
        return 'Outdated';
      case 'disabled':
        return 'Disabled';
      default:
        return null;
    }
  }, [websiteContentSource?.sync_status]);

  const taskPrefix = workspaceKeyInput || workspace?.workspace_key;
  const invalidPrefix = workspaceKeyInput.length === 1;

  return (
    <div className="space-y-3">
      {editable && dirty && (
        <SettingsSaveBar>
          <span className="mr-2 text-xs text-muted-foreground">Unsaved changes</span>
          <Button size="sm" onClick={handleSave} disabled={saving || uploadingLogo || invalidPrefix || !name.trim()}>
            {saving ? 'Saving...' : 'Save Changes'}
          </Button>
        </SettingsSaveBar>
      )}
      <SettingsGroup title="Workspace identity" icon={Building03Icon}>
        <SettingsImage
          label="Workspace logo" description="128 × 128 px recommended · Up to 2 MB"
          accept="image/*" url={workspace?.logo_url ?? ''} disabled={!editable || saving} busy={uploadingLogo}
          onFile={handleLogoUpload} onRemove={handleRemoveLogo}
          fallback={<Favicon url={websiteUrl || workspace?.website_url} name={name || workspace?.name} size={128} className="size-10 rounded-lg border-none text-sm" />}
        />
        <SettingsRow label="Workspace name" htmlFor="ws-name">
          <QuietUnderlineInput id="ws-name" value={name} onChange={event => setDraft({ ...draft, name: event.target.value })} disabled={!editable || saving} placeholder="My workspace"
            aria-invalid={!name.trim()} aria-describedby={!name.trim() ? 'ws-name-error' : undefined} />
          {!name.trim() && <p role="alert" id="ws-name-error" className="mt-1 text-xs text-quiet-danger-action">Enter a workspace name.</p>}
        </SettingsRow>
        <SettingsRow label="Website" htmlFor="ws-website" description="Optional public website" hint="If you enter a bare domain, Helpin adds https://.">
          <QuietUnderlineInput id="ws-website" type="url" value={websiteUrl} onChange={event => setDraft({ ...draft, websiteUrl: event.target.value })} disabled={!editable || saving} placeholder="https://example.com" />
          {savedWebsiteUrl && (
            <div className="mt-2 space-y-2 text-xs text-quiet-text-secondary">
              <p className="wrap-anywhere">
                {websiteContentSource
                  ? 'Connected to Knowledge. Manage syncing and Support AI access there.'
                  : 'The saved website isn’t connected to Knowledge for Support AI.'}
                {websiteSourceStatusLabel && <span className="ml-1 font-medium">{websiteSourceStatusLabel}</span>}
              </p>
              <div className="flex flex-wrap gap-3">
                {!websiteContentSource && editable && (
                  <button type="button" className="font-medium text-quiet-positive hover:underline" onClick={() => void handleAddWebsiteSource()} disabled={createWebsiteSource.isPending}>
                    {createWebsiteSource.isPending ? 'Adding…' : 'Add as source'}
                  </button>
                )}
                <button type="button" className="font-medium text-quiet-positive hover:underline" onClick={openKnowledgeSettings}>Open Knowledge</button>
              </div>
            </div>
          )}
        </SettingsRow>
        <SettingsRow label="Task key prefix" htmlFor="ws-key" description="Applies to new tasks. Existing references still work." hint="Use two to five uppercase letters.">
          <QuietUnderlineInput id="ws-key" value={workspaceKeyInput}
            onChange={event => setWorkspaceKeyInput(event.target.value.replace(/[^a-zA-Z]/g, '').toUpperCase().slice(0, 5))}
            disabled={!editable || saving} placeholder={workspace?.workspace_key || 'ACM'} maxLength={5}
            aria-invalid={invalidPrefix} aria-describedby={invalidPrefix ? 'ws-key-error' : 'ws-key-description'} />
          {invalidPrefix
            ? <p role="alert" id="ws-key-error" className="mt-1 text-xs text-quiet-danger-action">Use 2 to 5 letters.</p>
            : taskPrefix && <p className="mt-1.5 text-xs text-quiet-text-secondary">Example task ID <code>{taskPrefix}-123</code></p>}
          {keyHistory.length > 0 && (
            <p className="mt-1 text-xs text-quiet-text-secondary">Previous prefixes · {keyHistory.map(entry => entry.old_key).join(', ')}</p>
          )}
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title="Time and deadlines" icon={Clock01Icon}>
        <SettingsRow label="Workspace timezone" htmlFor="ws-tz" description="Used for sprints, due dates and reports for everyone in this workspace.">
          <TimezoneSelector id="ws-tz" value={timezone} onChange={value => setDraft({ ...draft, timezone: value })} disabled={!editable || saving} variant="underline" />
          <p className="mt-1.5 text-xs text-quiet-text-secondary tabular-nums">{currentTime}</p>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title="Link previews" icon={Link01Icon}>
        <SettingsSwitch id="ws-link-previews" label="Show details in shared links"
          description="Anyone with the link can see the title, description and key details."
          checked={linkPreviewsEnabled} onCheckedChange={checked => setDraft({ ...draft, linkPreviewsEnabled: checked })} disabled={!editable || saving} />
      </SettingsGroup>
      {canDeleteWorkspace && (
        <Card className={cn(LINEAR_CARD_CLASS, 'border-destructive/30')}>
          <CardHeader>
            <CardTitle className="text-destructive">Danger Zone</CardTitle>
            <CardDescription>
              Irreversible actions that permanently affect this workspace.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <div className="flex items-center justify-between">
              <div>
                <p className="text-sm font-medium">Delete this workspace</p>
                <p className="text-xs text-muted-foreground">
                  Permanently delete this workspace and all of its data including tasks, epics, sprints, attachments, and settings. This action cannot be undone.
                </p>
              </div>
              <Button variant="destructive" onClick={() => setDeleteOpen(true)}>
                <Delete01Icon className="h-4 w-4 mr-2" />
                Delete
              </Button>
            </div>
          </CardContent>
        </Card>
      )}

      <Dialog open={deleteOpen} onOpenChange={(open) => { setDeleteOpen(open); if (!open) setDeleteConfirmText(''); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete workspace</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <p className="text-sm text-muted-foreground">
              This will permanently delete <span className="font-semibold text-foreground">{workspace?.name}</span> and all of its data including tasks, epics, sprints, comments, attachments, and settings. This action cannot be undone.
            </p>
            <p className="text-sm text-muted-foreground">
              {billingEnabled ? 'If this workspace has an active subscription, deleting it will cancel the subscription immediately. Past invoices and payment records remain available in billing records.' : 'Deleting this workspace removes its members, settings, and data.'}
            </p>
            <div className="space-y-2">
              <Label htmlFor="delete-confirm">
                Type <span className="font-mono font-semibold text-destructive">{workspace?.slug}</span> to confirm
              </Label>
              <Input
                id="delete-confirm"
                value={deleteConfirmText}
                onChange={(e) => setDeleteConfirmText(e.target.value)}
                placeholder={workspace?.slug ?? ''}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => { setDeleteOpen(false); setDeleteConfirmText(''); }}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              disabled={deleteConfirmText.trim() !== workspace?.slug || deleting}
              onClick={handleDelete}
            >
              {deleting ? <><Loading01Icon className="h-4 w-4 mr-2 animate-spin" />Deleting...</> : 'Delete workspace'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={keyChangeOpen} onOpenChange={(open) => { setKeyChangeOpen(open); if (!open) setPendingKey(''); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Change workspace key</DialogTitle>
            <DialogDescription>
              Changing from <span className="font-semibold text-foreground">{workspace?.workspace_key}</span> to <span className="font-semibold text-foreground">{pendingKey}</span>.
            </DialogDescription>
          </DialogHeader>
          <p className="text-sm text-muted-foreground">
            Existing references like <span className="font-mono">{workspace?.workspace_key}-123</span> in branches, bookmarks, and docs will continue to work.
            New task keys will use <span className="font-mono">{pendingKey}-123</span>.
          </p>
          <DialogFooter>
            <Button variant="outline" onClick={() => { setKeyChangeOpen(false); setPendingKey(''); setWorkspaceKeyInput(workspace?.workspace_key ?? ''); }}>
              Cancel
            </Button>
            <Button onClick={confirmKeyChange} disabled={saving}>
              {saving ? 'Saving...' : 'Confirm change'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
