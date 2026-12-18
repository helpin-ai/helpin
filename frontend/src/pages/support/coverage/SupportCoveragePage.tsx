import { useEffect, useState, useCallback, useRef } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  QuietFilterDropdown,
  QuietPageHeader,
  QuietPageViewport,
} from '@/components/design-system/quiet'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import { CoverageAnalysisActions } from '@/components/support/coverage/CoverageAnalysisActions'
import { coverageAnalysisActive, coverageAnalysisControl } from '@/components/support/coverage/coverageHealth'
import { UpgradeRequiredDialog } from '@edition'
import {
  getUpgradeRequiredReason,
  type UpgradeRequiredReason,
} from '@edition/errors'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { GapDetailPane } from '@/components/support/coverage/GapDetailPane'
import { GapList } from '@/components/support/coverage/GapList'
import { CoverageEmptyState } from '@/components/support/coverage/CoverageEmptyState'
import { useDocsCollections, useDocsSpaces } from '@/hooks/queries/useDocs'
import { usePermissions, useWorkspaceAccess } from '@/hooks/queries/useSession'
import { Loading01Icon } from '@/lib/icons'
import { supportCoverageService } from '@/lib/services/supportCoverageService'
import {
  formatClusterRebuildSuccess,
  formatClusterRunSummary,
  isClusterRebuildResult,
} from '@/lib/supportCoverageClusterRebuild'
import type {
  CoverageSuggestionReview,
  SupportCoverageClusterRebuildRun,
  SupportCoverageGapDetail,
  SupportCoverageGapListItem,
  SupportCoverageGapMergeSuggestion,
  SupportCoverageSummary,
  CoveragePipelineHealthV2,
} from '@/lib/supportCoverageTypes'
import { GAP_STATUS_LABELS, GAP_KIND_COLORS } from '@/lib/supportCoverageTypes'
import { cn, timeAgo } from '@/lib/utils'
import { useWorkspaceStore } from '@/stores/workspaceStore'

const STATUS_FILTERS = ['open', 'done', 'rejected'] as const
const GAP_PAGE_SIZE = 50
const COVERAGE_STATUS_TOAST_ID = 'coverage-analysis-status'
// The attribute selector outranks the Toaster's neutral background.
const COVERAGE_STATUS_TOAST_CLASS = {
  warning: 'data-[type=warning]:!bg-amber-50 dark:data-[type=warning]:!bg-amber-950',
  error: 'data-[type=error]:!bg-red-50 dark:data-[type=error]:!bg-red-950',
} as const
const KIND_OPTIONS = [
  { value: 'all', label: 'All gaps', dot: 'bg-muted-foreground/50' },
  { value: 'content', label: 'Content gaps', dot: GAP_KIND_COLORS.content.dot },
  { value: 'data', label: 'Data gaps', dot: GAP_KIND_COLORS.data.dot },
  { value: 'action', label: 'Action gaps', dot: GAP_KIND_COLORS.action.dot },
] as const
type KindFilterValue = (typeof KIND_OPTIONS)[number]['value']

export function SupportCoveragePage() {
  const workspace = useWorkspaceStore((s) => s.currentWorkspace)
  const wsId = workspace?.id ?? ''
  // Keep selection, filters and in-flight work scoped to this workspace.
  return <WorkspaceCoveragePage key={wsId} wsId={wsId} wsSlug={workspace?.slug ?? ''} />
}

function WorkspaceCoveragePage({ wsId, wsSlug }: { wsId: string; wsSlug: string }) {
  const [summary, setSummary] = useState<SupportCoverageSummary | null>(null)
  const [gaps, setGaps] = useState<SupportCoverageGapListItem[]>([])
  const [total, setTotal] = useState(0)
  const [loadedPage, setLoadedPage] = useState(1)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [reloadKey, setReloadKey] = useState(0)
  const [detailError, setDetailError] = useState<string | null>(null)
  const detailRequest = useRef(0)
  const detailRefreshRequest = useRef(0)
  const activeGapId = useRef<string | null>(null)
  const listRequest = useRef(0)
  const [upgradeReason, setUpgradeReason] =
    useState<UpgradeRequiredReason | null>(null)
  const [statusUpdating, setStatusUpdating] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [selectedGapId, setSelectedGapId] = useState<string | null>(null)
  const [selectedGap, setSelectedGap] =
    useState<SupportCoverageGapDetail | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [statusFilter, setStatusFilter] =
    useState<(typeof STATUS_FILTERS)[number]>('open')
  const [kindFilter, setKindFilter] = useState<KindFilterValue>('all')
  const [showMergeSuggestionsOnly, setShowMergeSuggestionsOnly] =
    useState(false)
  const [gapsWithSuggestions, setGapsWithSuggestions] = useState(0)
  const [generating, setGenerating] = useState(false)
  const [generateError, setGenerateError] = useState<string | null>(null)
  const [targetSpaceId, setTargetSpaceId] = useState('')
  const [targetCollectionId, setTargetCollectionId] = useState('')
  const [applying, setApplying] = useState(false)
  const [healthV2, setHealthV2] = useState<CoveragePipelineHealthV2 | null>(
    null,
  )
  const [insightErrors, setInsightErrors] = useState<Record<string, string>>({})
  const [submittingAnalysis, setSubmittingAnalysis] = useState(false)
  const analysisSubmission = useRef(false)
  const analysisRequest = useRef(0)
  const healthSnapshot = useRef<CoveragePipelineHealthV2 | null>(null)
  const notifiedAnalysisStatus = useRef('')
  const rebuildRequest = useRef(0)
  useEffect(() => () => {
    analysisRequest.current += 1
    rebuildRequest.current += 1
    detailRequest.current += 1
    listRequest.current += 1
    toast.dismiss(COVERAGE_STATUS_TOAST_ID)
  }, [])

  const { data: spaces } = useDocsSpaces(wsId)
  const { data: collections } = useDocsCollections(wsId, targetSpaceId)
  const { data: access } = useWorkspaceAccess(wsId)
  const { has } = usePermissions(access)
  const canGenerate = has('support.edit') && has('docs.edit')
  const canRebuildClusters = has('settings.manage')
  const canReviewMergeSuggestions = has('support.edit')
  const [rebuildingClusters, setRebuildingClusters] = useState(false)
  const [latestClusterRun, setLatestClusterRun] =
    useState<SupportCoverageClusterRebuildRun | null>(null)
  const [mergeSuggestions, setMergeSuggestions] = useState<
    SupportCoverageGapMergeSuggestion[]
  >([])
  const [mergeActionSuggestionId, setMergeActionSuggestionId] = useState<
    string | null
  >(null)

  const listFilters = useCallback(
    (page: number) => ({
      status: statusFilter,
      page: String(page),
      per_page: String(GAP_PAGE_SIZE),
      ...(kindFilter !== 'all' && { gap_kind: kindFilter }),
      ...(showMergeSuggestionsOnly && { has_merge_suggestions: 'true' }),
    }),
    [statusFilter, kindFilter, showMergeSuggestionsOnly],
  )

  const refreshGapsWithSuggestions = useCallback(async () => {
    if (!wsId) return
    const { data } = await supportCoverageService.listGaps(wsId, {
      status: 'open',
      page: '1',
      per_page: '1',
      has_merge_suggestions: 'true',
    })
    setGapsWithSuggestions(data?.total ?? 0)
  }, [wsId])

  const handleRebuildClusters = useCallback(async () => {
    if (!wsId || rebuildingClusters) return
    const request = ++rebuildRequest.current
    setRebuildingClusters(true)
    try {
      const { data, error, status } = await supportCoverageService.rebuildClusters(wsId)
      if (request !== rebuildRequest.current) return
      if (status === 409) {
        toast.info('A duplicate check is already running.')
      } else if (error || !isClusterRebuildResult(data)) {
        toast.error('The duplicate check could not finish.')
        setReloadKey(key => key + 1)
      } else if (
        data.status === 'failed' ||
        data.embedding_status === 'failed'
      ) {
        toast.error(formatClusterRebuildSuccess(data))
        setReloadKey(key => key + 1)
      } else {
        if (data.embedding_status === 'partial') {
          toast.warning(formatClusterRebuildSuccess(data), {
            classNames: { toast: COVERAGE_STATUS_TOAST_CLASS.warning },
          })
        } else if (data.progress?.next) {
          toast.info(formatClusterRebuildSuccess(data))
        } else {
          toast.success(formatClusterRebuildSuccess(data))
        }
        // Refresh with the active filters and normal workspace cancellation.
        setReloadKey(key => key + 1)
      }
    } catch {
      if (request === rebuildRequest.current) toast.error('Could not check for duplicate gaps. Try again.')
    } finally {
      if (request === rebuildRequest.current) setRebuildingClusters(false)
    }
  }, [wsId, rebuildingClusters])
  const externalSpaces =
    spaces?.filter((space) => space.type === 'external_capable') ?? []

  useEffect(() => {
    if (!wsId) return
    let cancelled = false

    async function loadCoverage() {
      listRequest.current += 1
      setLoadingMore(false)
      setLoading(true)
      setLoadError(null)
      detailRequest.current += 1
      activeGapId.current = null
      setSelectedGapId(null)
      setSelectedGap(null)
      const [
        summaryRes,
        gapsRes,
        latestClusterRes,
        mergeSuggestionRes,
        healthV2Res,
      ] = await Promise.all([
        supportCoverageService.getSummary(wsId),
        supportCoverageService.listGaps(wsId, listFilters(1)),
        supportCoverageService.getLatestClusterRebuild(wsId),
        supportCoverageService.listGaps(wsId, {
          status: 'open',
          page: '1',
          per_page: '1',
          has_merge_suggestions: 'true',
        }),
        supportCoverageService.getPipelineHealthV2(wsId),
      ])
      if (cancelled) return
      const errors: Record<string, string> = {}
      if (healthV2Res.error) errors.health = 'Could not load analysis status.'
      setSummary(summaryRes.data ?? null)
      setGaps(gapsRes.data?.items ?? [])
      setTotal(gapsRes.data?.total ?? 0)
      setLoadError(
        gapsRes.error ? 'Could not load coverage gaps. Try again.' : null,
      )
      setInsightErrors(errors)
      setLatestClusterRun(latestClusterRes.data ?? null)
      setLoadedPage(1)
      setGapsWithSuggestions(mergeSuggestionRes.data?.total ?? 0)
      healthSnapshot.current = healthV2Res.data ?? null
      setHealthV2(healthV2Res.data ?? null)
      setLoading(false)
    }

    void loadCoverage()
    return () => {
      cancelled = true
    }
  }, [wsId, listFilters, reloadKey])

  useEffect(() => {
    if (!wsId) return
    let cancelled = false
    const timer = window.setInterval(async () => {
      if (document.visibilityState !== 'visible') return
      const { data, error } = await supportCoverageService.getPipelineHealthV2(wsId)
      if (cancelled) return
      if (data) {
        const previous = healthSnapshot.current
        const wasActive = coverageAnalysisActive(previous)
        const nowActive = coverageAnalysisActive(data)
        if (wasActive && !nowActive) setReloadKey(key => key + 1)
        healthSnapshot.current = data
        setHealthV2(data)
      }
      setInsightErrors(current => {
        const next = { ...current }
        if (error) next.health = 'Could not load analysis status.'
        else delete next.health
        return next
      })
    }, 30_000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [wsId])

  const reanalyze = async () => {
    if (analysisSubmission.current || !has('settings.manage') || coverageAnalysisControl(insightErrors.health ? null : healthV2).disabled) return
    analysisSubmission.current = true
    setSubmittingAnalysis(true)
    const request = ++analysisRequest.current
    try {
      const { error } = await supportCoverageService.triggerReanalysis(wsId)
      if (request !== analysisRequest.current) return
      if (error) {
        toast.error(error)
      } else {
        toast.success('Re-analysis queued')
        setHealthV2(current => current ? { ...current, reanalysis_status: 'queued' } : current)
        setReloadKey(key => key + 1)
      }
      const { data, error: healthError } = await supportCoverageService.getPipelineHealthV2(wsId)
      if (request !== analysisRequest.current) return
      if (data) {
        healthSnapshot.current = data
        setHealthV2(data)
      }
      setInsightErrors(current => {
        const next = { ...current }
        if (healthError) next.health = 'Could not load analysis status.'
        else delete next.health
        return next
      })
    } catch {
      if (request === analysisRequest.current) toast.error('Could not queue re-analysis. Reload the page and try again.')
    } finally {
      if (request === analysisRequest.current) {
        analysisSubmission.current = false
        setSubmittingAnalysis(false)
      }
    }
  }

  const showAIError = (error: string) => {
    const reason = getUpgradeRequiredReason(error)
    if (reason) setUpgradeReason(reason)
    else setGenerateError(error)
  }

  const refreshGap = async (gapId: string) => {
    if (activeGapId.current !== gapId) return
    const request = detailRequest.current
    const refreshRequest = ++detailRefreshRequest.current
    const [{ data }, suggestionsRes] = await Promise.all([
      supportCoverageService.getGap(wsId, gapId),
      supportCoverageService.listMergeSuggestions(wsId, gapId),
    ])
    if (request !== detailRequest.current || refreshRequest !== detailRefreshRequest.current) return
    if (data) setSelectedGap(data)
    else toast.error('Could not refresh the gap. Close it and try again.')
    if (suggestionsRes.data) setMergeSuggestions(suggestionsRes.data)
    return data
  }

  const refreshList = async () => {
    const request = ++listRequest.current
    setLoadingMore(false)
    const [{ data }, , summaryRes] = await Promise.all([
      supportCoverageService.listGaps(wsId, listFilters(1)),
      refreshGapsWithSuggestions(),
      supportCoverageService.getSummary(wsId),
    ])
    if (request !== listRequest.current) return
    if (!data)
      toast.error('Could not refresh the list. Use Refresh to try again.')
    if (summaryRes.data) setSummary(summaryRes.data)
    if (data) {
      setGaps(data.items || [])
      setTotal(data.total || 0)
      setLoadedPage(1)
    }
  }

  const handleLoadMore = async () => {
    if (loadingMore || gaps.length >= total) return
    const request = listRequest.current
    const nextPage = loadedPage + 1
    setLoadingMore(true)
    const { data, error } = await supportCoverageService.listGaps(
      wsId,
      listFilters(nextPage),
    )
    if (request !== listRequest.current) return
    setLoadingMore(false)
    if (error) {
      toast.error(error || 'Failed to load more gaps')
      return
    }
    if (data) {
      setGaps((current) => [...current, ...(data.items || [])])
      setTotal(data.total || 0)
      setLoadedPage(nextPage)
    }
  }

  const openDetail = async (gapId: string) => {
    activeGapId.current = gapId
    const request = ++detailRequest.current
    setDetailError(null)
    setSelectedGapId(gapId)
    setSelectedGap(null)
    setDetailLoading(true)
    setGenerateError(null)
    setTargetSpaceId('')
    setTargetCollectionId('')
    setMergeSuggestions([])
    const [{ data }, suggestionsRes] = await Promise.all([
      supportCoverageService.getGap(wsId, gapId),
      supportCoverageService.listMergeSuggestions(wsId, gapId),
    ])
    if (request !== detailRequest.current) return
    if (data) {
      setSelectedGap(data)
      const proposal = data.suggestions.find(suggestion => suggestion.status === 'draft' && suggestion.is_active !== false && !suggestion.superseded_at)
      setTargetSpaceId(proposal?.target_space_id ?? '')
      setTargetCollectionId(proposal?.target_collection_id ?? '')
    } else setDetailError('Could not load this gap. Try again.')
    if (suggestionsRes.data) setMergeSuggestions(suggestionsRes.data)
    setDetailLoading(false)
  }

  const closeDetail = () => {
    activeGapId.current = null
    detailRequest.current += 1
    setDetailError(null)
    setSelectedGapId(null)
    setSelectedGap(null)
    setDetailLoading(false)
    setGenerateError(null)
    setMergeSuggestions([])
    setMergeActionSuggestionId(null)
  }

  const handleStatusUpdate = async (gapId: string, status: string) => {
    if (statusUpdating || selectedGap?.id !== gapId) return
    setStatusUpdating(true)
    const { error, status: responseStatus } = await supportCoverageService.updateGapStatus(
      wsId,
      gapId,
      status,
      selectedGap.status,
    )
    setStatusUpdating(false)
    if (error) {
      if (responseStatus === 409) {
        toast.error('This gap changed. Check its current status and try again.')
        await Promise.all([refreshGap(gapId), refreshList()])
      } else {
        toast.error('Could not update this gap. Your changes were not saved.')
      }
      return
    }
    toast.success(
      status === 'done'
        ? 'Gap marked done'
        : status === 'open'
          ? 'Gap reopened'
          : 'Gap rejected',
    )
    if (activeGapId.current === gapId) closeDetail()
    await refreshList()
  }

  const handleReclassify = async (gapId: string, gapType: string) => {
    if (statusUpdating) return
    setStatusUpdating(true)
    const { error } = await supportCoverageService.reclassifyGap(wsId, gapId, gapType)
    setStatusUpdating(false)
    if (error) {
      toast.error('Could not classify this detection. Try again.')
      return
    }
    if (activeGapId.current === gapId) closeDetail()
    await refreshList()
    toast.success('Detection classified')
  }

  const handleApplyMergeSuggestion = async (suggestionId: string) => {
    if (!selectedGap || mergeActionSuggestionId) return
    setMergeActionSuggestionId(suggestionId)
    const { error } = await supportCoverageService.applyMergeSuggestion(
      wsId,
      suggestionId,
    )
    setMergeActionSuggestionId(null)
    if (error) {
      toast.error(error || 'Failed to merge gaps')
      return
    }
    toast.success('Gaps merged')
    await refreshGap(selectedGap.id)
    await refreshList()
  }

  const handleDismissMergeSuggestion = async (suggestionId: string) => {
    if (!selectedGap || mergeActionSuggestionId) return
    setMergeActionSuggestionId(suggestionId)
    const { error } = await supportCoverageService.dismissMergeSuggestion(
      wsId,
      suggestionId,
    )
    setMergeActionSuggestionId(null)
    if (error) {
      toast.error(error || 'Failed to dismiss suggestion')
      return
    }
    setMergeSuggestions((current) =>
      current.filter((suggestion) => suggestion.id !== suggestionId),
    )
    await refreshList()
  }

  const handleSuggestImprovements = async () => {
    if (!selectedGap || selectedGap.related_articles.length === 0) return
    setGenerating(true)
    setGenerateError(null)
    const { error } = await supportCoverageService.createArticleUpdate(
      wsId,
      selectedGap.id,
      {
        target_document_id: selectedGap.related_articles[0].document_id,
      },
    )
    setGenerating(false)
    if (error) {
      showAIError(error)
      return
    }
    await refreshGap(selectedGap.id)
  }

  const handleDraftNewArticle = async () => {
    if (!selectedGap || !targetSpaceId) return
    setGenerating(true)
    setGenerateError(null)
    const { error } = await supportCoverageService.createArticleDraft(
      wsId,
      selectedGap.id,
      {
        target_space_id: targetSpaceId,
        target_collection_id: targetCollectionId || undefined,
      },
    )
    setGenerating(false)
    if (error) {
      showAIError(error)
      return
    }
    await refreshGap(selectedGap.id)
  }

  const handleApplySuggestion = async (
    suggestionId: string,
    override?: CoverageSuggestionReview,
  ) => {
    if (applying || !selectedGap) return null
    const gapId = selectedGap.id
    setApplying(true)
    const { error } = await supportCoverageService.applySuggestion(
      wsId,
      suggestionId,
      override,
    )
    if (error) {
      setApplying(false)
      showAIError(error)
      return null
    }
    toast.success('Draft saved for review. Gap remains open.')
    const refreshed = await refreshGap(gapId)
    await refreshList()
    setApplying(false)
    return refreshed?.suggestions.find(suggestion => suggestion.id === suggestionId)?.result_document_id ?? null
  }

  const handleDiscardSuggestion = async (suggestionId: string) => {
    const { error } = await supportCoverageService.discardSuggestion(
      wsId,
      suggestionId,
    )
    if (error) {
      toast.error('Could not discard this suggestion')
      return
    }
    if (selectedGap) await refreshGap(selectedGap.id)
  }

  const handleRegenerate = async (gapId: string) => {
    const { error } = await supportCoverageService.regenerate(wsId, gapId)
    if (error) {
      showAIError(error)
      return
    }
    await refreshGap(gapId)
  }


  const analysisControl = coverageAnalysisControl(insightErrors.health ? null : healthV2, submittingAnalysis)
  const manualRunNotice = healthV2?.reanalysis_status === 'failed' || healthV2?.reanalysis_status === 'retrying'
  const noticeTone = !loading && manualRunNotice && analysisControl.inline ? analysisControl.tone : undefined
  const noticeMessage = noticeTone ? analysisControl.description : ''

  // Only notify about a requested reassessment. Historical failures stay
  // inline so opening the page never covers the schedule with a second copy.
  useEffect(() => {
    if (noticeMessage === notifiedAnalysisStatus.current) return
    notifiedAnalysisStatus.current = noticeMessage
    if (!noticeTone) {
      toast.dismiss(COVERAGE_STATUS_TOAST_ID)
      return
    }
    const notify = noticeTone === 'error' ? toast.error : toast.warning
    notify(noticeMessage, {
      id: COVERAGE_STATUS_TOAST_ID,
      classNames: { toast: COVERAGE_STATUS_TOAST_CLASS[noticeTone] },
    })
  }, [noticeTone, noticeMessage])

  const lastCheck = latestClusterRun?.status === 'completed' ? latestClusterRun.completed_at : null
  const lastUpdatedAt = [summary?.last_analyzed_at, lastCheck]
    .filter((timestamp): timestamp is string => !!timestamp && Number.isFinite(Date.parse(timestamp)))
    .sort((a, b) => Date.parse(b) - Date.parse(a))[0]

  return (
    <QuietPageViewport contentClassName="space-y-5">
      <QuietPageHeader
        className="[&>div]:flex-col sm:[&>div]:flex-row [&>div>div:last-child]:self-start sm:[&>div>div:last-child]:self-auto"
        title="Support coverage"
        description="Find recurring customer needs, review the evidence, and close support gaps."
        actions={
          <CoverageAnalysisActions
            health={insightErrors.health ? null : healthV2}
            canReanalyze={has('settings.manage')}
            submitting={submittingAnalysis}
            loading={loading}
            onReanalyze={() => { void reanalyze() }}
          />
        }
      />
      {!loading && analysisControl.inline && (
        <p role="status" className="text-sm text-quiet-text-secondary">
          {analysisControl.description}
        </p>
      )}
      {summary &&
        (summary.total_open_gaps > 0 ||
          summary.new_gaps_this_week > 0 ||
          summary.gaps_fixed_this_week > 0 ||
          summary.total_evidence_count > 0 ||
          lastUpdatedAt) && (
          <div
            className="flex flex-wrap gap-x-6 gap-y-2 text-sm text-quiet-text-tertiary"
            aria-label="Coverage summary"
          >
            <span>
              <strong className="font-semibold text-quiet-text-primary">
                {summary.total_open_gaps}
              </strong>{' '}
              open {summary.total_open_gaps === 1 ? 'gap' : 'gaps'}
            </span>
            <span>
              <strong className="font-semibold text-quiet-text-primary">
                {summary.new_gaps_this_week}
              </strong>{' '}
              new this week
            </span>
            <span>
              <strong className="font-semibold text-quiet-positive">
                {summary.gaps_fixed_this_week}
              </strong>{' '}
              closed this week
            </span>
            <span>
              <strong className="font-semibold text-quiet-text-primary">
                {summary.total_evidence_count}
              </strong>{' '}
              evidence {summary.total_evidence_count === 1 ? 'record' : 'records'}
            </span>
            {lastUpdatedAt && (
              <Tooltip>
                <TooltipTrigger asChild>
                  <span tabIndex={0}>Last updated {timeAgo(lastUpdatedAt)}</span>
                </TooltipTrigger>
                <TooltipContent>
                  Latest completed coverage analysis or duplicate-gap check.
                </TooltipContent>
              </Tooltip>
            )}
          </div>
        )}
      <div className="space-y-4">
          <Tabs value={kindFilter} onValueChange={(value) => setKindFilter(value as KindFilterValue)} className="gap-4">
            <div className="flex flex-wrap items-center gap-3">
              <div className="min-w-0 max-w-full overflow-x-auto">
                <TabsList variant="quiet" aria-label="Gap type">
                  {KIND_OPTIONS.map((option) => (
                    <TabsTrigger key={option.value} value={option.value}>
                      <span aria-hidden="true" className={cn('h-2 w-2 rounded-full', option.dot)} />
                      {option.label}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </div>
              {gapsWithSuggestions > 0 && !showMergeSuggestionsOnly && (
                <button
                  type="button"
                  onClick={() => {
                    setShowMergeSuggestionsOnly(true)
                    setKindFilter('all')
                    setStatusFilter('open')
                  }}
                  className="ml-auto text-xs font-medium text-amber-700 underline-offset-4 transition-colors hover:text-amber-800 hover:underline dark:text-amber-300 dark:hover:text-amber-200"
                >
                  Show {gapsWithSuggestions} {gapsWithSuggestions === 1 ? 'gap' : 'gaps'} with suggestions
                </button>
              )}
              <div className="ml-auto">
                <QuietFilterDropdown
                  label="Gap status"
                  bordered
                  value={statusFilter}
                  options={STATUS_FILTERS.map((status) => ({
                    value: status,
                    label: GAP_STATUS_LABELS[status],
                    disabled: showMergeSuggestionsOnly && status !== 'open',
                  }))}
                  onChange={(value) => {
                    const status = value as (typeof STATUS_FILTERS)[number]
                    setStatusFilter(status)
                    if (status !== 'open') setShowMergeSuggestionsOnly(false)
                  }}
                />
              </div>
            </div>
            <TabsContent value={kindFilter} className="space-y-4">
              {summary && canRebuildClusters && summary.total_open_gaps > 0 && (
                <div className="flex flex-wrap items-center justify-end gap-3">
                  {latestClusterRun?.workspace_id === wsId && latestClusterRun.completed_at && (
                    <span className="text-xs text-quiet-text-tertiary">
                      {formatClusterRunSummary(latestClusterRun)}
                    </span>
                  )}
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={rebuildingClusters}
                        onClick={handleRebuildClusters}
                      >
                        {rebuildingClusters
                          ? 'Checking duplicates…'
                          : 'Check for duplicate gaps'}
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>
                      AI suggests gaps that may describe the same customer need.
                      A reviewer decides whether to merge them.
                    </TooltipContent>
                  </Tooltip>
                </div>
              )}
              <div className="space-y-1">
                {showMergeSuggestionsOnly && (
                  <div className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-900 dark:bg-amber-950/30 dark:text-amber-200">
                    <span>
                      Viewing merge suggestions for open gaps. Review similar gaps
                      and merge or keep separate.
                    </span>
                    <button
                      type="button"
                      onClick={() => setShowMergeSuggestionsOnly(false)}
                      className="font-medium underline-offset-4 hover:underline"
                    >
                      Back to all gaps
                    </button>
                  </div>
                )}
                <div>
                  {loading ? (
                    <p
                      role="status"
                      className="py-10 text-sm text-quiet-text-tertiary"
                    >
                      Loading coverage…
                    </p>
                  ) : loadError ? (
                    <div role="alert" className="py-8 space-y-3">
                      <p>{loadError}</p>
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => setReloadKey((key) => key + 1)}
                      >
                        Try again
                      </Button>
                    </div>
                  ) : gaps.length === 0 ? (
                    <CoverageEmptyState
                      status={statusFilter}
                      filtered={kindFilter !== 'all'}
                      mergeReview={showMergeSuggestionsOnly}
                      hasHistory={Boolean(
                        summary?.last_analyzed_at || summary?.total_evidence_count,
                      )}
                      wsSlug={wsSlug}
                      onClearFilters={() => {
                        setKindFilter('all')
                        setShowMergeSuggestionsOnly(false)
                      }}
                      onShowOpen={() => setStatusFilter('open')}
                    />
                  ) : (
                    <GapList
                      gaps={gaps}
                      selectedGapId={selectedGapId ?? undefined}
                      onSelect={openDetail}
                    />
                  )}
                  {!loading && !loadError && gaps.length > 0 && (
                    <div className="flex items-center justify-between px-1 pt-3">
                      <span className="text-xs text-muted-foreground">
                        Showing {gaps.length} of {total} {total === 1 ? 'gap' : 'gaps'}
                      </span>
                      {gaps.length < total && (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={loadingMore}
                          onClick={handleLoadMore}
                        >
                          {loadingMore ? 'Loading…' : 'Load more'}
                        </Button>
                      )}
                    </div>
                  )}
                </div>
              </div>
            </TabsContent>
          </Tabs>
      </div>
      <Sheet
        open={Boolean(selectedGapId)}
        onOpenChange={(open) => !open && closeDetail()}
      >
        <SheetContent
          side="right"
          showCloseButton={false}
          overlayClassName="bg-black/20"
          className="block overflow-y-auto border-l border-border/50 bg-card p-0 shadow-2xl data-[side=right]:w-full data-[side=right]:sm:w-[min(780px,calc(100vw-24px))] data-[side=right]:sm:max-w-none"
        >
          <SheetTitle className="sr-only">Coverage gap details</SheetTitle>
          <SheetDescription className="sr-only">
            Review evidence, recommendations, merge suggestions, and actions for
            the selected coverage gap.
          </SheetDescription>
          {selectedGap ? (
            <GapDetailPane
              key={selectedGap.id}
              gap={selectedGap}
              wsSlug={wsSlug}
              onRefresh={() => { void refreshGap(selectedGap.id); void refreshList() }}
              loading={detailLoading}
              canGenerate={canGenerate}
              canEdit={canReviewMergeSuggestions}
              statusUpdating={statusUpdating}
              externalSpaces={externalSpaces}
              collections={collections}
              targetSpaceId={targetSpaceId}
              targetCollectionId={targetCollectionId}
              generating={generating}
              generateError={generateError}
              applying={applying}
              mergeSuggestions={mergeSuggestions}
              canReviewMergeSuggestions={canReviewMergeSuggestions}
              mergeActionSuggestionId={mergeActionSuggestionId}
              onClose={closeDetail}
              onTargetSpaceChange={(spaceId) => {
                setTargetSpaceId(spaceId)
                setTargetCollectionId('')
              }}
              onTargetCollectionChange={setTargetCollectionId}
              onSuggestImprovements={handleSuggestImprovements}
              onDraftNewArticle={handleDraftNewArticle}
              onApplySuggestion={handleApplySuggestion}
              onDiscardSuggestion={handleDiscardSuggestion}
              onApplyMergeSuggestion={handleApplyMergeSuggestion}
              onDismissMergeSuggestion={handleDismissMergeSuggestion}
              onStatusUpdate={handleStatusUpdate}
              onReclassify={handleReclassify}
              onRegenerate={handleRegenerate}
            />
          ) : (
            <div className="relative flex min-h-svh items-center justify-center">
              <SheetClose asChild>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  className="absolute right-4 top-4 text-muted-foreground"
                >
                  x<span className="sr-only">Close</span>
                </Button>
              </SheetClose>
              {detailError ? (
                <div role="alert" className="space-y-3 p-6">
                  <p>{detailError}</p>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() =>
                      selectedGapId && void openDetail(selectedGapId)
                    }
                  >
                    Try again
                  </Button>
                </div>
              ) : (
                <Loading01Icon
                  aria-label="Loading gap"
                  className="h-5 w-5 animate-spin text-muted-foreground"
                />
              )}
            </div>
          )}
        </SheetContent>
      </Sheet>
      <UpgradeRequiredDialog
        open={upgradeReason !== null}
        onOpenChange={(open) => {
          if (!open) setUpgradeReason(null)
        }}
        reason={upgradeReason}
      />
    </QuietPageViewport>
  )
}
