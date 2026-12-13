import { clsx, type ClassValue } from "clsx"
import { extendTailwindMerge } from "tailwind-merge"
import { format, parseISO, differenceInMinutes, differenceInHours, differenceInDays, isThisYear } from "date-fns"

const twMerge = extendTailwindMerge({
  extend: {
    classGroups: {
      'font-size': ['text-ui', 'text-table', 'text-body', 'text-article', 'text-dropdown'],
    },
  },
})

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export { getInitials } from './initials';

/**
 * Smart relative/absolute time formatting.
 * - < 1 min: "Just now"
 * - < 60 min: "Xm ago"
 * - < 24 hours: "Xh ago"
 * - < 30 days: "X days ago"
 * - Same year: "Mar 8, 2:30 PM"
 * - Older: "Mar 8, 2025"
 */
/**
 * Truncate a string to `max` visible characters, appending an ellipsis.
 * Uses `Array.from` so emoji and multi-byte characters count as one.
 */
export function truncateText(value: string, max: number): string {
  const chars = Array.from(value);
  if (chars.length <= max) return value;
  return chars.slice(0, max).join('').trimEnd() + '…';
}

export function timeAgo(isoOrDate: string | Date): string {
  const date = typeof isoOrDate === 'string' ? parseISO(isoOrDate) : isoOrDate;
  const now = new Date();
  const mins = differenceInMinutes(now, date);
  if (mins < 1) return 'Just now';
  if (mins < 60) return `${mins}m ago`;
  const hours = differenceInHours(now, date);
  if (hours < 24) return `${hours}h ago`;
  const days = differenceInDays(now, date);
  if (days < 30) return `${days} ${days === 1 ? 'day' : 'days'} ago`;
  if (isThisYear(date)) return format(date, 'MMM d, h:mm a');
  return format(date, 'MMM d, yyyy');
}

/** A plain left click; Cmd, Ctrl, Shift, Alt and middle clicks keep a link's own behavior. */
export function isPlainLeftClick(event: { button: number; metaKey: boolean; ctrlKey: boolean; shiftKey: boolean; altKey: boolean }): boolean {
  return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey
}
