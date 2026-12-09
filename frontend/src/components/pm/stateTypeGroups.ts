import type { StateType } from '@/lib/pmTypes';

/** Category columns shared by the Tasks board and the CRM company tasks board. */
export const STATE_TYPE_GROUPS: Array<{ type: StateType; label: string }> = [
  { type: 'backlog', label: 'Backlog' },
  { type: 'unstarted', label: 'Not Started' },
  { type: 'started', label: 'In Progress' },
  { type: 'done', label: 'Completed' },
];
