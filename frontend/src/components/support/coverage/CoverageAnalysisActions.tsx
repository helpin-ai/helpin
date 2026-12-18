import { QuietStatusText } from '@/components/design-system/quiet'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { CoveragePipelineHealthV2 } from '@/lib/supportCoverageTypes'
import { coverageAnalysisControl, coverageNextRun } from './coverageHealth'

interface Props {
  health: CoveragePipelineHealthV2 | null
  canReanalyze: boolean
  submitting: boolean
  loading: boolean
  onReanalyze: () => void
}

export function CoverageAnalysisActions({ health, canReanalyze, submitting, loading, onReanalyze }: Props) {
  const state = coverageAnalysisControl(health, submitting)
  const nextRun = coverageNextRun(health)
  const disabled = loading || submitting || state.disabled
  const tooltip = 'Recheck eligible conversations from the last 30 days and unresolved failures from earlier runs against current knowledge.'
  return (
    <div className="flex flex-wrap items-center justify-end gap-3">
      {!loading && state.pill && (state.inline ? (
        <span role="status">
          <QuietStatusText tone="blocker">{state.pill}</QuietStatusText>
        </span>
      ) : (
        <Tooltip>
          <TooltipTrigger asChild>
            <span tabIndex={0} role="status">
              <QuietStatusText>{state.pill}</QuietStatusText>
            </span>
          </TooltipTrigger>
          <TooltipContent>{state.description}</TooltipContent>
        </Tooltip>
      ))}
      {!loading && nextRun && (
        <Tooltip>
          <TooltipTrigger asChild>
            <time tabIndex={0} dateTime={nextRun.at} className="text-xs text-quiet-text-tertiary">
              {nextRun.label}
            </time>
          </TooltipTrigger>
          <TooltipContent>{nextRun.detail}</TooltipContent>
        </Tooltip>
      )}
      {canReanalyze && (
        <Tooltip>
          <TooltipTrigger asChild>
            <span tabIndex={disabled ? 0 : undefined}>
              <Button size="sm" variant="outline" disabled={disabled} onClick={onReanalyze}>Re-analyze</Button>
            </span>
          </TooltipTrigger>
          <TooltipContent>{disabled && state.description ? state.description : tooltip}</TooltipContent>
        </Tooltip>
      )}
    </div>
  )
}
