import { useState } from 'react';
import { toast } from 'sonner';
import { QuietUnderlineInput, QuietUnderlineTextarea } from '@/components/design-system/quiet';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { useCreateMCPServicePrincipal } from '@/hooks/queries/useMCP';
import { CreateServiceAccountButton } from './CreateServiceAccountButton';
import { accessGrant, changePermission, permissionGroups } from './serviceAccountPermissions';
import { ServiceAccountPermissionRows } from './ServiceAccountPermissionRows';
import type { MCPDashboard, MCPServicePrincipal, MCPServiceTokenSecret } from '@/lib/mcpTypes';

type Props = {
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  dashboard: MCPDashboard;
  onSecret: (secret: MCPServiceTokenSecret, principal: MCPServicePrincipal) => void;
};

export function CreateServiceAccountDialog({ onOpenChange, workspaceId, dashboard, onSecret }: Props) {
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const groups = permissionGroups(dashboard);
  const permissions = groups.flatMap(group => group.permissions);
  const [selected, setSelected] = useState(() => permissions
    .filter(option => !option.restriction && !option.sensitive).map(option => option.scope));
  const scopes = permissions.filter(option => !option.restriction && selected.includes(option.scope)).map(option => option.scope);
  const create = useCreateMCPServicePrincipal(workspaceId);

  let disabledReason: string | undefined;
  if (create.isPending) disabledReason = 'Creating the service account…';
  else if (!permissions.some(option => !option.restriction)) disabledReason = 'No permissions are available to grant.';
  else if (!name.trim() && !scopes.length) disabledReason = 'Enter a name and select at least one permission.';
  else if (!name.trim()) disabledReason = 'Enter an account name.';
  else if (!scopes.length) disabledReason = 'Select at least one permission.';

  async function submit() {
    try {
      const result = await create.mutateAsync({
        name: name.trim(), description: description.trim() || undefined,
        ...accessGrant(scopes),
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
      <DialogContent variant="flush" className="max-h-[90dvh] grid-rows-[auto_minmax(0,1fr)_auto] sm:max-w-2xl">
        <DialogHeader className="px-6 pr-14">
          <DialogTitle creation>Create service account</DialogTitle>
          <DialogDescription>Choose what this workflow can access in your workspace.</DialogDescription>
        </DialogHeader>
        <div data-form-body="scroll" className="space-y-5 px-7 py-6">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1"><Label htmlFor="service-name">Name</Label><QuietUnderlineInput id="service-name" value={name} onChange={event => setName(event.target.value)} placeholder="Release notes workflow" maxLength={100} /></div>
            <div className="space-y-1"><Label htmlFor="service-description">Description (optional)</Label><QuietUnderlineTextarea id="service-description" value={description} onChange={event => setDescription(event.target.value)} placeholder="Where this credential is used" /></div>
          </div>
          <ServiceAccountPermissionRows groups={groups} scopes={scopes}
            onChange={(group, scope, checked) => setSelected(current => changePermission(current, group, scope, checked))} />
        </div>
        <div className="mx-6 border-t pb-6 pt-3">
          {!scopes.length && <p className="mb-2 text-sm text-muted-foreground">{disabledReason}</p>}
          <DialogFooter>
            <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <CreateServiceAccountButton disabledReason={disabledReason} pending={create.isPending} onClick={() => void submit()} />
          </DialogFooter>
        </div>
      </DialogContent>
    </Dialog>
  );
}
