import { slackService } from './services/slackService'

type ReplyFlow = { workspaceId: string; slug?: string; paired?: boolean; note?: boolean }
const storageKey = 'slack-task-replies'

export async function beginSlackTaskReplies(flow: ReplyFlow) {
  const { url } = await slackService.authorizeTaskReplies(flow.workspaceId)
  const target = new URL(url)
  const state = target.searchParams.get('state')
  if (target.origin !== 'https://slack.com' || !state?.startsWith('reply-')) {
    throw new Error('Could not start Slack authorization.')
  }
  sessionStorage.setItem(storageKey, JSON.stringify({ ...flow, state }))
  window.location.assign(target.href)
}

export function pairedMessage(note?: boolean) {
  return note
    ? 'Account linked. Helpin will save your original note. You can return to Slack.'
    : 'Account linked. Return to Slack and repeat your request.'
}

export async function finishSlackTaskReplies(params: URLSearchParams) {
  const pending: (ReplyFlow & { state: string }) | null = JSON.parse(sessionStorage.getItem(storageKey) || 'null')
  const state = params.get('state')
  if (!pending?.workspaceId || !state || pending.state !== state) {
    throw new Error('This Slack request expired. Start again in Notifications → Workspace.')
  }
  sessionStorage.removeItem(storageKey)
  const code = params.get('code')
  const linked = pending.paired ? pairedMessage(pending.note) + ' ' : ''
  if (params.get('error') || !code) return linked + 'Slack posting permission was not granted. Your existing settings are unchanged.'
  try {
    await slackService.completeTaskReplies(pending.workspaceId, code, state)
  } catch {
    return linked + 'Couldn’t authorize replies. Check that you selected the Slack workspace and account linked to Helpin, then try again in Notifications → Workspace.'
  }
  if (pending.slug) {
    window.location.replace('/w/' + encodeURIComponent(pending.slug) + '/settings/notifications?slack=task-replies')
  }
  return linked + 'Your replies in two-way synced task discussions will appear under your Slack name.'
}
