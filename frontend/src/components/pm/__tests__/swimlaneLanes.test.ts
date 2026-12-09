import { describe, expect, it } from 'vitest';
import { buildSwimlanes, gridDragId, gridDropId, parseGridDragId, parseGridDropId } from '../swimlaneLanes';

const cell = (group: string, column: string, taskCount: number, points = 0, epicName?: string) => ({
  group,
  column,
  tasks: taskCount ? [{ id: `${group}-${column}`, epic_name: epicName }] : [],
  task_count: taskCount,
  point_total: points,
  has_more: false,
}) as never;

const members = [
  { id: 'm-zoe', display_name: 'Zoe', status: 'active' },
  { id: 'm-ada', display_name: 'Ada', status: 'active' },
  { id: 'm-old', display_name: 'Old', status: 'deactivated' },
] as never;
const noSources = { members: [], epics: [], sprints: [] };
const opts = { showEmpty: false, doneColumns: new Set(['done']) };

describe('buildSwimlanes', () => {
  it('orders priority lanes from urgent down, with no priority last', () => {
    const lanes = buildSwimlanes([cell('none', 'todo', 1), cell('low', 'todo', 1), cell('urgent', 'todo', 1)], 'priority', noSources, opts);
    expect(lanes.map((lane) => lane.label)).toEqual(['Urgent', 'Low', 'No priority']);
  });

  it('sorts member lanes by name and keeps Unassigned last', () => {
    const lanes = buildSwimlanes([cell('', 'todo', 1), cell('m-zoe', 'todo', 1), cell('m-ada', 'todo', 1)], 'owner', { ...noSources, members }, opts);
    expect(lanes.map((lane) => lane.label)).toEqual(['Ada', 'Zoe', 'Unassigned']);
  });

  it('adds empty lanes for active members only when asked', () => {
    const lanes = buildSwimlanes([cell('m-zoe', 'todo', 1)], 'owner', { ...noSources, members }, { ...opts, showEmpty: true });
    expect(lanes.map((lane) => lane.key)).toEqual(['m-ada', 'm-zoe', '']);
  });

  it('sums counts and points, and counts done columns as completed points', () => {
    const [lane] = buildSwimlanes([cell('high', 'todo', 2, 5), cell('high', 'done', 1, 3)], 'priority', noSources, opts);
    expect(lane).toEqual(expect.objectContaining({ taskCount: 3, pointTotal: 8, completedPoints: 3 }));
  });

  it('orders epic lanes by position and falls back to the task epic name', () => {
    const epics = [
      { epic: { id: 'e-2', name: 'Second', position: 2, archived: false } },
      { epic: { id: 'e-1', name: 'First', position: 1, archived: false } },
    ] as never;
    const lanes = buildSwimlanes([cell('e-2', 'todo', 1), cell('e-1', 'todo', 1), cell('e-gone', 'todo', 1, 0, 'Archived epic'), cell('', 'todo', 1)], 'epic', { ...noSources, epics }, opts);
    expect(lanes.map((lane) => lane.label)).toEqual(['First', 'Second', 'Archived epic', 'No epic']);
  });

  it('puts active sprints before upcoming and completed ones', () => {
    const sprints = [
      { sprint: { id: 's-done', name: 'Done', status: 'done', start_date: '2026-11-01', archived: false } },
      { sprint: { id: 's-next', name: 'Next', status: 'unstarted', start_date: '2026-12-20', archived: false } },
      { sprint: { id: 's-now', name: 'Now', status: 'started', start_date: '2026-12-06', archived: false } },
    ] as never;
    const lanes = buildSwimlanes([cell('s-done', 'todo', 1), cell('s-next', 'todo', 1), cell('s-now', 'todo', 1)], 'sprint', { ...noSources, sprints }, opts);
    expect(lanes.map((lane) => lane.label)).toEqual(['Now', 'Next', 'Done']);
  });
});

describe('grid ids', () => {
  it('round-trips drag and drop ids, including the empty lane', () => {
    expect(parseGridDragId(gridDragId('m-ada', 'task-1'))).toEqual({ lane: 'm-ada', taskId: 'task-1' });
    expect(parseGridDragId(gridDragId('', 'task-1'))).toEqual({ lane: '', taskId: 'task-1' });
    expect(parseGridDropId(gridDropId('', 'state-1'))).toEqual({ lane: '', stateId: 'state-1' });
    expect(parseGridDropId('state-1')).toBeNull();
    expect(parseGridDragId('task-1')).toBeNull();
  });
});
