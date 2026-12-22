import { api } from '../api'
import { unwrap, unwrapRequired } from '../queryUtils'
import type {
  CoverageSuggestionReview,
  SupportCoverageGapDetail,
  SupportCoverageGapListResponse,
} from '../supportCoverageTypes'

export type ImprovementView =
  | 'needs_action'
  | 'resolved'
  | 'ignored'
  | 'following'
export type ImprovementLocation = {
  replay?: 1
  view?: Exclude<ImprovementView, 'needs_action'>
  item?: string
  page?: number
  q?: string
  category?: string[]
  work?: string[]
  sort?: string
}
export const categories = {
  knowledge: 'Knowledge',
  bug: 'Bug',
  data: 'AI and account data',
  action: 'AI actions',
  policy: 'Policy',
  other: 'Other',
}
export const workStatuses = {
  review: 'Proposal ready',
  draft: 'Draft saved',
  unpublished_changes: 'Unpublished changes',
  published: 'Article published',
  task: 'Any linked task',
  backlog: 'Task in backlog',
  started: 'Task in progress',
  done: 'Task completed',
  none: 'No linked work',
}
export const sortOptions = {
  priority: 'Priority',
  newest: 'Most recent',
  oldest: 'Oldest first',
  alpha: 'Title A–Z',
}
export function improvementOptions(
  input: unknown,
  choices: Record<string, string>,
) {
  const keys = (Array.isArray(input) ? input : [input]).filter(
    (v): v is string => typeof v === 'string' && Object.hasOwn(choices, v),
  )
  return keys.length ? [...new Set(keys)] : undefined
}
export type ImprovementListResponse = SupportCoverageGapListResponse & {
  counts?: Record<string, number>
}
export type FollowDecision = 'watch' | 'kept_answer'
export const improvementPageSize = 20

export type RebuildAction =
  | 'start'
  | 'discard'
  | 'resume'
  | 'refresh'
  | 'apply'
  | 'undo'
export type RebuildRun = {
  id: string
  generation: number
  status:
    | 'queued'
    | 'analyzing'
    | 'reconciling'
    | 'ready'
    | 'failed'
    | 'applied'
  total: number
  processed: number
  excluded: number
  groups: number
  compared: number
  added: number
  retired: number
  preserved: number
  failure?: string
  updated_at: string
}
export type RebuildPreview = {
  outdated?: boolean
  run: RebuildRun | null
  items: {
    id: string
    title: string
    action: 'add' | 'archive' | 'keep' | 'attach' | 'resolved' | 'ignored'
    reason: string
    conversations: number
    human_after_ai?: number
    matched_id?: string
    matched_title?: string
  }[]
  total: number
}

export const supportImprovementsService = {
  async rebuildSources(
    workspaceId: string,
    run: RebuildRun,
    entry: string,
    page: number,
  ) {
    const params = new URLSearchParams({
      workspace_id: workspaceId,
      section: 'sources',
      id: run.id,
      generation: String(run.generation),
      entry,
      page: String(page),
    })
    return unwrapRequired(
      await api.get<{ id: string; number: number; subject: string }[]>(
        `/support/improvements/rebuild?${params}`,
      ),
      'Source conversations',
    )
  },
  async rebuildPreview(workspaceId: string, page: number, section: string) {
    return unwrapRequired(
      await api.get<RebuildPreview>(
        `/support/improvements/rebuild?workspace_id=${encodeURIComponent(workspaceId)}&page=${page}&section=${encodeURIComponent(section)}`,
      ),
      'Rebuild preview',
    )
  },
  async changeRebuild(
    workspaceId: string,
    action: RebuildAction,
    run?: RebuildRun | null,
  ) {
    unwrap(
      await api.post(
        `/support/improvements/rebuild?workspace_id=${encodeURIComponent(workspaceId)}`,
        action === 'start'
          ? { action }
          : { action, id: run?.id, generation: run?.generation },
      ),
    )
  },
  async list(
    workspaceId: string,
    view: ImprovementView,
    page: number,
    item?: string,
    filters: ImprovementLocation = {},
  ) {
    const query = new URLSearchParams({
      workspace_id: workspaceId,
      view,
      page: String(page),
    })
    if (item) query.set('item', item)
    if (filters.q?.trim()) query.set('q', filters.q.trim())
    if (filters.sort) query.set('sort', filters.sort)
    for (const key of ['category', 'work'] as const) {
      for (const value of filters[key] ?? []) query.append(key, value)
    }
    return unwrapRequired(
      await api.get<ImprovementListResponse>(`/support/improvements?${query}`),
      'Improvements',
    )
  },
  async detail(workspaceId: string, gapId: string) {
    return unwrapRequired(
      await api.get<SupportCoverageGapDetail>(
        `/support/improvements/${gapId}?workspace_id=${encodeURIComponent(workspaceId)}`,
      ),
      'Improvement',
    )
  },
  async saveDraft(
    workspaceId: string,
    suggestionId: string,
    review?: CoverageSuggestionReview,
  ) {
    unwrap(
      await api.post(
        `/support/improvements/drafts/${suggestionId}/save?workspace_id=${encodeURIComponent(workspaceId)}`,
        review ?? {},
      ),
    )
  },
  async resolve(workspaceId: string, gapId: string) {
    unwrap(
      await api.put(
        `/support/improvements/${gapId}/resolution?workspace_id=${encodeURIComponent(workspaceId)}`,
        {},
      ),
    )
  },
  async ignore(workspaceId: string, gapId: string, reason: string) {
    unwrap(
      await api.put(
        `/support/improvements/${gapId}/ignore?workspace_id=${encodeURIComponent(workspaceId)}`,
        { reason },
      ),
    )
  },
  async restore(
    workspaceId: string,
    gapId: string,
    status: 'done' | 'rejected',
  ) {
    const decision = status === 'done' ? 'resolution' : 'ignore'
    unwrap(
      await api.del(
        `/support/improvements/${gapId}/${decision}?workspace_id=${encodeURIComponent(workspaceId)}`,
      ),
    )
  },
  async follow(
    workspaceId: string,
    gapId: string,
    following: boolean,
    decision: FollowDecision = 'watch',
  ) {
    const url = `/support/improvements/${gapId}/follow?workspace_id=${encodeURIComponent(workspaceId)}&decision=${decision}`
    unwrap(following ? await api.put(url, {}) : await api.del(url))
  },
}
