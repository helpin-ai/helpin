import { useEffect } from 'react';
import { Navigate } from '@tanstack/react-router';
import { QuietEmptyState } from '@/components/design-system/quiet';
import { RoutePendingState } from '@/components/layout/RoutePendingState';
import { KanbanBoard } from '@/components/pm/KanbanBoard';
import { useWorkflows } from '@/hooks/queries/useWorkflows';
import { useAccessibleTeams } from '@/hooks/useAccessibleTeams';
import { useTitle } from '@/hooks/useTitle';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { getSavedWorkflowId, resolveBoardTeamId, usePMBoardStore } from '@/stores/pmBoardStore';

interface TasksPageProps {
  teamId?: string;
  epicId?: string;
}

export function TasksPage({ teamId, epicId }: TasksPageProps) {
  useTitle('Tasks');
  const workspace = useWorkspaceStore((state) => state.currentWorkspace);
  const workspaceId = workspace?.id ?? '';
  const { teams, loading } = useAccessibleTeams(workspaceId);
  const { data: workflows, error } = useWorkflows(workspaceId);
  const selectedTeamId = resolveBoardTeamId(
    teams.map((team) => team.id),
    workflows ?? [],
    teamId,
    getSavedWorkflowId(workspaceId),
  );
  const loadBoard = usePMBoardStore((state) => state.loadBoard);
  const matchesRoute = usePMBoardStore((state) => state.workspaceId === workspaceId && state.teamId === teamId);

  useEffect(() => {
    if (workspaceId && workflows && teamId && teamId === selectedTeamId) {
      void loadBoard(workspaceId, teamId, workflows, epicId ? { epic_id: epicId } : undefined);
    }
  }, [workspaceId, teamId, selectedTeamId, workflows, epicId, loadBoard]);

  if (!workspace) {
    return <p className="text-sm text-muted-foreground">Workspace not found.</p>;
  }

  if (loading) return <RoutePendingState />;
  if (!selectedTeamId) {
    return <QuietEmptyState title="No teams available" description="You need access to a team to view tasks." />;
  }
  if (error && !workflows) return <p role="alert">Could not load team workflows.</p>;
  if (!workflows) return <RoutePendingState />;
  if (teamId !== selectedTeamId) {
    return <Navigate to="." replace search={(prev) => ({ ...prev, team: selectedTeamId })} />;
  }
  // Never paint a previous team's columns while the new route is taking over.
  if (!matchesRoute) return <RoutePendingState />;
  return <KanbanBoard key={teamId} workspaceId={workspaceId} teamId={teamId} />;
}
