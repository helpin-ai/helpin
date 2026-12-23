import { describe, expect, it } from 'vitest';
import type { DockChat, DockRunSummary } from '@/lib/dockTypes';
import { groupDockSessions, sessionState } from '../dockSessions';

const unread = { id: 'answer', at: '2026-09-10T12:05:00Z', unseen: true };
const chat = { id: 'chat', title: 'Release notes', active_run_id: 'backing', updated_at: '2026-09-10T12:04:00Z' } as DockChat;
const run = { run: { id: 'run', target_type: 'workspace', status: 'running' }, agent: { name: 'Research' }, last_activity_at: '2026-09-10T12:06:00Z' } as DockRunSummary;

describe('Ask Agent sessions', () => {
  it.each([
    ['human_input', 'Reply'], ['human_approval', 'Approval'], ['authentication', 'Sign in'],
  ] as const)('keeps %s in Needs you even if an earlier answer was unread', (reason, badge) => {
    expect(sessionState('paused', reason, unread)).toEqual({ group: 'needs_you', badge });
    expect(sessionState('paused', reason)).toEqual({ group: 'needs_you', badge });
  });

  it('distinguishes a delivered answer from waiting, a pause, a blocker, and an unsuccessful run', () => {
    expect(sessionState('paused', 'awaiting_user_message')).toEqual({ group: 'idle' });
    expect(sessionState('paused', 'awaiting_user_message', unread)).toEqual({ group: 'done' });
    expect(sessionState('completed', 'none', unread)).toEqual({ group: 'done' });
    expect(sessionState('completed', 'none', { ...unread, unseen: false })).toEqual({ group: 'idle' });
    expect(sessionState('paused', 'awaiting_user_message', { ...unread, blocked: true })).toEqual({ group: 'idle', badge: 'Blocked' });
    expect(sessionState('paused', 'manual', unread)).toEqual({ group: 'idle', badge: 'Paused' });
    expect(sessionState('failed', 'none', unread)).toEqual({ group: 'idle', badge: 'Failed' });
    expect(sessionState('cancelled', 'none', unread)).toEqual({ group: 'idle', badge: 'Cancelled' });
    expect(sessionState('queued', 'none', unread)).toEqual({ group: 'working', badge: 'Queued' });
    expect(sessionState('running', 'none', unread)).toEqual({ group: 'working' });
  });

  it('sorts mixed sessions by pin and time without duplicating linked chat runs or pins', () => {
    const linked = { ...run, run: { ...run.run, id: 'backing', dock_chat_id: chat.id } };
    const roster = {
      chats: [{ ...chat, active_run_status: 'running' as const }, { ...chat, id: 'older', active_run_id: 'older-run', active_run_status: 'running' as const }],
      runs: [run, linked, run], pinnedChatIds: [chat.id],
    };
    expect(groupDockSessions(roster, 'all').working.map(row => row.id)).toEqual(['chat', 'run', 'older']);
    expect(groupDockSessions(roster, 'agents').working.map(row => row.id)).toEqual(['run']);
    expect(groupDockSessions(roster, 'chats').working.map(row => row.id)).toEqual(['chat', 'older']);
    expect(groupDockSessions({ chats: [], runs: [linked] }, 'chats').working[0]).toMatchObject({ kind: 'chat', id: chat.id });
  });
});
