import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { usePermissions, useWorkspaceAccess } from './useSession';
import { queryKeys } from '@/lib/queryKeys';
import { unwrap } from '@/lib/queryUtils';
import { supportService } from '@/lib/services/supportService';

export function useInboxAliases(workspaceId: string) {
  const access = useWorkspaceAccess(workspaceId);
  const canManage = usePermissions(access.data).has('support.admin');
  const query = useQuery({
    queryKey: queryKeys.support.inboxAliases(workspaceId),
    queryFn: () => supportService.listInboxAliases(workspaceId).then(unwrap),
    enabled: !!workspaceId && canManage,
    refetchOnWindowFocus: 'always',
  });
  return { ...query, canManage };
}

export function useSaveInboxAlias(workspaceId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (
      change: { id?: string; email: string; mailbox_id: string | null } | { remove: string },
    ) => {
      if ('remove' in change) unwrap(await supportService.deleteInboxAlias(workspaceId, change.remove));
      else if (change.id)
        unwrap(
          await supportService.updateInboxAlias(workspaceId, change.id, {
            email: change.email,
            mailbox_id: change.mailbox_id,
          }),
        );
      else unwrap(await supportService.createInboxAlias(workspaceId, change));
    },
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: queryKeys.support.inboxAliases(workspaceId) }),
        client.invalidateQueries({ queryKey: queryKeys.support.conversations(workspaceId) }),
      ]);
    },
  });
}
