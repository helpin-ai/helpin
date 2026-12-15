import { useCallback, useMemo } from 'react';
import { useWorkspaceSettings } from '@/hooks/queries/useSettings';
import type { WorkspaceTeam, WorkspacePerson, TeamMembership, TeamUserMembership } from '@/lib/types';

interface WorkspaceTeamsResult {
  teams: WorkspaceTeam[];
  people: WorkspacePerson[];
  memberships: TeamMembership[];
  userMemberships: TeamUserMembership[];
  loading: boolean;
  getTeamMembers: (teamId: string) => WorkspacePerson[];
  findTeamName: (teamId: string | null | undefined) => string | undefined;
}

const EMPTY_PEOPLE: WorkspacePerson[] = [];
const EMPTY_MEMBERSHIPS: TeamMembership[] = [];
const EMPTY_USER_MEMBERSHIPS: TeamUserMembership[] = [];

export function useWorkspaceTeams(workspaceId: string | undefined): WorkspaceTeamsResult {
  const { data, isLoading: loading } = useWorkspaceSettings(workspaceId ?? '');
  const people = data?.people ?? EMPTY_PEOPLE;
  const memberships = data?.memberships ?? EMPTY_MEMBERSHIPS;
  const userMemberships = data?.user_memberships ?? EMPTY_USER_MEMBERSHIPS;

  // Keep display capitalization out of the raw settings used by team editors.
  const teams = useMemo(() => (data?.teams ?? []).map((team) => ({
    ...team,
    name: team.name ? team.name.charAt(0).toUpperCase() + team.name.slice(1) : team.name,
  })), [data?.teams]);

  const getTeamMembers = useCallback((teamId: string): WorkspacePerson[] => {
    const memberIds = new Set(memberships.filter((m) => m.team_id === teamId).map((m) => m.person_id));
    return people.filter((p) => memberIds.has(p.id));
  }, [memberships, people]);

  const findTeamName = useCallback((teamId: string | null | undefined): string | undefined => {
    if (!teamId) return undefined;
    return teams.find((t) => t.id === teamId)?.name;
  }, [teams]);

  return { teams, people, memberships, userMemberships, loading, getTeamMembers, findTeamName };
}
