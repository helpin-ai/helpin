import { useContext, useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertCircleIcon,
  ArrowDown01Icon,
  CheckmarkCircle02Icon,
  Clock01Icon,
  ArrowReloadHorizontalIcon,
} from '@/lib/icons'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { supportCoverageService } from '@/lib/services/supportCoverageService'
import { unwrapRequired } from '@/lib/queryUtils'
import { Stamp } from './ImprovementTime'
import { Clock, relativeTime } from './improvementClock'
import { analysisState } from './analysisState'
import { ImprovementRebuild } from './ImprovementRebuild'
import { Button } from '@/components/ui/button'

export function ImprovementAnalysis({
  wsId,
  slug,
  userId,
  canRebuild,
  onRebuilt,
}: {
  wsId: string
  slug: string
  userId: string
  canRebuild: boolean
  onRebuilt: () => void
}) {
  const [menu, setMenu] = useState(false)
  const [open, setOpen] = useState(false)
  const client = useQueryClient()
  const now = useContext(Clock)
  const health = useQuery({
    queryKey: ['improvement-analysis', wsId, userId],
    queryFn: async () =>
      unwrapRequired(
        await supportCoverageService.getPipelineHealthV2(wsId),
        'Analysis status',
      ),
    refetchInterval: (q) =>
      q.state.data?.latest_batch?.status === 'running' ? 30_000 : 90_000,
    refetchOnWindowFocus: 'always',
    retry: 1,
  })
  const state = analysisState(health.isError ? undefined : health.data, now)
  const { last, started, next, label, tone, detail, nextLabel } = state
  const previous = useRef<string | null>(null)
  useEffect(() => {
    if (!health.data || health.isError) return
    if (previous.current !== null && previous.current !== (last ?? ''))
      void client.invalidateQueries({
        queryKey: ['support-improvements', wsId, userId],
      })
    previous.current = last ?? ''
  }, [last, health.data, health.isError, client, wsId, userId])
  if (health.isPending) return null
  const Icon =
    tone === 'good'
      ? CheckmarkCircle02Icon
      : tone === 'busy'
        ? ArrowReloadHorizontalIcon
        : tone === 'idle'
          ? Clock01Icon
          : AlertCircleIcon
  const warning = tone === 'warning' || tone === 'error'
  return (
    <div className="impr-analysis" data-tone={tone}>
      <Popover open={menu} onOpenChange={setMenu}>
        <PopoverTrigger asChild>
          <button
            type="button"
            className="analysis-trigger"
            aria-label={
              'Workspace analysis. ' +
              label +
              (last
                ? '. Last analyzed ' + relativeTime(Date.parse(last), now)
                : '')
            }
          >
            <Icon aria-hidden="true" />
            {last ? (
              <>
                {tone === 'busy' && <span>{label}</span>}
                <span>
                  Last analyzed <Stamp at={last} />
                </span>
              </>
            ) : (
              label
            )}
            <ArrowDown01Icon aria-hidden="true" />
          </button>
        </PopoverTrigger>
        <PopoverContent
          align="end"
          sideOffset={7}
          aria-label="Workspace analysis"
          className="max-w-[calc(100vw-24px)] w-[352px] text-[13px]"
        >
          <h3 className="text-sm font-semibold">{label}</h3>
          <dl className="my-3 grid grid-cols-[auto_1fr] gap-x-3 gap-y-2 border-b pb-3 text-xs [&_dd]:text-right [&_dt]:text-muted-foreground">
            <dt>Last completed</dt>
            <dd>
              {last ? (
                <Stamp at={last} />
              ) : health.isError ? (
                'Unknown'
              ) : (
                'No runs yet'
              )}
            </dd>
            {started && (
              <>
                <dt>Started</dt>
                <dd>
                  <Stamp at={started} />
                </dd>
              </>
            )}
            <dt>Next check</dt>
            <dd>{next ? <Stamp at={next} upcoming /> : nextLabel}</dd>
          </dl>
          <p className="leading-relaxed text-quiet-text-secondary">{detail}</p>
          {canRebuild && (
            <div className="mt-3 border-t pt-3">
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setMenu(false)
                  setOpen(true)
                }}
              >
                <ArrowReloadHorizontalIcon aria-hidden="true" />
                Rebuild improvements
              </Button>
            </div>
          )}
        </PopoverContent>
      </Popover>
      {canRebuild && open && (
        <ImprovementRebuild
          key={wsId + userId}
          wsId={wsId}
          slug={slug}
          userId={userId}
          onClose={() => setOpen(false)}
          onRebuilt={onRebuilt}
        />
      )}
      {warning && (
        <div className="analysis-notice" role="status">
          <Icon aria-hidden="true" />
          <span>
            <strong>{label}</strong> {detail}
          </span>
          {health.isError && (
            <button
              type="button"
              className="underline"
              disabled={health.isFetching}
              onClick={() => void health.refetch()}
            >
              Retry
            </button>
          )}
        </div>
      )}
    </div>
  )
}
