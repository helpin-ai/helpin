import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { slackService, type SlackNotificationPreferences } from '@/lib/services/slackService'
import { useAuthStore } from '@/stores/authStore'
import { beginSlackTaskReplies } from '@/lib/slackTaskReplyAuthorization'

export function useSlackMemberSettings(workspaceId: string, enabled = true) {
  const userId = useAuthStore(state => state.user?.id)
  const key = ['slack', workspaceId, 'notifications', userId] as const
  const settings = useQuery({
    queryKey: key,
    queryFn: () => slackService.notificationPreferences(workspaceId),
    enabled: enabled && Boolean(workspaceId && userId),
    refetchOnWindowFocus: 'always',
  })
  return { key, settings }
}

export function useSlackNotificationSettings(workspaceId: string) {
  const { key, settings } = useSlackMemberSettings(workspaceId)
  const client = useQueryClient()
  const posting = useMutation({
    mutationFn: async ({ slug, disable }: { slug: string; disable: boolean }) => {
      if (!disable) return beginSlackTaskReplies({ workspaceId, slug })
      await slackService.disablePersonalTaskReplies(workspaceId)
      client.setQueryData<SlackNotificationPreferences>(key, previous => previous
        ? { ...previous, task_replies_as_user: false } : previous)
    },
    onError: () => toast.error('Couldn’t change how Slack replies are posted. Try again.'),
  })
  const save = useMutation({
    mutationFn: ({ row, enabled }: { row: string; enabled: boolean }) =>
      slackService.updateNotificationPreferences(workspaceId, { categories: { [row]: enabled } }),
    onSuccess: (_, { row, enabled }) => {
      client.setQueryData<SlackNotificationPreferences>(key, previous => previous
        ? { ...previous, categories: { ...previous.categories, [row]: enabled } } : previous)
    },
    onError: () => {
      toast.error('Couldn’t save your Slack notification preference.')
      void client.invalidateQueries({ queryKey: key })
    },
  })
  return { settings, save, posting }
}
