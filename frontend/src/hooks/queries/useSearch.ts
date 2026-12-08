import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { searchService, type WorkspaceSearchEntityType } from '@/lib/services/searchService'
import { searchFilteredGroup } from '@/lib/searchFilterQueries'
import { serializeSearchFilters, type SearchFilter, type SearchFilterGroup } from '@/lib/searchFilters'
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

/** Exact result counts per type for the results page rail. */
export function useWorkspaceSearchCounts(wsId: string, params: { q: string; types: WorkspaceSearchEntityType[] }) {
  return useQuery({
    queryKey: queryKeys.pm.workspaceSearchCounts(wsId, params),
    queryFn: async ({ signal }) => unwrap(await searchService.countWorkspace(wsId, params, { signal })),
    enabled: !!wsId && params.q.trim().length > 0 && params.types.length > 0,
    placeholderData: keepPreviousData,
    staleTime: 10_000,
  })
}

/** One page of a filtered search, from the app's own list, with its exact total. */
export function useFilteredSearch(wsId: string, group: SearchFilterGroup, q: string, filters: SearchFilter[], page: number, perPage: number) {
  const serialized = serializeSearchFilters(filters) ?? ''
  return useQuery({
    queryKey: queryKeys.pm.filteredSearch(wsId, { group, q, filters: serialized, page, perPage }),
    queryFn: () => searchFilteredGroup(wsId, group, q, filters, { page, perPage }),
    enabled: !!wsId && (q.trim().length > 0 || filters.length > 0),
    placeholderData: keepPreviousData,
    staleTime: 10_000,
  })
}
