import type { DockChat, DockResult, DockRunSummary } from '@/lib/dockTypes';
import type { AgentRunPauseReason, AgentRunStatus } from '@/lib/pmTypes';
import { dockAttentionKind, dockChatDisplayTitle, dockRunSubtitle, dockRunTitle } from './dockPresentation';

export const sessionGroups = {
  needs_you: 'Needs you',
  working: 'Working',
  done: 'Done',
  idle: 'Idle',
} as const;

export type SessionGroup = keyof typeof sessionGroups;
export type SessionFilter = 'all' | 'chats' | 'agents';

interface SessionState {
  group: SessionGroup;
  badge?: 'Reply' | 'Approval' | 'Sign in' | 'Queued' | 'Paused' | 'Blocked' | 'Failed' | 'Cancelled';
}

export function sessionState(
  status?: AgentRunStatus | null,
  pause?: AgentRunPauseReason | null,
  result?: DockResult,
  attention?: DockRunSummary['attention_kind'],
): SessionState {
  if (!status) return { group: 'idle' };
  const request = dockAttentionKind(status, pause ?? 'none', attention);
  if (request) return { group: 'needs_you', badge: request === 'approval' ? 'Approval' : request === 'authentication' ? 'Sign in' : 'Reply' };
  if (status === 'queued') return { group: 'working', badge: 'Queued' };
  if (status === 'running') return { group: 'working' };
  if (status === 'failed') return { group: 'idle', badge: 'Failed' };
  if (status === 'cancelled') return { group: 'idle', badge: 'Cancelled' };
  if (result?.blocked) return { group: 'idle', badge: 'Blocked' };
  if (status === 'paused' && pause !== 'awaiting_user_message') return { group: 'idle', badge: 'Paused' };
  return { group: result?.unseen ? 'done' : 'idle' };
}

export interface DockSession extends SessionState {
  id: string;
  kind: 'chat' | 'run';
  chat?: DockChat;
  subtitle?: string;
  title: string;
  time: string;
  pinned: boolean;
}

interface RosterData {
  chats: DockChat[];
  runs: DockRunSummary[];
  pinnedChatIds?: string[];
  pinnedRunIds?: string[];
}

export function groupDockSessions({ chats, runs, pinnedChatIds, pinnedRunIds }: RosterData, filter: SessionFilter) {
  const groups: Record<SessionGroup, DockSession[]> = { needs_you: [], working: [], done: [], idle: [] };
  const chatIds = new Set<string>();
  const runIds = new Set<string>();
  if (filter !== 'agents') {
    for (const chat of chats) {
      if (chatIds.has(chat.id)) continue;
      chatIds.add(chat.id);
      if (chat.active_run_id) runIds.add(chat.active_run_id);
      const state = sessionState(chat.active_run_status, chat.active_run_pause_reason, chat.result);
      groups[state.group].push({
        ...state, kind: 'chat', id: chat.id, chat, title: dockChatDisplayTitle(chat),
        time: chat.result?.at ?? chat.last_message_at ?? chat.updated_at ?? chat.created_at,
        pinned: !!pinnedChatIds?.includes(chat.id),
      });
    }
  }
  for (const summary of runs) {
    const { run } = summary;
    if (runIds.has(run.id)) continue;
    runIds.add(run.id);
    const chatId = run.dock_chat_id;
    // Active conversations can be older than the current page of chat history.
    // The run endpoint already scopes these to the viewer and current backing run.
    if (chatId && (filter === 'agents' || chatIds.has(chatId))) continue;
    if (!chatId && filter === 'chats') continue;
    const state = sessionState(run.status, run.pause_reason, summary.result, summary.attention_kind);
    if (chatId) {
      if (state.group !== 'working' && state.group !== 'needs_you') continue;
      chatIds.add(chatId);
    }
    groups[state.group].push({
      ...state, kind: chatId ? 'chat' : 'run', id: chatId || run.id,
      subtitle: chatId ? undefined : dockRunSubtitle(summary),
      title: dockRunTitle(summary), time: summary.result?.at ?? summary.last_activity_at,
      pinned: !!(chatId ? pinnedChatIds?.includes(chatId) : pinnedRunIds?.includes(run.id)),
    });
  }
  for (const rows of Object.values(groups)) {
    rows.sort((a, b) => Number(b.pinned) - Number(a.pinned) || Date.parse(b.time) - Date.parse(a.time));
  }
  return groups;
}
