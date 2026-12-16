import { api } from '../api'
import { unwrap, unwrapRequired } from '../queryUtils'
import type {
  CoverageSuggestionReview,
  SupportCoverageGapDetail,
  SupportCoverageGapListResponse,
} from '../supportCoverageTypes'

export type ImprovementView = 'review' | 'following'
export type ImprovementLocation = {
  replay?: 1
  view?: 'following'
  item?: string
  page?: number
}
export type FollowDecision = 'watch' | 'kept_answer'
export const improvementPageSize = 20

export const supportImprovementsService = {
  async list(
    workspaceId: string,
    view: ImprovementView,
    page: number,
    item?: string,
  ) {
    const query = new URLSearchParams({
      workspace_id: workspaceId,
      view,
      page: String(page),
    })
    if (item) query.set('item', item)
    return unwrapRequired(
      await api.get<SupportCoverageGapListResponse>(
        `/support/improvements?${query}`,
      ),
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
