import { describe, expect, it } from 'vitest'
import type { CoveragePipelineHealthV2 } from '@/lib/supportCoverageTypes'
import { analysisState } from '../analysisState'
import { relativeTime } from '../improvementClock'

const now = Date.parse('2026-03-29T11:00:00Z')
const last = '2026-03-29T00:00:00+01:00'
const next = '2026-03-29T14:00:00+02:00'
const health: CoveragePipelineHealthV2 = {
  schedule_status: 'scheduled',
  healthy: true,
  failures: [],
  latest_batch: null,
  rollout: {
    requested_mode: 'shadow',
    capture_enabled: true,
    assignment_enabled: false,
    read_v2_enabled: false,
    write_v2_enabled: false,
  },
  last_completed_at: last,
  next_run_at: next,
}
const batch = {
  id: 'batch',
  status: 'succeeded',
  candidate_count: 2,
  succeeded_count: 2,
  retryable_count: 0,
  dead_letter_count: 0,
  failure_class: '',
  failure_message: '',
  completed_at: last,
}

describe('Improvement analysis status', () => {
  it('uses elapsed time across a clock change and formats full relative units', () => {
    expect(relativeTime(Date.parse(last), now)).toBe('12 hours ago')
    expect(relativeTime(Date.parse(next), now)).toBe('in 1 hour')
    expect(relativeTime(now - 90000, now)).toBe('1 minute ago')
    expect(relativeTime(now - 1000, now)).toBe('just now')
  })
  it('distinguishes a new workspace from a missing schedule and a connection problem', () => {
    expect(
      analysisState({ ...health, last_completed_at: null }, now).tone,
    ).toBe('idle')
    expect(
      analysisState({ ...health, schedule_status: 'missing' }, now),
    ).toMatchObject({
      tone: 'warning',
      next: undefined,
      nextLabel: 'Not scheduled',
    })
    expect(analysisState(undefined, now)).toMatchObject({
      tone: 'warning',
      nextLabel: 'Unknown',
    })
    expect(
      analysisState(
        { ...health, rollout: { ...health.rollout, capture_enabled: false } },
        now,
      ).label,
    ).toBe('Analysis not enabled')
  })
  it('keeps the previous completion when a run starts, stalls, fails or retries', () => {
    expect(
      analysisState({ ...health, schedule_status: 'delayed' }, now),
    ).toMatchObject({ label: 'Analysis delayed', last, next: undefined })
    expect(analysisState(health, now)).toMatchObject({
      tone: 'good',
      last,
      next,
    })
    expect(
      analysisState(
        { ...health, latest_batch: { ...batch, status: 'running' } },
        now,
      ),
    ).toMatchObject({ tone: 'busy', last })
    expect(
      analysisState(
        {
          ...health,
          latest_batch: { ...batch, status: 'queued', created_at: last },
        },
        now,
      ).label,
    ).toBe('Analysis delayed')
    expect(
      analysisState(
        { ...health, latest_batch: { ...batch, status: 'failed' } },
        now,
      ),
    ).toMatchObject({ tone: 'error', last })
    expect(
      analysisState(
        {
          ...health,
          reanalysis_status: 'retrying',
          reanalysis_error: 'internal detail',
        },
        now,
      ).detail,
    ).not.toContain('internal detail')
    expect(
      analysisState(
        { ...health, last_completed_at: null, latest_batch: batch },
        now,
      ).last,
    ).toBe(last)
  })
  it('does not show a healthy state when intervention is needed', () => {
    expect(
      analysisState({ ...health, schedule_status: 'stopped' }, now),
    ).toMatchObject({ tone: 'error', next: undefined, last })
    expect(analysisState({ ...health, next_run_at: last }, now).label).toBe(
      'Analysis delayed',
    )
    expect(
      analysisState(
        {
          ...health,
          failure_counts: {
            dead_letter: 1,
            paused_configuration: 0,
            retryable: 0,
          },
        },
        now,
      ).tone,
    ).toBe('error')
    expect(
      analysisState(
        { ...health, rollout: { ...health.rollout, pause_reasons: ['pause'] } },
        now,
      ).tone,
    ).toBe('warning')
    expect(
      analysisState(
        {
          ...health,
          failure_counts: {
            dead_letter: 0,
            paused_configuration: 0,
            retryable: 2,
          },
        },
        now,
      ).label,
    ).toBe('Retry pending')
  })
})
