import { isDeactivatedMember } from '@/lib/assignableMembers';
import { TASK_TYPE_CONFIG } from '@/lib/pmConstants';
import type { Task } from '@/lib/pmTypes';
import type { AssignableMember } from '@/lib/types';

export const TASK_LIST_FILTER_ALL = '__all__';
export const TASK_LIST_FILTER_UNASSIGNED = '__unassigned__';

export type LocalTaskFilterKey =
  | 'owner'
  | 'requester'
  | 'state'
  | 'task_type'
  | 'priority'
  | 'severity'
  | 'label'
  | 'sprint'
  | 'blocked'
  | 'blocking';

export type LocalTaskFilterValues = Record<LocalTaskFilterKey, string>;

export function applyTaskListInlinePatch(tasks: Task[], taskId: string, patch: Partial<Task>): Task[] {
  return tasks.map((task) => (task.id === taskId ? { ...task, ...patch } : task));
}

export function mergeTaskListInlineUpdate(tasks: Task[], updatedTask: Task): Task[] {
  return tasks.map((task) => (task.id === updatedTask.id ? { ...task, ...updatedTask } : task));
}

export function filterTaskListLocalTasks(
  tasks: Task[],
  {
    filters,
    query,
    ownerNameMap,
    members = [],
    sprintNameMap,
    stateNameMap,
  }: {
    filters: LocalTaskFilterValues;
    query: string;
    members?: AssignableMember[];
    ownerNameMap: Map<string, string>;
    sprintNameMap: Map<string, string>;
    stateNameMap: Map<string, string>;
  },
): Task[] {
  const normalizedQuery = query.trim().toLowerCase();
  const former = new Set(members.filter(isDeactivatedMember).map(member => member.id));
  const matchesOwner = (owners: string[]) => {
    switch (filters.owner) {
      case TASK_LIST_FILTER_ALL: return true;
      case TASK_LIST_FILTER_UNASSIGNED: return owners.length === 0;
      case 'no_active_owner': return owners.every(id => former.has(id));
      case 'has_deactivated_owner': return owners.some(id => former.has(id));
      default: return owners.includes(filters.owner);
    }
  };
  return tasks.filter((task) => {
    if (!matchesOwner(task.owner_member_ids ?? [])) return false;
    if (filters.requester !== TASK_LIST_FILTER_ALL && task.requester_member_id !== filters.requester) return false;
    if (filters.state !== TASK_LIST_FILTER_ALL && task.workflow_state_id !== filters.state) return false;
    if (filters.task_type !== TASK_LIST_FILTER_ALL && task.task_type !== filters.task_type) return false;
    if (filters.priority !== TASK_LIST_FILTER_ALL && task.priority !== filters.priority) return false;
    if (filters.severity !== TASK_LIST_FILTER_ALL && task.severity !== filters.severity) return false;
    if (filters.label !== TASK_LIST_FILTER_ALL && !(task.labels ?? []).some((label) => label.id === filters.label)) return false;
    if (filters.sprint !== TASK_LIST_FILTER_ALL && task.sprint_id !== filters.sprint) return false;
    if (filters.blocked !== TASK_LIST_FILTER_ALL && String(task.blocked || task.is_blocked_by_task) !== filters.blocked) return false;
    if (filters.blocking !== TASK_LIST_FILTER_ALL && String(task.is_blocking_other_task) !== filters.blocking) return false;

    if (!normalizedQuery) return true;

    const ownerNames = (task.owner_member_ids ?? []).map((id) => ownerNameMap.get(id) ?? '');
    const labels = task.labels?.map((label) => label.name) ?? [];
    const searchableText = [
      task.display_id,
      task.task_key,
      task.name,
      TASK_TYPE_CONFIG[task.task_type]?.label,
      stateNameMap.get(task.workflow_state_id),
      task.sprint_id ? sprintNameMap.get(task.sprint_id) : '',
      ...ownerNames,
      ...labels,
    ].filter(Boolean).join(' ').toLowerCase();

    return searchableText.includes(normalizedQuery);
  });
}
