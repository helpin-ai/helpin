import { useCallback } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { workspacesService } from '@/lib/services/workspacesService'
import { queryKeys } from '@/lib/queryKeys'
import { unwrap } from '@/lib/queryUtils'
import { useRealtimeFallbackPolling } from '@/hooks/useRealtimeFallbackPolling'
import type { Workspace, WorkspaceMemberPresenceStatus } from '@/lib/types'

export function useWorkspaces(organizationId?: string) {
  // The switcher needs every workspace available to the signed-in user.
  // Keep the full list in the cache and scope only this observer's result.
  const select = useCallback(
    (workspaces: Workspace[]) =>
      organizationId ? workspaces.filter(ws => ws.organization_id === organizationId) : workspaces,
    [organizationId],
  )
  return useQuery({
    queryKey: queryKeys.workspaces.all(),
    queryFn: async () => unwrap(await workspacesService.list()),
    select,
    staleTime: 60_000,
  })
}

export function useWorkspaceBySlug(slug: string) {
  return useQuery({
    queryKey: queryKeys.workspaces.bySlug(slug),
    queryFn: async () => unwrap(await workspacesService.getBySlug(slug)),
    enabled: !!slug,
    staleTime: 60_000,
  })
}

export function useWorkspaceMembers(wsId: string) {
  return useQuery({
    queryKey: queryKeys.workspaces.members(wsId),
    queryFn: async () => unwrap(await workspacesService.listMembers(wsId)),
    enabled: !!wsId,
  })
}

export function useWorkspaceMemberPresenceMap(wsId: string, enabled = true) {
  const polling = useRealtimeFallbackPolling(!!wsId && enabled)
  return useQuery({
    queryKey: queryKeys.workspaces.memberPresence(wsId),
    queryFn: async (): Promise<WorkspaceMemberPresenceStatus[]> => unwrap(await workspacesService.listMemberPresence(wsId)),
    ...polling,
    staleTime: 15_000,
    select: (statuses) => new Map(statuses.map((status) => [status.user_id, status] as const)),
  })
}

export function useAssignableMembers(wsId: string) {
  return useQuery({
    queryKey: queryKeys.workspaces.assignableMembers(wsId),
    queryFn: async () => unwrap(await workspacesService.listAssignableMembers(wsId)),
    enabled: !!wsId,
  })
}

export function useCreateWorkspace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (data: { name: string; slug: string; workspace_key: string; organization_id: string; description?: string; website_url?: string; timezone?: string }) =>
      unwrap(await workspacesService.create(data)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
}

export function useUpdateWorkspace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ wsId, ...data }: { wsId: string; name?: string; slug?: string; website_url?: string }) =>
      unwrap(await workspacesService.update(wsId, data)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
}

export function useDeleteWorkspace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (wsId: string) => unwrap(await workspacesService.delete(wsId)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
}
