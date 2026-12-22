import { useQuery } from '@tanstack/react-query'
import { slackService } from '@/lib/services/slackService'

export function useTaskSlackThreads(workspaceId: string, taskId: string, refresh = false) {
  return useQuery({
    queryKey: ['pm', workspaceId, 'tasks', taskId, 'slack-threads'],
    queryFn: () => slackService.taskThreads(workspaceId, taskId),
    enabled: Boolean(workspaceId && taskId),
    staleTime: 30_000,
    refetchInterval: query => {
      if (!refresh || !query.state.data?.connected) return false
      return 60_000
    },
  })
}
