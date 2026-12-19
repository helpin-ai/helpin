import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/design-system/quiet-dropdown-select';
import { queryKeys } from '@/lib/queryKeys';
import { unwrap } from '@/lib/queryUtils';
import { workspacesService, type MemberTaskHandoff } from '@/lib/services/workspacesService';
import type { MemberWithUser } from '@/lib/types';

const choices = [
  { value: 'keep', label: 'Keep existing assignments' },
  { value: 'reassign', label: 'Reassign open tasks' },
  { value: 'remove', label: 'Remove this owner from open tasks' },
] as const;

export function MemberRemovalDialog({
  workspaceId, member, members, canEditTasks, busy, onClose, onConfirm,
}: {
  workspaceId: string;
  member: MemberWithUser;
  members: MemberWithUser[];
  canEditTasks: boolean;
  busy: boolean;
  onClose: () => void;
  onConfirm: (handoff?: MemberTaskHandoff) => void;
}) {
  const [action, setAction] = useState<'keep' | MemberTaskHandoff['action']>('keep');
  const [replacement, setReplacement] = useState('');
  const impact = useQuery({
    queryKey: queryKeys.workspaces.memberTaskImpact(workspaceId, member.id),
    queryFn: async () => unwrap(await workspacesService.memberTaskImpact(workspaceId, member.id)),
    enabled: canEditTasks,
    staleTime: 0,
    retry: false,
  });
  const candidates = members.filter(item => item.user_id && item.user_id !== member.user_id);
  const showChoices = !!impact.data?.open && !impact.isError;
  const valid = action === 'keep' || (showChoices && (action === 'remove' || candidates.some(item => item.id === replacement)));

  function confirm() {
    if (action === 'reassign') onConfirm({ action, replacement_member_id: replacement });
    else if (action === 'remove') onConfirm({ action });
    else onConfirm();
  }

  return (
    <AlertDialog open onOpenChange={open => { if (!open && !busy) onClose(); }}>
      <AlertDialogContent className="max-h-[90dvh] gap-5 overflow-y-auto">
        <AlertDialogHeader>
          <AlertDialogTitle>Remove member?</AlertDialogTitle>
          <AlertDialogDescription>
            {member.full_name || member.email} will lose access to this workspace. Their name will stay on past comments and activity.
          </AlertDialogDescription>
        </AlertDialogHeader>
        {impact.isLoading && <p role="status" className="text-sm text-muted-foreground">Checking open tasks…</p>}
        {impact.isError && <p role="status" className="text-sm text-muted-foreground">Couldn’t load open tasks. Existing assignments will stay in place.</p>}
        {showChoices && impact.data && (
          <fieldset className="min-w-0 space-y-3" disabled={busy}>
            <legend className="text-sm font-medium">
              {impact.data.open} open {impact.data.open === 1 ? 'task' : 'tasks'}
              <span className="ml-1.5 font-normal text-muted-foreground">· {impact.data.sole_active} with no other active owner</span>
            </legend>
            <div className="divide-y divide-border/60 rounded-lg border border-border">
              {choices.map(({ value, label }) => (
                <div key={value}>
                  <label className="flex cursor-pointer items-center gap-2.5 px-3 py-2.5 text-sm">
                    <input type="radio" className="size-3.5 accent-primary" name="task-handoff" value={value}
                      checked={action === value} onChange={() => setAction(value)} />
                    {label}
                  </label>
                  {value === 'reassign' && action === value && (
                    <div className="pb-3 pl-9 pr-3">
                      <Select value={replacement} onValueChange={setReplacement} disabled={busy}>
                        <SelectTrigger aria-label="New owner" className="w-full border border-border">
                          <SelectValue placeholder="Choose an active member" />
                        </SelectTrigger>
                        <SelectContent>
                          {candidates.map(item => (
                            <SelectItem key={item.id} value={item.id}>{item.full_name || item.email}</SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  )}
                </div>
              ))}
            </div>
            <p className="text-xs leading-relaxed text-muted-foreground">
              Other owners, completed tasks and archived tasks stay unchanged.
            </p>
          </fieldset>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>Cancel</AlertDialogCancel>
          <Button variant="destructive" disabled={busy || impact.isLoading || !valid} onClick={confirm}>
            {busy ? 'Removing…' : action === 'reassign' ? 'Remove and reassign' : 'Remove member'}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
