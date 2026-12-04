import { useState } from 'react';
import { toast } from 'sonner';
import { QuietUnderlineInput, QuietUnderlineTextarea } from '@/components/design-system/quiet';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { useCreateMCPServicePrincipal } from '@/hooks/queries/useMCP';
import { Loading01Icon, PlusSignIcon } from '@/lib/icons';
import { hasMCPWriteScope, isMCPWriteScope, MCP_DOCS_PUBLISH_SCOPE, MCP_SUPPORT_REPLY_SCOPE } from '@/lib/mcpPolicy';
import type { MCPDashboard, MCPServicePrincipal, MCPServiceTokenSecret } from '@/lib/mcpTypes';

type Permission = { scope: string; label: string; sensitiveEffect?: string };
type Area = { toolset: string; label: string; hint?: string; permissions: Permission[] };

const areas: Area[] = [
  { toolset: 'support', label: 'Support', permissions: [
    { scope: 'helpin.support.read', label: 'Read conversations' },
    { scope: 'helpin.support.write', label: 'Organize conversations' },
    { scope: MCP_SUPPORT_REPLY_SCOPE, label: 'Reply to conversations', sensitiveEffect: 'reply to customers and start conversations' },
  ] },
  { toolset: 'docs', label: 'Docs', permissions: [
    { scope: 'helpin.docs.read', label: 'Read documents' },
    { scope: 'helpin.docs.write', label: 'Edit documents' },
    { scope: MCP_DOCS_PUBLISH_SCOPE, label: 'Publish to Help Center', sensitiveEffect: 'publish and unpublish Help Center content' },
  ] },
  { toolset: 'crm', label: 'CRM', hint: 'Editing includes bulk imports and deal stage changes.', permissions: [
    { scope: 'helpin.crm.read', label: 'Read records' },
    { scope: 'helpin.crm.write', label: 'Edit records' },
  ] },
  { toolset: 'pm', label: 'Projects & tasks', hint: 'Editing includes assignments, status changes, and archiving.', permissions: [
    { scope: 'helpin.pm.read', label: 'Read project work' },
    { scope: 'helpin.pm.write', label: 'Edit project work' },
  ] },
  { toolset: 'agents', label: 'Helpin Agents', permissions: [
    { scope: 'helpin.agents.read', label: 'Read agents and runs' },
    { scope: 'helpin.agents.run', label: 'Run agents', sensitiveEffect: 'start and cancel agent runs' },
  ] },
  { toolset: 'context', label: 'Workspace context', permissions: [
    { scope: 'helpin.context.read', label: 'Read workspace details' },
  ] },
];

function areaRestriction({ toolset }: Area, dashboard: MCPDashboard) {
  if (!dashboard.available_toolsets.includes(toolset)) return 'Unavailable on this deployment.';
  if (!dashboard.policy.allowed_toolsets.includes(toolset)) return 'Disabled under Permissions → Allowed product areas.';
}

function scopeRestriction(scope: string, dashboard: MCPDashboard) {
  const restriction = dashboard.service_account_scope_restrictions?.[scope];
  if (restriction === 'actor_access') return 'Your workspace role or module access restricts this action';
  if (restriction === 'deployment' || !dashboard.available_scopes.includes(scope)) return 'Unavailable on this deployment';
  if (dashboard.policy.enforce_read_only && isMCPWriteScope(scope)) return 'Workspace access is read-only';
  if (!dashboard.policy.allowed_scopes.includes(scope)) return 'Disabled under Permissions → Allowed OAuth scopes';
}

type Props = {
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  dashboard: MCPDashboard;
  onSecret: (secret: MCPServiceTokenSecret, principal: MCPServicePrincipal) => void;
};

export function CreateServiceAccountDialog({ onOpenChange, workspaceId, dashboard, onSecret }: Props) {
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const groups = areas.map(area => {
    const blocked = areaRestriction(area, dashboard);
    const reasons = new Map<string, string[]>();
    const options = area.permissions.map(permission => {
      const reason = blocked || scopeRestriction(permission.scope, dashboard);
      if (reason && !blocked) reasons.set(reason, [...(reasons.get(reason) ?? []), permission.label]);
      return { ...permission, disabled: Boolean(reason) };
    });
    const hints = Array.from(reasons, ([reason, labels]) => labels.length === options.length ? reason + '.' : labels.join(', ') + ' — ' + reason + '.');
    return { ...area, options, hint: blocked || [area.hint, ...hints].filter(Boolean).join(' ') };
  });
  const [selected, setSelected] = useState(() => groups.flatMap(group => group.options
    .filter(option => !option.disabled && !option.sensitiveEffect).map(option => option.scope)));
  // Recheck the live policy before rendering or submitting a previously selected grant.
  const grants = groups.map(group => ({
    ...group, granted: group.options.filter(option => !option.disabled && selected.includes(option.scope)),
  }));
  const active = grants.filter(group => group.granted.length > 0);
  const scopes = active.flatMap(group => group.granted.map(option => option.scope));
  const sensitive = active.flatMap(group => group.granted.flatMap(option => option.sensitiveEffect || []));
  const create = useCreateMCPServicePrincipal(workspaceId);

  function toggle(area: typeof groups[number], scope: string, checked: boolean) {
    const read = area.options.find(option => !isMCPWriteScope(option.scope) && !option.disabled);
    setSelected(current => {
      if (checked) return Array.from(new Set([...current, ...(read ? [read.scope] : []), scope]));
      if (scope === read?.scope) return current.filter(value => !area.permissions.some(option => option.scope === value));
      return current.filter(value => value !== scope);
    });
  }

  async function submit() {
    try {
      const result = await create.mutateAsync({
        name: name.trim(), description: description.trim() || undefined,
        toolsets: active.map(area => area.toolset), scopes, read_only: !hasMCPWriteScope(scopes),
      });
      onOpenChange(false);
      onSecret(result.secret, result.principal);
      create.reset();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not create service account');
    }
  }

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] grid-rows-[auto_minmax(0,1fr)_auto] sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Create service account</DialogTitle>
          <DialogDescription>Choose what this workflow can access in your workspace.</DialogDescription>
        </DialogHeader>
        <div className="space-y-5 overflow-y-auto px-1">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1"><Label htmlFor="service-name">Name</Label><QuietUnderlineInput id="service-name" value={name} onChange={event => setName(event.target.value)} placeholder="Release notes workflow" maxLength={100} /></div>
            <div className="space-y-1"><Label htmlFor="service-description">Description (optional)</Label><QuietUnderlineTextarea id="service-description" value={description} onChange={event => setDescription(event.target.value)} placeholder="Where this credential is used" /></div>
          </div>
          <section aria-label="Product access">
            <h3 className="pb-2 font-medium">Product access</h3>
            {groups.map(group => (
              <div key={group.toolset} role="group" aria-labelledby={'area-' + group.toolset} className="grid gap-2 border-t py-3 sm:grid-cols-2 sm:gap-6">
                <div>
                  <h4 id={'area-' + group.toolset} className="font-medium">{group.label}</h4>
                  {group.hint && <p id={'hint-' + group.toolset} className="mt-1 text-xs text-muted-foreground">{group.hint}</p>}
                </div>
                <div className="space-y-1">
                  {group.options.map(option => (
                    <div key={option.scope} className="flex min-h-7 items-center justify-between gap-3">
                      <Label htmlFor={option.scope} className={option.disabled ? 'text-muted-foreground' : ''}>{option.label}</Label>
                      <Switch id={option.scope} disabled={option.disabled} checked={scopes.includes(option.scope)}
                        aria-describedby={group.hint ? 'hint-' + group.toolset : undefined}
                        onCheckedChange={checked => toggle(group, option.scope, checked)} />
                    </div>
                  ))}
                </div>
              </div>
            ))}
          </section>
        </div>
        <div className="space-y-4 border-t pt-3">
          <div aria-live="polite">
            <p className="font-medium">Access summary</p>
            <p className="text-sm text-muted-foreground">{active.length
              ? active.map(group => group.label + ' (' + (group.granted.some(option => isMCPWriteScope(option.scope)) ? 'write' : 'read') + ')').join(' · ')
              : 'Select at least one permission.'}</p>
            {sensitive.length > 0 && <p className="text-sm">This account can {sensitive.join(', ')}.</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button disabled={!name.trim() || !scopes.length || create.isPending} onClick={() => void submit()}>
              {create.isPending ? <Loading01Icon className="animate-spin" /> : <PlusSignIcon />}Create service account
            </Button>
          </DialogFooter>
        </div>
      </DialogContent>
    </Dialog>
  );
}
