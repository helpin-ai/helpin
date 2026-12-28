import type { ReactNode } from 'react';
import { UserAvatar } from '@/components/pm/UserAvatar';
import type { QueryMenuField } from '@/components/ui/query-builder/QueryFilterControls';
import {
  Activity01Icon, ArrowUpDownIcon, Briefcase01Icon, Building03Icon, Calendar01Icon, ChartIncreaseIcon,
  Clock01Icon, DollarCircleIcon, Globe02Icon, Mail01Icon, SecurityCheckIcon,
  Tag01Icon, Target01Icon, TelephoneIcon, UserCheck01Icon, UserGroupIcon, UserIcon,
} from '@/lib/icons';
import { LIFECYCLE_DOT_CLASSNAMES } from '@/lib/crmLifecycle';
import { defaultStageColor } from '@/lib/crmStageColors';
import type { CRMPipelineStage } from '@/lib/crmTypes';
import type { QueryBuilderFieldDefinition, QueryFilterOperator } from '@/lib/queryBuilder';
import type { AssignableMember } from '@/lib/types';
import { cn } from '@/lib/utils';

const fieldIcons: Record<string, typeof UserIcon> = {
  name: UserIcon, email: Mail01Icon, phone: TelephoneIcon, owner_member_id: UserGroupIcon,
  job_title: Briefcase01Icon, lifecycle_stage: Target01Icon, lead_status: UserCheck01Icon,
  portal_access: SecurityCheckIcon, source: Globe02Icon, stage_id: Tag01Icon,
  stage_type: Target01Icon, amount: DollarCircleIcon, currency: DollarCircleIcon,
  revenue_type: ArrowUpDownIcon, probability: ChartIncreaseIcon, sessions_30d: Activity01Icon,
  first_seen_at: Clock01Icon, last_seen_at: Clock01Icon, industry: Briefcase01Icon,
  'custom_properties.billing_type': Calendar01Icon, 'custom_properties.total_social_accounts': Globe02Icon,
  'custom_properties.total_team_members': UserGroupIcon, 'custom_properties.total_workspaces': Building03Icon,
  'custom_properties.workspace_timezone': Clock01Icon, 'custom_properties.business_type': ChartIncreaseIcon,
  'custom_properties.team_role': UserCheck01Icon,
};
const colors: Record<string, Record<string, string>> = {
  lifecycle_stage: LIFECYCLE_DOT_CLASSNAMES,
  'custom_properties.billing_type': { monthly: 'bg-sky-500', annual: 'bg-violet-500', lifetime: 'bg-amber-500' },
  lead_status: { new: 'bg-sky-500', open: 'bg-blue-500', in_progress: 'bg-amber-500', unqualified: 'bg-stone-400' },
  stage_type: { open: 'bg-blue-500', won: 'bg-emerald-600', lost: 'bg-red-500' },
  portal_access: { allowed: 'bg-emerald-600', blocked: 'bg-red-500' },
};

// Keep exact comparisons available for saved views. New set filters use the API's list operators.
const choiceOperators: QueryFilterOperator[] = ['is_any_of', 'is_none_of', 'is', 'is_not', 'is_empty', 'is_not_empty'];
const first = ['owner_member_id', 'lifecycle_stage', 'lead_status', 'stage_id', 'stage_type', 'amount', 'close_date', 'name', 'email'];
function rank({ field }: QueryBuilderFieldDefinition) {
  const index = first.indexOf(field);
  return index < 0 ? first.length : index;
}

/** Add presentation once, without putting any display data into the URL or query payload. */
export function crmFilterFields(
  definitions: QueryBuilderFieldDefinition[],
  members: AssignableMember[],
  { stages = [], loadingOwners, loadingStages }: {
    stages?: CRMPipelineStage[];
    loadingOwners?: boolean;
    loadingStages?: boolean;
  } = {},
): QueryMenuField[] {
  const owners = new Map(members.map(member => [member.id, member]));
  const stageColors = new Map(stages.map(stage =>
    [stage.id, stage.color || defaultStageColor(stage.stage_type, stage.position)],
  ));

  function leading(field: string, value: string): ReactNode {
    if (field === 'owner_member_id') {
      const owner = owners.get(value);
      return owner && <UserAvatar name={owner.display_name || owner.email} avatarUrl={owner.avatar_url}
        avatarSeed={owner.avatar_seed} avatarStyle={owner.avatar_style} fallbackColorSeed={owner.email}
        avatarBackgroundColor={owner.avatar_background_color} avatarBackgroundMode={owner.avatar_background_mode}
        className="size-5 shrink-0" />;
    }
    const color = colors[field]?.[value.toLowerCase()];
    const backgroundColor = field === 'stage_id' ? stageColors.get(value) : undefined;
    if (color || backgroundColor) {
      return <span aria-hidden="true" className={cn('size-2 shrink-0 rounded-full', color)} style={{ backgroundColor }} />;
    }
  }

  return [...definitions].sort((a, b) => rank(a) - rank(b)).map(definition => {
    const { field, type } = definition;
    const Icon = fieldIcons[field] ?? (type === 'date' ? Calendar01Icon : Tag01Icon);
    return {
      ...definition,
      operators: definition.operators ?? (type === 'member' || type === 'enum' ? choiceOperators : undefined),
      loading: type === 'member' ? loadingOwners : field === 'stage_id' && loadingStages,
      icon: <Icon className="size-[15px] shrink-0 text-quiet-text-tertiary" />,
      menuWidth: field === 'industry' || field === 'custom_properties.current_plan' ? 'w-[332px]'
        : type === 'member' || field === 'stage_id' || definition.group
          ? 'w-64' : field === 'lifecycle_stage' ? 'w-56' : 'w-52',
      options: definition.options?.map(option => ({ ...option, leading: leading(field, option.value) })),
    };
  });
}
