import { describe, expect, it } from 'vitest'
import {
  formatClusterRebuildSuccess,
  formatClusterRunSummary,
  isClusterRebuildResult,
} from '@/lib/supportCoverageClusterRebuild'

describe('support coverage cluster rebuild response handling', () => {
  it('rejects missing or malformed rebuild results', () => {
    expect(isClusterRebuildResult(null)).toBe(false)
    expect(isClusterRebuildResult({})).toBe(false)
    expect(isClusterRebuildResult({ auto_merged: 0, suggestions_created: 0 })).toBe(false)
  })

  it('formats a real rebuild result with scanned count', () => {
    expect(
      formatClusterRebuildSuccess({
        run_id: 'run-1',
        status: 'completed',
        gaps_scanned: 12,
        clusters_found: 3,
        auto_merged: 0,
        kept_separate: 3,
        suggestions_created: 2,
        skipped: 0,
        embedding_status: 'complete',
        embeddings_created: 4,
        started_at: '2026-06-17T14:00:00Z',
        completed_at: '2026-06-17T14:00:02Z',
      }),
    ).toBe('Checked 12 gaps for duplicates. 3 kept separate, 2 pairs awaiting review.')
  })

  it('distinguishes resumable checks, automatic retries and exhausted retries', () => {
    const progress = { total: 1003, checked: 768, waiting: 0, exhausted: 0, next: '2026-06-18T12:00:00Z' }
    const run = {
      id: 'check', workspace_id: 'workspace', status: 'completed', gaps_scanned: 768, auto_merged: 0,
      suggestions_created: 1, clusters_found: 1, skipped: 0, error_message: null,
      started_at: '2026-06-17T14:00:00Z', completed_at: '2026-06-17T14:00:02Z',
    }
    expect(formatClusterRunSummary({ ...run, metadata: { progress } }))
      .toBe('768 of 1003 gaps checked · More checks scheduled · 1 pair awaiting review')
    expect(formatClusterRunSummary({
      ...run, gaps_scanned: 1, metadata: { progress: { total: 1, checked: 1, reused: 512, waiting: 0, exhausted: 0 } },
    })).toBe('1 gap checked · 512 unchanged · 1 pair awaiting review')
    expect(formatClusterRunSummary({
      ...run, status: 'failed', metadata: { progress: { ...progress, checked: 1002, waiting: 1 } },
    })).toBe('1002 of 1003 gaps checked · 1 queued for retry')
    expect(formatClusterRunSummary({
      ...run, status: 'failed', metadata: { progress: { ...progress, checked: 1002, exhausted: 1, next: undefined } },
    })).toBe('1002 of 1003 gaps checked · 1 gap needs a manual retry')
  })

  it('formats embedding failure as a failed rebuild', () => {
    expect(
      formatClusterRebuildSuccess({
        run_id: 'run-1',
        status: 'failed',
        gaps_scanned: 12,
        clusters_found: 0,
        auto_merged: 0,
        suggestions_created: 0,
        skipped: 0,
        embedding_status: 'failed',
        embedding_error: 'provider down',
        started_at: '2026-06-17T14:00:00Z',
      }),
    ).toBe('Duplicate check failed: provider down')
  })

  it('distinguishes historical merges, partial comparisons and failed runs', () => {
    const run = {
      id: 'check', workspace_id: 'workspace', status: 'completed', gaps_scanned: 3, auto_merged: 1,
      suggestions_created: 0, clusters_found: 1, skipped: 0, error_message: null,
      started_at: '2026-06-17T14:00:00Z', completed_at: '2026-06-17T14:00:02Z',
    }
    expect(formatClusterRunSummary(run)).toBe('3 gaps checked · 1 merged · 0 pairs awaiting review')
    expect(formatClusterRunSummary({
      ...run, auto_merged: 0, metadata: { embedding_status: 'partial', missing_embeddings: 2 },
    })).toBe('2 gaps skipped · 0 pairs awaiting review')
    expect(formatClusterRunSummary({ ...run, status: 'failed' })).toBe('Duplicate check failed')
  })
})
