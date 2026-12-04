import { useRef, useState } from 'react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { useConfirm } from '@/components/ui/confirm-dialog';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useNow } from '@/hooks/useNow';
import { ServiceAccountStatusBadge } from './ServiceAccountStatusBadge';
import { serviceAccountStatus } from './serviceAccountStatus';
import { useMCPServiceTokens, useRevokeMCPServiceToken, useRotateMCPServiceToken } from '@/hooks/queries/useMCP';
import { ArrowReloadHorizontalIcon, CancelCircleIcon, Copy01Icon, PlusSignIcon, Tick01Icon } from '@/lib/icons';
import type { MCPServicePrincipal, MCPServiceToken, MCPServiceTokenSecret } from '@/lib/mcpTypes';

type Props = {
  workspaceId: string;
  principal: MCPServicePrincipal;
  restriction?: string;
  secret: MCPServiceTokenSecret | null;
  onSecretChange: (secret: MCPServiceTokenSecret | null) => void;
  onClose: () => void;
};

function tokenLabel(token: MCPServiceToken) {
  return token.token_prefix ? `${token.token_prefix}…` : `ID ${token.id.slice(0, 8)}`;
}

function timestamp(value: string) {
  const date = new Date(value);
  return <time dateTime={value} title={date.toLocaleString()}>{date.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })}</time>;
}

export function ServiceAccountTokensDialog({ workspaceId, principal, restriction, secret, onSecretChange, onClose }: Props) {
  const tokens = useMCPServiceTokens(workspaceId, principal.id, true);
  const issue = useRotateMCPServiceToken(workspaceId, principal.id);
  const revoke = useRevokeMCPServiceToken(workspaceId, principal.id);
  const confirm = useConfirm();
  const [copied, setCopied] = useState(false);
  const addButton = useRef<HTMLButtonElement>(null);
  const now = useNow();
  const accountStatus = serviceAccountStatus(principal, restriction, now);
  const canIssue = accountStatus.label === 'Active';
  const keepOpen = Boolean(secret) || issue.isPending;
  const description = canIssue
    ? 'Each token uses this account’s permissions. Adding a token keeps existing tokens active.'
    : accountStatus.hint;

  async function addToken() {
    try {
      const issued = await issue.mutateAsync();
      setCopied(false);
      onSecretChange(issued);
      issue.reset();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not add token');
    }
  }

  async function revokeToken(token: MCPServiceToken) {
    if (!await confirm({
      title: `Revoke ${tokenLabel(token)}?`,
      description: `Workflows will permanently lose access through this token for ${principal.name}.`,
      confirmText: 'Revoke token',
      variant: 'destructive',
    })) return;
    try {
      await revoke.mutateAsync(token.id);
      toast.success('Token revoked');
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not revoke token');
    }
  }

  async function copySecret() {
    if (!secret) return;
    try {
      await navigator.clipboard.writeText(secret.token);
      setCopied(true);
    } catch {
      toast.error('Select the full token and copy it manually.');
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !keepOpen) onClose(); }}>
      <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-2xl" showCloseButton={!keepOpen}
        onEscapeKeyDown={(event) => { if (keepOpen) event.preventDefault(); }}
        onInteractOutside={(event) => { if (keepOpen) event.preventDefault(); }}>
        <DialogHeader>
          <DialogTitle>Tokens for {principal.name}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {secret && (
          <section aria-label="New token" className="space-y-3 rounded-lg border p-4">
            <h3 className="font-semibold">Copy your new token</h3>
            <p className="text-sm text-muted-foreground">Save the full token now. After you dismiss it, only the prefix will be visible.</p>
            <code className="block select-all break-all rounded bg-muted p-2 text-sm">{secret.token}</code>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" autoFocus onClick={() => void copySecret()}>
                {copied ? <><Tick01Icon />Copied</> : <><Copy01Icon />Copy token</>}
              </Button>
              <Button size="sm" variant="outline" onClick={() => {
                onSecretChange(null);
                requestAnimationFrame(() => addButton.current?.focus());
              }}><Tick01Icon />I saved the token</Button>
            </div>
          </section>
        )}
        <section aria-label="Token inventory" className="min-w-0 space-y-3">
          <div className="flex items-center justify-between gap-3">
            <h3 className="font-semibold">Issued tokens</h3>
            {canIssue && !secret && <Button ref={addButton} size="sm" variant="outline" disabled={issue.isPending} onClick={() => void addToken()}>
              <PlusSignIcon />{issue.isPending ? 'Adding…' : 'Add token'}
            </Button>}
          </div>
          {tokens.isLoading ? <p role="status">Loading tokens…</p> : tokens.isError ? (
            <div role="alert">Could not load tokens. <Button variant="link" onClick={() => void tokens.refetch()}><ArrowReloadHorizontalIcon />Retry</Button></div>
          ) : !tokens.data?.length ? <p className="text-muted-foreground">No tokens have been issued.</p> : (
            <Table aria-label={`Issued tokens for ${principal.name}`}>
              <TableHeader><TableRow><TableHead>Token prefix</TableHead><TableHead className="hidden sm:table-cell">Created</TableHead><TableHead className="hidden sm:table-cell">Last used</TableHead><TableHead>Status</TableHead><TableHead><span className="sr-only">Actions</span></TableHead></TableRow></TableHeader>
              <TableBody>{tokens.data.map((token) => {
                const status = serviceAccountStatus(principal, restriction, now, token);
                return (
                  <TableRow key={token.id}>
                    <TableCell>
                      <code>{tokenLabel(token)}</code>
                      <div className="mt-1 text-xs text-muted-foreground sm:hidden">
                        <div>Created {timestamp(token.created_at)}</div>
                        <div>Last used {token.last_used_at ? timestamp(token.last_used_at) : 'never'}</div>
                      </div>
                    </TableCell>
                    <TableCell className="hidden sm:table-cell">{timestamp(token.created_at)}</TableCell>
                    <TableCell className="hidden sm:table-cell">{token.last_used_at ? timestamp(token.last_used_at) : 'Never'}</TableCell>
                    <TableCell><ServiceAccountStatusBadge status={status} /></TableCell>
                    <TableCell className="text-right">
                      {(status.label === 'Active' || status.label === 'Paused') && <Button size="sm" variant="ghost" className="text-destructive"
                        aria-label={`Revoke token ${tokenLabel(token)}`} disabled={revoke.isPending || Boolean(secret)}
                        onClick={() => void revokeToken(token)}>
                        <CancelCircleIcon /><span>Revoke<span className="hidden sm:inline"> token</span></span>
                      </Button>}
                    </TableCell>
                  </TableRow>
                );
              })}</TableBody>
            </Table>
          )}
        </section>
      </DialogContent>
    </Dialog>
  );
}
