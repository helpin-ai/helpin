import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { queryKeys } from '@/lib/queryKeys'
import { unwrap } from '@/lib/queryUtils'
import { supportReportsService } from '@/lib/services/supportReportsService'
import type { SupportReportParams, SupportReportSLAMetric, SupportReportSLAOutcome } from '@/lib/supportReportTypes'

export function useSupportReportOverview(workspaceId: string, params: SupportReportParams) {
  return useQuery({
    queryKey: queryKeys.support.reportOverview(workspaceId, params),
    queryFn: () => supportReportsService.overview(workspaceId, params).then(unwrap),
    enabled: Boolean(workspaceId),
    // Keep the report visible during its minute refresh only within the same filter scope.
    placeholderData: (data, previousQuery) => {
      const prior = previousQuery?.queryKey[4] as SupportReportParams | undefined
      if (
        previousQuery?.queryKey[1] === workspaceId &&
        prior?.from === params.from &&
        prior.tz === params.tz &&
        prior.mailboxIds.length === params.mailboxIds.length &&
        prior.mailboxIds.every((id, index) => id === params.mailboxIds[index])
      ) return data
    },
    staleTime: 60_000,
  })
}

/** The overview already contains the first page. Fetch older questions on demand. */
export function useOlderUnansweredQuestions(workspaceId: string, params: SupportReportParams, cursor?: string) {
  return useInfiniteQuery({
    queryKey: queryKeys.support.reportUnansweredQuestions(workspaceId, params, cursor ?? ''),
    queryFn: ({ pageParam }) => supportReportsService.unansweredQuestions(workspaceId, params, pageParam).then(unwrap),
    initialPageParam: cursor ?? '',
    getNextPageParam: (last) => last.next_cursor,
    enabled: Boolean(workspaceId && cursor),
    staleTime: 60_000,
  })
}

/** Pages through the conversations behind one SLA report count. */
export function useSupportReportSLAConversations(
  workspaceId: string,
  params: SupportReportParams,
  target: { metric: SupportReportSLAMetric; outcome: SupportReportSLAOutcome } | null,
) {
  return useInfiniteQuery({
    queryKey: queryKeys.support.reportSLAConversations(workspaceId, params, target?.metric ?? '', target?.outcome ?? ''),
    queryFn: ({ pageParam }) =>
      supportReportsService.slaConversations(workspaceId, params, target!.metric, target!.outcome, pageParam).then(unwrap),
    initialPageParam: 1,
    getNextPageParam: (last) => (last.page * last.per_page < last.total ? last.page + 1 : undefined),
    enabled: Boolean(workspaceId && target),
    staleTime: 60_000,
  })
}
