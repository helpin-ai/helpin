import { api } from '../api';

export interface SearchResult {
  id: string;
  name: string;
  type: string;
  display_id?: number;
  task_key?: string;
  team_id?: string;
  team_name?: string;
}

export interface SearchResponse {
  tasks: SearchResult[];
  epics: SearchResult[];
  sprints: SearchResult[];
  objectives: SearchResult[];
  members: SearchResult[];
  documents: SearchResult[];
}

export interface WorkspaceSearchItem {
  entity_type: WorkspaceSearchEntityType;
  id: string;
  key?: string;
  title: string;
  context?: string;
  matched_on?: string[];
}

export interface WorkspaceSearchResponse {
  results: WorkspaceSearchItem[];
  total: number;
  limit: number;
  offset: number;
  has_more: boolean;
  next_offset: number | null;
  searched_entity_types: WorkspaceSearchEntityType[];
}

export interface WorkspaceSearchCounts {
  counts: Partial<Record<WorkspaceSearchEntityType, number>>;
  /** Types whose count stopped at a ceiling; the real number is higher. */
  capped: WorkspaceSearchEntityType[];
}

export type WorkspaceSearchEntityType =
  | 'support_conversation'
  | 'task'
  | 'epic'
  | 'sprint'
  | 'objective'
  | 'document'
  | 'crm_contact'
  | 'crm_company'
  | 'crm_deal'
  | 'workspace_member';

const qs = (workspaceId: string) => `workspace_id=${encodeURIComponent(workspaceId)}`;

export const searchService = {
  search: (workspaceId: string, query: string, options?: RequestInit) =>
    api.get<SearchResponse>(`/search/?${qs(workspaceId)}&q=${encodeURIComponent(query)}`, options),
  /** Cross-app search (PM, docs, people, CRM, support); types the member cannot read are skipped. */
  searchWorkspace: (
    workspaceId: string,
    params: { q: string; types?: WorkspaceSearchEntityType[]; limit?: number; offset?: number; perType?: number },
    options?: RequestInit,
  ) => {
    const search = new URLSearchParams({ workspace_id: workspaceId, q: params.q });
    if (params.types?.length) search.set('types', params.types.join(','));
    if (params.limit) search.set('limit', String(params.limit));
    if (params.offset) search.set('offset', String(params.offset));
    if (params.perType) search.set('per_type', String(params.perType));
    return api.get<WorkspaceSearchResponse>(`/search/workspace?${search.toString()}`, options);
  },
  /** How many results each type has for the query, with the same matching and access as searchWorkspace. */
  countWorkspace: (workspaceId: string, params: { q: string; types?: WorkspaceSearchEntityType[] }, options?: RequestInit) => {
    const search = new URLSearchParams({ workspace_id: workspaceId, q: params.q });
    if (params.types?.length) search.set('types', params.types.join(','));
    return api.get<WorkspaceSearchCounts>(`/search/workspace/counts?${search.toString()}`, options);
  },
};
