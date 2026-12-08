import { useMemo } from 'react';
import { useLabels, usePipelines, useSprints, useSupportMailboxes, useSupportTags, useWorkspaceMembers } from '@/hooks/queries';
import type { SearchFilterSources } from '@/lib/searchFilters';
import { useAuthStore } from '@/stores/authStore';

// Current sprints first, then upcoming, then finished.
const SPRINT_ORDER: Record<string, number> = { started: 0, unstarted: 1, done: 2 };

/**
 * Names for filter values (teammates, tags, inboxes, labels, sprints, deal stages), loaded only
 * while `enabled` and only for the apps the member can use.
 */
export function useSearchFilterSources(workspaceId: string, enabled: boolean, modules: string[]): SearchFilterSources {
  const id = enabled ? workspaceId : '';
  const has = (module: string) => modules.includes(module);
  const userId = useAuthStore((state) => state.user?.id);
  const { data: tags = [] } = useSupportTags(has('support') ? id : '');
  const { data: mailboxes = [] } = useSupportMailboxes(has('support') ? id : '');
  const { data: members = [] } = useWorkspaceMembers(id);
  const { data: labels = [] } = useLabels(has('pm') ? id : '');
  const { data: sprints = [] } = useSprints(has('pm') ? id : '');
  const { data: pipelines = [] } = usePipelines(has('crm') ? id : '');

  return useMemo(() => ({
    tags,
    mailboxes,
    members: members.map((member) => ({ id: member.id, userId: member.user_id, name: member.full_name || member.email, me: member.user_id === userId })),
    labels,
    sprints: [...sprints]
      .map(({ sprint }) => sprint)
      .sort((a, b) => (SPRINT_ORDER[a.status] ?? 9) - (SPRINT_ORDER[b.status] ?? 9) || (b.start_date ?? '').localeCompare(a.start_date ?? ''))
      .map((sprint) => ({ id: sprint.id, name: sprint.name })),
    // Stage names repeat across pipelines, so name the pipeline when there are several.
    stages: pipelines.flatMap((pipeline) => (pipeline.stages ?? []).map((stage) => ({
      id: stage.id,
      name: pipelines.length > 1 ? `${pipeline.name} · ${stage.name}` : stage.name,
    }))),
  }), [tags, mailboxes, members, labels, sprints, pipelines, userId]);
}
