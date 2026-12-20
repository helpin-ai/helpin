import { useSlackMemberSettings } from '@/hooks/queries/useSlackNotificationSettings'
import { useTaskSlackThreads } from '@/hooks/queries/useTaskSlackThreads'
import { slackChannelLabel } from '@/lib/supportChannels'
import { useWorkspaceStore } from '@/stores/workspaceStore'

export function SlackTaskReplySender({ workspaceId, taskId, commentId }: {
  workspaceId: string; taskId: string; commentId: string
}) {
  const { data } = useTaskSlackThreads(workspaceId, taskId)
  const thread = data?.threads.find(t => t.comment_id === commentId && t.project && t.mode === 'two_way')
  const { settings } = useSlackMemberSettings(workspaceId, Boolean(thread))
  const workspace = useWorkspaceStore(s => s.currentWorkspace)
  if (!thread || thread.can_send === false || !settings.data?.can_authorize_task_replies) return null
  const channel = slackChannelLabel(thread.channel)
  const personal = settings.data.task_replies_as_user
  return (
    <p className="text-xs text-quiet-text-secondary">
      {personal ? `Posting to ${channel} as you · via Helpin` : `The Helpin bot will post to ${channel} with your name.`}
      {workspace?.id === workspaceId && (
        <a className="ml-1 underline underline-offset-2" target="_blank" rel="noopener noreferrer"
          href={`/w/${encodeURIComponent(workspace.slug)}/settings/notifications?slack=task-replies`}>
          {personal ? 'Change' : 'Post as myself'}
        </a>
      )}
    </p>
  )
}
