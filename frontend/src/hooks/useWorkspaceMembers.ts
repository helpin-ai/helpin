import { useWorkspaceMembers as useMemberQuery } from '@/hooks/queries/useWorkspaces';
import type { MemberWithUser } from '@/lib/types';

const empty: MemberWithUser[] = [];

export function useWorkspaceMembers(workspaceId: string | undefined) {
  const query = useMemberQuery(workspaceId ?? '');
  return { members: query.data ?? empty, loading: query.isLoading };
}
