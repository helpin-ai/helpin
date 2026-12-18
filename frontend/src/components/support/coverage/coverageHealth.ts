import { addDays, isSameDay } from 'date-fns'
import type { CoveragePipelineHealthV2 } from '@/lib/supportCoverageTypes'

const MAX_ANALYSIS_ATTEMPTS = 3
const assignmentPausedDescription = 'A safety check has paused some coverage updates. An administrator needs to resolve the pause.'

export interface CoverageNextRun {
  at: string
  label: string
  /** Full date and time zone, for the tooltip. */
  detail: string
}

/** When the next automatic analysis starts, in the viewer's own time zone. */
export function coverageNextRun(health: CoveragePipelineHealthV2 | null | undefined, now = new Date()): CoverageNextRun | null {
  if (!health?.next_run_at || !health.rollout.capture_enabled || scheduleWarning(health)) return null
  const at = new Date(health.next_run_at)
  if (!Number.isFinite(at.getTime()) || at <= now) return null
  const time = at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
  const day = isSameDay(at, now)
    ? 'today'
    : isSameDay(at, addDays(now, 1))
      ? 'tomorrow'
      : at.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' })
  return {
    at: at.toISOString(),
    label: `Next analysis ${day} at ${time}`,
    detail: at.toLocaleString(undefined, {
      weekday: 'long', month: 'long', day: 'numeric', hour: 'numeric', minute: '2-digit', timeZoneName: 'short',
    }),
  }
}

export function coverageAnalysisActive(health: CoveragePipelineHealthV2 | null | undefined) {
  return health?.reanalysis_status === 'queued' || health?.reanalysis_status === 'running' ||
    health?.reanalysis_status === 'retrying' || health?.latest_batch?.status === 'running'
}

function scheduleWarning(health: CoveragePipelineHealthV2) {
  if (health.schedule_status === 'stopped') {
    return 'Automatic analysis was stopped. Ask an administrator to restore the schedule.'
  }
  if (health.schedule_status === 'delayed') {
    return 'Automatic analysis is delayed. Ask an administrator to check the analysis worker.'
  }
  if (health.schedule_status === 'missing') {
    return 'Automatic analysis is not scheduled. If this continues, ask an administrator to check the analysis worker.'
  }
  return ''
}

function failureCounts(health: CoveragePipelineHealthV2) {
  if (health.failure_counts) return health.failure_counts
  const count = (status: string) => health.failures.filter(failure => failure.status === status).length
  return { dead_letter: count('dead_letter'), paused_configuration: count('paused_configuration'), retryable: count('retryable') }
}

function needsAttention(health: CoveragePipelineHealthV2) {
  const counts = failureCounts(health)
  return health.reanalysis_status === 'failed' || health.latest_batch?.status === 'failed' ||
    counts.dead_letter > 0 || counts.paused_configuration > 0 || !health.healthy
}

function retryingDescription(health: CoveragePipelineHealthV2) {
  const attempt = health.reanalysis_attempt ?? 2
  const reason = health.reanalysis_error ? `: ${health.reanalysis_error}` : ''
  return `Attempt ${attempt - 1} of ${MAX_ANALYSIS_ATTEMPTS} failed${reason}. Retrying automatically.`
}

function failureDescription(health: CoveragePipelineHealthV2) {
  const { dead_letter: exhausted, paused_configuration: paused, retryable } = failureCounts(health)
  const capped = !health.failure_counts && health.failures.length >= 25
  const sources = (count: number) =>
    `${capped ? 'At least ' : ''}${count} ${count === 1 ? 'conversation' : 'conversations'}`
  const messages = []
  if (exhausted) messages.push(`${sources(exhausted)} could not be analyzed after ${MAX_ANALYSIS_ATTEMPTS} tries.`)
  if (paused) messages.push(`${sources(paused)} ${paused === 1 ? 'is' : 'are'} waiting for an administrator to fix the analysis configuration.`)
  else if (exhausted && health.schedule_status === 'scheduled') messages.push('An administrator can recheck them with Re-analyze.')
  if (retryable) {
    messages.push(health.schedule_status === 'scheduled'
      ? `${sources(retryable)} will be retried in the next run.`
      : `${sources(retryable)} ${retryable === 1 ? 'is' : 'are'} waiting for a retry.`)
  }
  return messages.join(' ')
}

function attentionDescription(health: CoveragePipelineHealthV2) {
  const stopped = health.reanalysis_status === 'failed' || health.latest_batch?.status === 'failed'
  const reason = health.reanalysis_error ? `Analysis stopped: ${health.reanalysis_error}` : stopped ? 'The last analysis did not finish.' : ''
  return [scheduleWarning(health), reason, failureDescription(health)].filter(Boolean).join(' ') ||
    'The last analysis did not finish. Ask an administrator to check the analysis worker.'
}

export function coverageHealthPresentation(health: CoveragePipelineHealthV2) {
  if (!health.rollout.capture_enabled) {
    return { title: 'Analysis not enabled', description: 'An administrator needs to enable coverage analysis in the server configuration.' }
  }
  if (health.reanalysis_status === 'retrying') {
    return { title: 'Retrying analysis', description: retryingDescription(health) }
  }
  if (health.latest_batch?.status === 'running' || health.reanalysis_status === 'running') {
    return { title: 'Analyzing conversations', description: '' }
  }
  if (health.latest_batch?.status === 'queued' || health.reanalysis_status === 'queued') {
    return { title: 'Analysis queued', description: '' }
  }
  if (health.rollout.pause_reasons?.length) {
    return { title: 'Coverage needs attention', description: assignmentPausedDescription }
  }
  if (scheduleWarning(health) || needsAttention(health)) {
    return { title: 'Analysis needs attention', description: attentionDescription(health) }
  }
  if (failureCounts(health).retryable || health.latest_batch?.status === 'partial_failed') {
    return { title: 'Analysis partially completed', description: failureDescription(health) }
  }
  if (!health.latest_batch) {
    return { title: 'Waiting for the first analysis', description: health.schedule_status === 'scheduled' ? 'Eligible conversations are checked automatically.' : '' }
  }
  return { title: 'Analysis completed', description: '' }
}

export interface CoverageAnalysisControlState {
  pill: string | null
  disabled: boolean
  description: string
  /** The description is shown on the page because the user may need to act. */
  inline?: boolean
  /** How urgent an inline description is: retries and missing schedules warn, failures are errors. */
  tone?: 'warning' | 'error'
}

export function coverageAnalysisControl(health: CoveragePipelineHealthV2 | null, submitting = false): CoverageAnalysisControlState {
  if (!health) {
    return { pill: 'Status unavailable', disabled: true, description: 'Reload the page to check whether analysis is available.' }
  }
  if (!health.rollout.capture_enabled) {
    return { pill: 'Not enabled', disabled: true, description: 'An administrator needs to enable coverage analysis.' }
  }
  const unavailable = health.reanalysis_status === 'unavailable'
  const warning = scheduleWarning(health)
  const failures = failureDescription(health)
  if (health.reanalysis_status === 'retrying') {
    return { pill: 'Retrying', disabled: true, description: retryingDescription(health), inline: true, tone: 'warning' }
  }
  if (health.reanalysis_status === 'running' || health.latest_batch?.status === 'running') {
    return { pill: 'Analyzing', disabled: true, description: 'Conversations are being checked. Results appear when analysis finishes.' }
  }
  if (submitting || health.reanalysis_status === 'queued' || health.latest_batch?.status === 'queued') {
    return { pill: 'Queued', disabled: true, description: 'Analysis is queued and will start when a worker is available.' }
  }
  // A safety pause must be visible even when conversation analysis continues.
  if (health.rollout.pause_reasons?.length) {
    return { pill: 'Coverage needs attention', disabled: true, description: [assignmentPausedDescription, warning, failures].filter(Boolean).join(' '), inline: true, tone: 'warning' }
  }
  if (warning) {
    return { pill: health.schedule_status === 'stopped' ? 'Stopped' : health.schedule_status === 'delayed' ? 'Delayed' : 'Not scheduled', disabled: unavailable, description: attentionDescription(health), inline: true, tone: 'warning' }
  }
  if (needsAttention(health)) {
    return { pill: 'Needs attention', disabled: unavailable, description: attentionDescription(health), inline: true, tone: 'error' }
  }
  if (failures) {
    return { pill: 'Retry pending', disabled: unavailable, description: failures, inline: true, tone: 'warning' }
  }
  if (unavailable) {
    return { pill: 'Status unavailable', disabled: true, description: 'Could not verify the analysis worker. Ask an administrator to check the connection.' }
  }
  return { pill: null, disabled: false, description: '' }
}
