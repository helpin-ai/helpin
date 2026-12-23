import { api } from '../api'
import { unwrap } from '../queryUtils'

export type SlackPurpose = 'support' | 'mixed' | 'pm' | 'inbox'
export interface SlackRoute {
  channel_id: string
  channel_name: string
  crm_company_id?: string | null
  purpose: SlackPurpose
  mailbox_ids?: string[]
  public_team_inboxes?: boolean
  mailbox_id: string | null
  team_id: string | null
  epic_id: string | null
}
export interface SlackNotificationPreferences {
  team_id?: string
  bot_user_id?: string
  linked: boolean
  task_replies_as_user?: boolean
  can_authorize_task_replies?: boolean
  categories?: Record<string, boolean>
  assignments: boolean
  mentions: boolean
}

export interface SlackSettings {
  configured: boolean
  connected?: boolean
  ai_enabled?: boolean
  workspace_name?: string
  routes: SlackRoute[] | null
}
export interface SlackChannel {
  id: string
  name: string
  is_private?: boolean
  is_pending_ext_shared?: boolean
  is_ext_shared: boolean
}

const path = (ws: string, suffix = '') =>
  `/slack/${suffix}?workspace_id=${encodeURIComponent(ws)}`
export type SlackSyncMode = 'linked' | 'import' | 'two_way'

export interface SlackTaskThread {
  id: string
  channel: string
  mode: SlackSyncMode
  permalink?: string
  comment_id?: string
  replies: number
  project: boolean
  can_send: boolean | null
}

type ThreadSettings = { mode: SlackSyncMode; permalink?: string; import_history?: boolean }

const taskThreadsPath = (ws: string, task: string, id?: string) =>
  `/pm/tasks/${encodeURIComponent(task)}/slack-threads${id ? '/' + encodeURIComponent(id) : ''}?workspace_id=${encodeURIComponent(ws)}`

export const slackService = {
  taskThreads: (ws: string, task: string) =>
    api.get<{ connected: boolean; threads: SlackTaskThread[] }>(taskThreadsPath(ws, task)).then(unwrap),
  saveTaskThread: (ws: string, task: string, settings: ThreadSettings, id?: string) => id
    ? api.patch(taskThreadsPath(ws, task, id), settings).then(unwrap)
    : api.post(taskThreadsPath(ws, task), settings).then(unwrap),
  disconnectTaskThread: (ws: string, task: string, id: string) =>
    api.del(taskThreadsPath(ws, task, id)).then(unwrap),
  notificationPreferences: (ws: string) =>
    api.get<SlackNotificationPreferences>(path(ws, 'notifications')).then(unwrap),
  updateNotificationPreferences: (ws: string, patch: Partial<Pick<SlackNotificationPreferences, 'categories' | 'assignments' | 'mentions'>>) =>
    api.patch(path(ws, 'notifications'), patch).then(unwrap),
  thread: (ws: string, id: string) => api.get<{permalink: string}>(`/support/inbox/conversations/${encodeURIComponent(id)}/slack-thread?workspace_id=${encodeURIComponent(ws)}`).then(unwrap),
  settings: (ws: string) => api.get<SlackSettings>(path(ws)).then(unwrap),
  channels: (ws: string) =>
    api.get<SlackChannel[]>(path(ws, 'channels')).then(unwrap),
  start: (ws: string) =>
    api.post<{ url: string }>(path(ws, 'install'), {}).then(unwrap),
  authorizeTaskReplies: (ws: string) =>
    api.post<{ url: string }>(path(ws, 'task-replies/authorize'), {}).then(unwrap),
  completeTaskReplies: (ws: string, code: string, state: string) =>
    api.post(path(ws, 'task-replies/complete'), { code, state }).then(unwrap),
  disablePersonalTaskReplies: (ws: string) =>
    api.del(path(ws, 'task-replies')).then(unwrap),
  complete: (ws: string, code: string, state: string) =>
    api.post(path(ws, 'complete'), { code, state }).then(unwrap),
  link: (ws: string, token: string) =>
    api.post(path(ws, 'link'), { token }).then(unwrap),
  save: (ws: string, route: SlackRoute & { create_only?: boolean }) =>
    api.put(path(ws, 'routes'), route).then(unwrap),
  remove: (ws: string, id: string) =>
    api.del(path(ws, 'routes/' + encodeURIComponent(id))).then(unwrap),
  setAI: (ws: string, enabled: boolean) =>
    api.patch(path(ws), { enabled }).then(unwrap),
  disconnect: (ws: string) => api.del(path(ws)).then(unwrap),
}
