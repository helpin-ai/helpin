import type { CoveragePipelineHealthV2 } from '@/lib/supportCoverageTypes'
import { coverageAnalysisControl } from '@/components/support/coverage/coverageHealth'

type Health = CoveragePipelineHealthV2
const cadence =
  'Helpin checks every 12 hours and analyzes eligible conversations.'
export function analysisState(health: Health | undefined, now: number) {
  const batch = health?.latest_batch
  const valid = (date?: string | null) =>
    date && Number.isFinite(Date.parse(date)) ? date : undefined
  const latestComplete =
    batch?.status === 'succeeded' || batch?.status === 'partial_failed'
  const last =
    valid(health?.last_completed_at) ??
    (latestComplete ? valid(batch?.completed_at) : undefined)
  const scheduled = health?.schedule_status === 'scheduled'
  const enabled = health?.rollout?.capture_enabled
  const next = valid(health?.next_run_at)
  const running =
    batch?.status === 'running' || health?.reanalysis_status === 'running'
  const queued =
    batch?.status === 'queued' || health?.reanalysis_status === 'queued'
  const started =
    running || queued
      ? valid(
          batch?.status === 'running' || batch?.status === 'queued'
            ? (batch.started_at ?? batch.created_at)
            : null,
        )
      : undefined
  const state = (
    label: string,
    tone: 'good' | 'idle' | 'busy' | 'warning' | 'error',
    detail: string,
  ) => ({
    label,
    tone,
    detail,
    last,
    started,
    next:
      scheduled && enabled && next && Date.parse(next) > now ? next : undefined,
    nextLabel:
      enabled === false ||
      health?.schedule_status === 'missing' ||
      health?.schedule_status === 'stopped'
        ? 'Not scheduled'
        : running
          ? 'Run in progress'
          : 'Unknown',
  })
  if (!health?.rollout || !Array.isArray(health.failures))
    return state(
      'Status unavailable',
      'warning',
      'Couldn’t verify automatic analysis. Check your connection and try again.',
    )
  if (!enabled)
    return state(
      'Analysis not enabled',
      'warning',
      'An administrator needs to enable automatic analysis.',
    )
  if (health.schedule_status === 'stopped')
    return state(
      'Automatic analysis stopped',
      'error',
      'New conversations won’t be analyzed automatically. Ask an administrator to restore the schedule.',
    )
  if (health.schedule_status === 'delayed')
    return state(
      'Analysis delayed',
      'warning',
      'The scheduled check is taking longer than usual. Ask an administrator to check the analysis service.',
    )
  if (health.schedule_status === 'missing')
    return state(
      'Schedule missing',
      'warning',
      'Helpin checks for a missing schedule every 5 minutes. If this continues, contact an administrator.',
    )
  if (health.rollout.pause_reasons?.length)
    return state(
      'Coverage needs attention',
      'warning',
      'A safety check has paused some updates. Ask an administrator to review the pause.',
    )
  const control = coverageAnalysisControl(health)
  if (health.reanalysis_status === 'failed' || batch?.status === 'failed')
    return state(
      'Analysis failed',
      'error',
      'Results may be incomplete. Ask an administrator to check the error and retry.',
    )
  if (started && now - Date.parse(started) >= 3 * 3600_000)
    return state(
      'Analysis delayed',
      'warning',
      'This run is taking longer than usual. Ask an administrator to check the analysis service.',
    )
  if (health.reanalysis_status === 'retrying')
    return state(
      'Retry pending',
      'warning',
      'The last attempt failed. Helpin will retry automatically.',
    )
  if (running || queued)
    return state(
      running ? 'Analysis in progress' : 'Analysis queued',
      'busy',
      control.description,
    )
  if (control.tone === 'error')
    return state('Analysis needs attention', 'error', control.description)
  if (!scheduled || health.reanalysis_status === 'unavailable')
    return state(
      'Status unavailable',
      'warning',
      'Couldn’t verify the automatic schedule. Check again in a few minutes.',
    )
  if (control.pill === 'Retry pending')
    return state('Retry pending', 'warning', control.description)
  if (next && now - Date.parse(next) > 5 * 60_000)
    return state(
      'Analysis delayed',
      'warning',
      'The scheduled check is overdue. Ask an administrator to check the analysis service.',
    )
  if (!last) return state('Waiting for the first analysis', 'idle', cadence)
  return state('Analysis complete', 'good', cadence)
}
