import { useState } from 'react';
import { QuietPrimaryAction, QuietTextAction, QuietUnderlineInput } from '@/components/design-system/quiet';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/design-system/quiet-dropdown-select';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import type { SupportInboxAlias } from '@/lib/pmTypes';
import { Label } from '@/components/ui/label';
import { useSupportMailboxes } from '@/hooks/queries/useSupport';
import { useInboxAliases, useSaveInboxAlias } from '@/hooks/queries/useInboxAliases';

export function InboxAliasesTab({
  workspaceId,
  initialInbox,
  initialEmail,
  add,
}: {
  workspaceId: string;
  initialInbox?: string;
  initialEmail?: string;
  add?: boolean;
}) {
  const aliases = useInboxAliases(workspaceId);
  const { data: inboxes = [] } = useSupportMailboxes(workspaceId);
  const mutation = useSaveInboxAlias(workspaceId);
  const [editingId, setEditingId] = useState<string>();
  const [dialog, setDialog] = useState(Boolean(add));
  const [filter, setFilter] = useState(initialInbox || 'all');
  const [inbox, setInbox] = useState(initialInbox || 'shared');
  const [email, setEmail] = useState(initialEmail || '');
  const name = (id?: string | null) =>
    id ? inboxes.find((item) => item.id === id)?.name || 'Team inbox' : 'Shared inbox';
  const visible = (aliases.data || []).filter(
    (alias) => filter === 'all' || (alias.mailbox_id || 'shared') === filter,
  );

  function openForm(alias?: SupportInboxAlias) {
    setEditingId(alias?.id);
    setEmail(alias?.email || '');
    setInbox(alias ? alias.mailbox_id || 'shared' : filter === 'all' ? 'shared' : filter);
    mutation.reset();
    setDialog(true);
  }

  return (
    <section className="rounded-lg border border-border/70 bg-card p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h3 className="text-sm font-medium">Inbox aliases</h3>
          <p className="mt-1 text-sm text-muted-foreground">
            Add other addresses customers use to reach your inboxes. Helpin leaves these addresses out of
            customer replies.
          </p>
        </div>
        {aliases.canManage && <QuietPrimaryAction onClick={() => openForm()}>Add alias</QuietPrimaryAction>}
      </div>
      {filter !== 'all' && (
        <div className="mt-4 flex items-center gap-3 text-sm">
          <span>{name(filter === 'shared' ? null : filter)}</span>
          <QuietTextAction onClick={() => setFilter('all')}>Show all inboxes</QuietTextAction>
        </div>
      )}
      {!aliases.canManage ? (
        <p className="mt-4 text-sm">Inbox aliases are managed by support admins.</p>
      ) : aliases.isPending ? (
        <p className="mt-4 text-sm">Loading aliases…</p>
      ) : aliases.isError ? (
        <p role="alert">Could not load inbox aliases.</p>
      ) : visible.length === 0 ? (
        <p className="mt-4 text-sm text-muted-foreground">No aliases added.</p>
      ) : (
        <ul className="mt-4 divide-y border-y">
          {visible.map((alias) => (
            <li key={alias.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2 text-sm">
              <span className="min-w-0 flex-1 break-all">{alias.email}</span>
              <span className="text-muted-foreground">{name(alias.mailbox_id)}</span>
              <QuietTextAction aria-label={`Edit ${alias.email}`} onClick={() => openForm(alias)}>
                Edit
              </QuietTextAction>
              <QuietTextAction
                disabled={mutation.isPending}
                aria-label={`Remove ${alias.email}`}
                onClick={() => mutation.mutate({ remove: alias.id })}
              >
                Remove
              </QuietTextAction>
            </li>
          ))}
        </ul>
      )}
      {!dialog && mutation.isError && (
        <p role="alert" className="mt-2 text-sm text-destructive">
          {mutation.error.message}
        </p>
      )}
      <Dialog open={dialog && aliases.canManage} onOpenChange={setDialog}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{editingId ? 'Edit inbox alias' : 'Add inbox alias'}</DialogTitle>
            <DialogDescription>
              Customer replies will exclude this address across the workspace.
            </DialogDescription>
          </DialogHeader>
          <form
            className="space-y-4"
            onSubmit={(event) => {
              event.preventDefault();
              mutation.mutate(
                { id: editingId, email: email.trim(), mailbox_id: inbox === 'shared' ? null : inbox },
                {
                  onSuccess: () => {
                    if (filter !== 'all') setFilter(inbox);
                    setDialog(false);
                  },
                },
              );
            }}
          >
            <div>
              <Label htmlFor="alias-inbox">Inbox</Label>
              <Select value={inbox} onValueChange={setInbox}>
                <SelectTrigger id="alias-inbox" variant="underline" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="shared">Shared inbox</SelectItem>
                  {inboxes
                    .filter((item) => item.active)
                    .map((item) => (
                      <SelectItem key={item.id} value={item.id}>
                        {item.name}
                      </SelectItem>
                    ))}
                </SelectContent>
              </Select>
            </div>
            <div>
              <Label htmlFor="alias-address">Email address</Label>
              <QuietUnderlineInput
                id="alias-address"
                type="email"
                required
                autoFocus
                value={email}
                onChange={(event) => setEmail(event.target.value)}
              />
            </div>
            {mutation.isError && (
              <p role="alert" className="text-sm text-destructive">
                {mutation.error.message}
              </p>
            )}
            <DialogFooter>
              <QuietTextAction type="button" onClick={() => setDialog(false)}>
                Cancel
              </QuietTextAction>
              <QuietPrimaryAction type="submit" disabled={!email.trim() || mutation.isPending}>
                {editingId ? 'Save changes' : 'Add alias'}
              </QuietPrimaryAction>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  );
}
