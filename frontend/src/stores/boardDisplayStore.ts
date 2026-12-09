import { create } from 'zustand';
import type { TaskListGroupByOption } from '@/components/pm/task-detail/taskListGrouping';

export const DISPLAY_PROPERTY_LABELS = {
  task_id: 'ID',
  task_type: 'Task Type',
  priority: 'Priority',
  severity: 'Severity',
  agent: 'Agent',
  contacts: 'Contacts',
  companies: 'Companies',
  deals: 'Deals',
  support: 'Support',
  epic: 'Epic',
  labels: 'Labels',
  estimate: 'Estimate',
  due_date: 'Due Date',
  blocked: 'Blocked',
  assignee: 'Assignee',
  state: 'State',
  team: 'Team',
  sprint: 'Sprint',
  updated_at: 'Last Updated',
} as const;

/** Keys shown in the Kanban board display menu */
export const BOARD_PROPERTY_KEYS: DisplayPropertyKey[] = [
  'task_id', 'task_type', 'priority', 'severity', 'agent', 'epic', 'sprint', 'labels',
  'estimate', 'due_date', 'blocked', 'assignee',
];

/** Keys shown in the list view display menu */
export const LIST_PROPERTY_KEYS: DisplayPropertyKey[] = [
  'state', 'task_type', 'priority', 'severity', 'estimate',
  'assignee', 'team', 'epic', 'sprint', 'contacts', 'companies', 'deals', 'support', 'due_date', 'labels', 'updated_at',
];

export type DisplayPropertyKey = keyof typeof DISPLAY_PROPERTY_LABELS;

type DisplayProperties = Record<DisplayPropertyKey, boolean>;

const ALL_ON: DisplayProperties = {
  task_id: true,
  task_type: true,
  priority: true,
  severity: true,
  agent: true,
  contacts: false,
  companies: false,
  deals: false,
  support: false,
  epic: true,
  labels: true,
  estimate: true,
  due_date: true,
  blocked: true,
  assignee: true,
  state: true,
  team: true,
  sprint: true,
  updated_at: true,
};

const STORAGE_KEY = (wsId: string) => `pm_board_display_${wsId}`;

/** Board columns: one per workflow state, or one per state category. */
type BoardColumnsMode = 'state' | 'state_type';
/** Board swimlane field: the list view's group-by options without States. */
export type BoardSwimlaneField = Exclude<TaskListGroupByOption, 'workflow_state'>;

interface BoardLayout {
  properties: DisplayProperties;
  showEmptyColumns: boolean;
  columns: BoardColumnsMode;
  swimlanes: BoardSwimlaneField;
}

const SWIMLANE_VALUES: BoardSwimlaneField[] = ['none', 'owner', 'task_type', 'priority', 'severity', 'epic', 'sprint'];
const DEFAULT_LAYOUT: Omit<BoardLayout, 'properties'> = { showEmptyColumns: true, columns: 'state', swimlanes: 'none' };

/** Reads saved board settings. The old members board (`groupBy: 'members'`) becomes Members swimlanes. */
export function parseBoardLayout(raw: string | null): BoardLayout {
  try {
    if (raw) {
      const parsed = JSON.parse(raw);
      const swimlanes = SWIMLANE_VALUES.includes(parsed.swimlanes) ? parsed.swimlanes : parsed.groupBy === 'members' ? 'owner' : 'none';
      return {
        properties: { ...ALL_ON, ...parsed.properties },
        showEmptyColumns: parsed.showEmptyColumns ?? true,
        columns: parsed.columns === 'state_type' ? 'state_type' : 'state',
        swimlanes,
      };
    }
  } catch {
    // Unreadable settings fall back to the defaults below.
  }
  return { properties: { ...ALL_ON }, ...DEFAULT_LAYOUT };
}

function saveToStorage(workspaceId: string, layout: BoardLayout) {
  try {
    localStorage.setItem(STORAGE_KEY(workspaceId), JSON.stringify(layout));
  } catch {
    // Storage unavailable: settings last for this visit only.
  }
}

interface BoardDisplayState extends BoardLayout {
  workspaceId: string | null;
  init: (workspaceId: string) => void;
  toggleProperty: (key: DisplayPropertyKey) => void;
  toggleShowEmptyColumns: () => void;
  setColumns: (value: BoardColumnsMode) => void;
  setSwimlanes: (value: BoardSwimlaneField) => void;
}

export const useBoardDisplayStore = create<BoardDisplayState>((set, get) => {
  const update = (patch: Partial<BoardLayout>) => {
    set(patch);
    const { workspaceId, properties, showEmptyColumns, columns, swimlanes } = get();
    if (workspaceId) saveToStorage(workspaceId, { properties, showEmptyColumns, columns, swimlanes });
  };
  return {
    workspaceId: null,
    properties: { ...ALL_ON },
    ...DEFAULT_LAYOUT,

    init: (workspaceId) => {
      if (get().workspaceId === workspaceId) return;
      let raw: string | null = null;
      try {
        raw = localStorage.getItem(STORAGE_KEY(workspaceId));
      } catch {
        // Storage unavailable: use the defaults.
      }
      set({ workspaceId, ...parseBoardLayout(raw) });
    },
    toggleProperty: (key) => update({ properties: { ...get().properties, [key]: !get().properties[key] } }),
    toggleShowEmptyColumns: () => update({ showEmptyColumns: !get().showEmptyColumns }),
    setColumns: (columns) => update({ columns }),
    setSwimlanes: (swimlanes) => update({ swimlanes }),
  };
});
