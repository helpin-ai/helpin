import { UserAvatar } from '../UserAvatar';
import { formatAssignableMemberName, isDeactivatedMember } from '@/lib/assignableMembers';
import type { AssignableMember, TeamUserMembership } from '@/lib/types';

export function filterAssignableMembersForTeam(
  members: AssignableMember[],
  teamId: string | null | undefined,
  userMemberships: TeamUserMembership[],
) {
  const activeMembers = members.filter((member) => member.status === 'active');

  if (!teamId) {
    return activeMembers;
  }

  const allowedUserIds = new Set(
    userMemberships
      .filter((membership) => membership.team_id === teamId)
      .map((membership) => membership.user_id),
  );

  return activeMembers.filter((member) => member.user_id && allowedUserIds.has(member.user_id));
}

export function taskMemberFilterOptions(members: AssignableMember[]) {
  return members.filter(member => member.status !== 'pending').map(member => ({
    value: member.id,
    label: formatAssignableMemberName(member),
    icon: <UserAvatar name={member.display_name || member.email} avatarUrl={member.avatar_url}
      avatarSeed={member.avatar_seed} avatarStyle={member.avatar_style} fallbackColorSeed={member.email}
      avatarBackgroundColor={member.avatar_background_color} avatarBackgroundMode={member.avatar_background_mode}
      className="size-5" />,
    deactivated: isDeactivatedMember(member),
  })).sort((a, b) => Number(a.deactivated) - Number(b.deactivated) || a.label.localeCompare(b.label));
}

export function taskOwnerFilterOptions(members: AssignableMember[], unassigned = 'unassigned') {
  return [
    { value: unassigned, label: 'Unassigned' },
    { value: 'no_active_owner', label: 'No active owner' },
    { value: 'has_deactivated_owner', label: 'Has deactivated owner' },
    ...taskMemberFilterOptions(members),
  ];
}
