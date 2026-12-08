import type { CSSProperties } from 'react';
import { tintBg, tintBorder } from './supportTagColorStyle';

/**
 * Pure visual helpers for a support conversation row.
 *
 * Extracted from ConversationRow.tsx so the SAME rules can be reused by other
 * surfaces (e.g. the mobile app's conversation cell) without pulling in
 * ConversationRow's React/store/icon dependencies. ConversationRow re-exports
 * these for backwards compatibility. Keep this file free of React component,
 * store, and icon imports — type-only imports are fine.
 */

/** Prefix the backend uses on `last_message` when the latest activity is an internal note. */
export const NOTE_PREFIX = 'Note: ';

/** True when a conversation's last message is an internal note preview. */
export function isNotePreview(text: string | null | undefined): boolean {
  return !!text && text.startsWith(NOTE_PREFIX);
}

/** The note text with the `Note: ` prefix removed (returns input unchanged if not a note). */
export function stripNotePrefix(text: string): string {
  return text.startsWith(NOTE_PREFIX) ? text.slice(NOTE_PREFIX.length) : text;
}

export type ConversationRowVisualState = {
  isUnread: boolean;
  needsTeamAction: boolean;
  usesUnreadTypography: boolean;
  usesSelectionBar: boolean;
};

/**
 * Derives the row's visual state from a conversation. Structurally typed (not
 * tied to a specific SupportConversation union) so both web and mobile
 * conversation objects satisfy it.
 */
export function getConversationRowVisualState(
  conversation: {
    unread_count?: number | null;
    awaiting_reply?: boolean;
    customer_awaiting_response?: boolean;
    status: string;
  },
  isSelected = false,
): ConversationRowVisualState {
  const isUnread = (conversation.unread_count ?? 0) > 0;
  const customerAwaitingResponse = conversation.customer_awaiting_response ?? conversation.awaiting_reply ?? false;
  const needsTeamAction = conversation.status === 'open' && customerAwaitingResponse;
  return {
    isUnread,
    needsTeamAction,
    usesUnreadTypography: isUnread,
    usesSelectionBar: isSelected,
  };
}

export function getVisibleSupportTagCount(tagWidths: number[], availableWidth: number, gap = 4) {
  if (tagWidths.length === 0) return 0;
  if (availableWidth <= 0) return tagWidths.length;

  let usedWidth = 0;
  let visibleCount = 0;
  for (const width of tagWidths) {
    const nextWidth = usedWidth + (visibleCount > 0 ? gap : 0) + Math.max(0, width);
    if (nextWidth > availableWidth + 0.5) break;
    usedWidth = nextWidth;
    visibleCount += 1;
  }

  return visibleCount > 0 ? visibleCount : 1;
}

/** Tag pill colours for the mobile app, which cannot load the web TagChip: a tint fill and border. */
export function getSupportTagPillStyle(color: string | null | undefined): CSSProperties {
  return { backgroundColor: tintBg(color) ?? 'var(--muted)', borderColor: tintBorder(color) ?? 'var(--border)' };
}
