import { useState } from 'react';
import {
  QuietIconAction,
  QuietPrimaryAction,
  QuietTextAction,
  QuietUnderlineInput,
} from '@/components/design-system/quiet';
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
import { Card, CardContent } from '@/components/ui/card';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Label } from '@/components/ui/label';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { MoreHorizontalIcon, PlusSignIcon } from '@/lib/icons';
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
    <>
      <Card className="gap-0 overflow-hidden py-0">
        <CardContent className="p-0">
          <div className="flex flex-wrap items-center justify-between gap-4 p-6">
            <div>
              <h2 className="text-sm font-semibold text-quiet-text-primary">Inbox aliases</h2>
              <p className="mt-1.5 text-sm text-quiet-text-tertiary">
                Add other addresses customers use to reach your inboxes. Helpin leaves these addresses out of
                customer replies.
              </p>
            </div>
            {aliases.canManage && (
              <QuietPrimaryAction onClick={() => openForm()}>
                <PlusSignIcon className="size-4" />
                Add alias
              </QuietPrimaryAction>
            )}
          </div>
          {filter !== 'all' && (
            <div className="flex items-center gap-3 px-6 pb-4 text-sm">
              <span>{name(filter === 'shared' ? null : filter)}</span>
              <QuietTextAction onClick={() => setFilter('all')}>Show all inboxes</QuietTextAction>
            </div>
          )}
          {!aliases.canManage ? (
            <p className="px-6 pb-6 text-sm text-muted-foreground">
              Inbox aliases are managed by support admins.
            </p>
          ) : aliases.isPending ? (
            <p role="status" className="px-6 pb-6 text-sm text-muted-foreground">
              Loading aliases…
            </p>
          ) : aliases.isError ? (
            <p role="alert" className="px-6 pb-6 text-sm text-destructive">
              Could not load inbox aliases.
            </p>
          ) : visible.length === 0 ? (
            <p className="border-t border-quiet-divider-strong px-6 py-8 text-sm text-quiet-text-tertiary">
              No aliases added.
            </p>
          ) : (
            <Table aria-label="Inbox aliases" className="table-fixed">
              <TableHeader>
                <TableRow className="border-y border-quiet-divider-strong hover:bg-transparent">
                  <TableHead className="w-1/2 pl-6">Aliases</TableHead>
                  <TableHead>Inbox</TableHead>
                  <TableHead className="w-20 pr-6 text-right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visible.map((alias) => (
                  <TableRow key={alias.id} className="border-quiet-divider-light hover:bg-quiet-row-hover">
                    <TableCell className="py-4 pl-6">
                      <button
                        type="button"
                        className="block max-w-full truncate text-left font-medium hover:underline focus-visible:underline"
                        title={alias.email}
                        onClick={() => openForm(alias)}
                      >
                        {alias.email}
                      </button>
                    </TableCell>
                    <TableCell className="whitespace-normal break-words text-[12.5px]">
                      {name(alias.mailbox_id)}
                    </TableCell>
                    <TableCell className="pr-6 text-right">
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <QuietIconAction
                            aria-label={`More options for ${alias.email}`}
                            disabled={mutation.isPending}
                          >
                            <MoreHorizontalIcon />
                          </QuietIconAction>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => openForm(alias)}>Edit alias</DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem
                            variant="destructive"
                            onSelect={() => mutation.mutate({ remove: alias.id })}
                          >
                            Remove alias
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          {!dialog && mutation.isError && (
            <p role="alert" className="px-6 pb-6 text-sm text-destructive">
              {mutation.error.message}
            </p>
          )}
        </CardContent>
      </Card>
      <Dialog open={dialog && aliases.canManage} onOpenChange={setDialog}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle creation={!editingId}>{editingId ? 'Edit inbox alias' : 'Add inbox alias'}</DialogTitle>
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
    </>
  );
}
