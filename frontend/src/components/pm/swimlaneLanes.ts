import { formatAssignableMemberName } from '@/lib/assignableMembers';
import type { BoardGridLayout } from '@/stores/pmBoardStore';
import type { AssignableMember } from '@/lib/types';
import type { EpicWithStats, Priority, Severity, SprintWithStats, StateType, TaskBoardGridCell, TaskType, WorkflowState } from '@/lib/pmTypes';

/** A board column: one workflow state, or every state of one category. */
export interface BoardColumnDef {
  key: string;
  label: string;
  stateType: StateType;
  color?: string | null;
  states: WorkflowState[];
  taskCount: number;
  pointTotal: number;
}

/** Droppable id of one (lane, state) target. Lane keys and state ids never contain "|". */
const GRID_DROP_PREFIX = 'grid:';
export const gridDropId = (lane: string, stateId: string) => `${GRID_DROP_PREFIX}${lane}|${stateId}`;
/** Card drag ids carry their lane, because a multi-owner task sits in several lanes. */
export const gridDragId = (lane: string, taskId: string) => `${lane}::${taskId}`;

export function parseGridDragId(id: string): { lane: string; taskId: string } | null {
  const at = id.lastIndexOf('::');
  return at < 0 ? null : { lane: id.slice(0, at), taskId: id.slice(at + 2) };
}

export function parseGridDropId(id: string): { lane: string; stateId: string } | null {
  if (!id.startsWith(GRID_DROP_PREFIX)) return null;
  const [lane = '', stateId = ''] = id.slice(GRID_DROP_PREFIX.length).split('|');
  return stateId ? { lane, stateId } : null;
}

export interface BoardSwimlane {
  /** Lane value: member id, priority, epic id, …; "" for tasks without a value. */
  key: string;
  label: string;
  member?: AssignableMember;
  cells: Map<string, TaskBoardGridCell>;
  taskCount: number;
  pointTotal: number;
  completedPoints: number;
}

interface SwimlaneSources {
  members: AssignableMember[];
  epics: EpicWithStats[];
  sprints: SprintWithStats[];
}

const PRIORITY_ORDER: Priority[] = ['urgent', 'high', 'medium', 'low', 'none'];
const SEVERITY_ORDER: Severity[] = ['critical', 'major', 'minor', 'none'];
const TASK_TYPE_ORDER: TaskType[] = ['feature', 'bug', 'chore'];
const PRIORITY_LABELS: Record<Priority, string> = { urgent: 'Urgent', high: 'High', medium: 'Medium', low: 'Low', none: 'No priority' };
const SEVERITY_LABELS: Record<Severity, string> = { critical: 'Critical', major: 'Major', minor: 'Minor', none: 'No severity' };
const TASK_TYPE_LABELS: Record<TaskType, string> = { feature: 'Feature', bug: 'Bug', chore: 'Chore' };
const SPRINT_STATUS_ORDER = { started: 0, unstarted: 1, done: 2 } as const;
const EMPTY_LABELS: Record<BoardGridLayout['groupBy'], string> = {
  owner: 'Unassigned',
  epic: 'No epic',
  sprint: 'No sprint',
  priority: 'No priority',
  severity: 'No severity',
  task_type: 'No type',
};

/**
 * Turns grid cells into ordered swimlanes. Lanes without tasks are added only when
 * `showEmpty` is on: active members, every fixed value, and the known epics and sprints.
 * The "no value" lane always comes last.
 */
export function buildSwimlanes(
  cells: TaskBoardGridCell[],
  groupBy: BoardGridLayout['groupBy'],
  sources: SwimlaneSources,
  { showEmpty, doneColumns }: { showEmpty: boolean; doneColumns: Set<string> },
): BoardSwimlane[] {
  const lanes = new Map<string, BoardSwimlane>();
  const lane = (key: string) => {
    let found = lanes.get(key);
    if (!found) {
      found = { key, label: '', cells: new Map(), taskCount: 0, pointTotal: 0, completedPoints: 0 };
      lanes.set(key, found);
    }
    return found;
  };
  for (const cell of cells) {
    const target = lane(cell.group);
    target.cells.set(cell.column, cell);
    target.taskCount += cell.task_count;
    target.pointTotal += cell.point_total;
    if (doneColumns.has(cell.column)) target.completedPoints += cell.point_total;
  }
  if (showEmpty) {
    for (const key of emptyLaneKeys(groupBy, sources)) lane(key);
  }

  const memberById = new Map(sources.members.map((member) => [member.id, member]));
  const epicById = new Map(sources.epics.map(({ epic }) => [epic.id, epic]));
  const sprintById = new Map(sources.sprints.map(({ sprint }) => [sprint.id, sprint]));
  const firstTask = (l: BoardSwimlane) => [...l.cells.values()].find((cell) => cell.tasks.length > 0)?.tasks[0];

  for (const l of lanes.values()) {
    if (l.key === '') {
      l.label = EMPTY_LABELS[groupBy];
      continue;
    }
    switch (groupBy) {
      case 'owner':
        l.member = memberById.get(l.key);
        l.label = l.member ? formatAssignableMemberName(l.member) : 'Former member';
        break;
      case 'priority':
        l.label = PRIORITY_LABELS[l.key as Priority] ?? l.key;
        break;
      case 'severity':
        l.label = SEVERITY_LABELS[l.key as Severity] ?? l.key;
        break;
      case 'task_type':
        l.label = TASK_TYPE_LABELS[l.key as TaskType] ?? l.key;
        break;
      case 'epic':
        l.label = epicById.get(l.key)?.name ?? firstTask(l)?.epic_name ?? 'Unknown epic';
        break;
      case 'sprint':
        l.label = sprintById.get(l.key)?.name ?? firstTask(l)?.sprint_name ?? 'Unknown sprint';
        break;
    }
  }

  const rank = (key: string): [number, number | string] => {
    switch (groupBy) {
      case 'priority':
        return [PRIORITY_ORDER.indexOf(key as Priority), 0];
      case 'severity':
        return [SEVERITY_ORDER.indexOf(key as Severity), 0];
      case 'task_type':
        return [TASK_TYPE_ORDER.indexOf(key as TaskType), 0];
      case 'epic':
        return [epicById.get(key)?.position ?? Number.MAX_SAFE_INTEGER, 0];
      case 'sprint': {
        const sprint = sprintById.get(key);
        return [sprint ? SPRINT_STATUS_ORDER[sprint.status] : 3, sprint?.start_date ?? ''];
      }
      default:
        return [0, 0];
    }
  };
  return [...lanes.values()].sort((a, b) => {
    if ((a.key === '') !== (b.key === '')) return a.key === '' ? 1 : -1;
    const [a1, a2] = rank(a.key);
    const [b1, b2] = rank(b.key);
    if (a1 !== b1) return a1 - b1;
    if (a2 !== b2) return a2 < b2 ? -1 : 1;
    return a.label.localeCompare(b.label, undefined, { sensitivity: 'base' });
  });
}

function emptyLaneKeys(groupBy: BoardGridLayout['groupBy'], { members, epics, sprints }: SwimlaneSources): string[] {
  switch (groupBy) {
    case 'owner':
      return [...members.filter((member) => member.status === 'active').map((member) => member.id), ''];
    case 'priority':
      return PRIORITY_ORDER;
    case 'severity':
      return SEVERITY_ORDER;
    case 'task_type':
      return TASK_TYPE_ORDER;
    case 'epic':
      return [...epics.filter(({ epic }) => !epic.archived).map(({ epic }) => epic.id), ''];
    case 'sprint':
      return [...sprints.filter(({ sprint }) => !sprint.archived && sprint.status !== 'done').map(({ sprint }) => sprint.id), ''];
  }
}
