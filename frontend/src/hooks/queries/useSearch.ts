import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { searchService, type WorkspaceSearchEntityType } from '@/lib/services/searchService'
import { queryKeys } from '@/lib/queryKeys'
import { unwrap } from '@/lib/queryUtils'

export function useSearch(wsId: string, query: string) {
  return useQuery({
    queryKey: queryKeys.pm.search(wsId, query),
    queryFn: async () => unwrap(await searchService.search(wsId, query)),
    enabled: !!wsId && query.length >= 2,
    staleTime: 10_000,
  })
}

/** Cross-app search for the results page. */
export function useWorkspaceSearch(
  wsId: string,
  params: { q: string; types: WorkspaceSearchEntityType[]; limit: number; offset?: number; perType?: number },
  enabled = true,
) {
  return useQuery({
    queryKey: queryKeys.pm.workspaceSearch(wsId, params),
    queryFn: async ({ signal }) => unwrap(await searchService.searchWorkspace(wsId, params, { signal })),
    enabled: enabled && !!wsId && params.q.trim().length > 0 && params.types.length > 0,
    placeholderData: keepPreviousData,
    staleTime: 10_000,
  })
}
