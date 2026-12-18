import type { ConversationStatus, ConversationPriority } from '@/lib/pmTypes';

export const STATUS_COLORS: Record<ConversationStatus, string> = {
  open: 'bg-blue-100 text-blue-700',
  waiting_on_customer: 'bg-amber-100 text-amber-800 dark:bg-amber-400/20 dark:text-amber-300',
  waiting_on_team: 'bg-indigo-100 text-indigo-800 dark:bg-indigo-400/20 dark:text-indigo-300',
  resolved: 'bg-green-100 text-green-700',
  spam: 'bg-red-100 text-red-600 dark:bg-red-950/50 dark:text-red-400',
};

export const STATUS_LABELS: Record<ConversationStatus, string> = {
  open: 'Open',
  waiting_on_customer: 'Waiting on customer',
  waiting_on_team: 'Waiting on team',
  resolved: 'Resolved',
  spam: 'Spam',
};

export const PRIORITY_COLORS: Record<ConversationPriority, string> = {
  low: 'bg-gray-100 text-gray-600',
  medium: 'bg-blue-100 text-blue-700',
  high: 'bg-amber-100 text-amber-700',
  urgent: 'bg-red-100 text-red-700',
};

export const PRIORITY_LABELS: Record<ConversationPriority, string> = {
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  urgent: 'Urgent',
};
