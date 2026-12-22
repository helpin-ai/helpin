import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useAssignableMembers } from '@/hooks/queries/useWorkspaces';
import { queryKeys } from '@/lib/queryKeys';
import { unwrap } from '@/lib/queryUtils';
import { workspacesService } from '@/lib/services/workspacesService';
import type { AssignableMember } from '@/lib/types';

const empty: AssignableMember[] = [];

export function useDeactivatedMembers(workspaceId: string, enabled = true) {
  return useQuery({
    queryKey: queryKeys.workspaces.deactivatedMembers(workspaceId),
    queryFn: async () => unwrap(await workspacesService.listDeactivatedMembers(workspaceId)),
    enabled: enabled && !!workspaceId,
  });
}

// Keep assignment candidates separate from the display directory. Only consumers
// rendering past assignments or saved filters need the extra membership data.
export function useAssignableWorkspaceMembers(workspaceId: string | undefined, options?: { history: boolean }) {
  const active = useAssignableMembers(workspaceId ?? '');
  const history = useDeactivatedMembers(workspaceId ?? '', !!options?.history);
  const former = options?.history ? history.data ?? empty : empty;
  const candidates = active.data ?? empty;
  const members = useMemo(() => {
    if (!former.length) return candidates;
    const formerIds = new Set(former.map(member => member.id));
    return candidates.filter(member => !formerIds.has(member.id));
  }, [candidates, former]);
  const directory = useMemo(() => former.length ? [...members, ...former] : members, [members, former]);

  return { members, directory, loading: active.isLoading };
}
