import { describe, expect, it, vi } from 'vitest'
import { previewJobs, type ReplaySnapshot } from '../services/supportImprovementReplay'

vi.mock('../api', () => ({ api: {} }))

const first = { source_id: 'a', fingerprint: 'hash-a' }
const second = { source_id: 'b', fingerprint: 'hash-b' }
const comparison = { ...first, candidates: [{ id: 'b', score: 0.96 }] }
const snapshot: ReplaySnapshot = {
  revision: 'r1',
  policy: 'test',
  captured_at: '2026-01-01',
  items: [
    {
      id: 'a',
      title: 'Renewal settings',
      facts: { request: 'Turn off renewal' },
      following: false,
      version: 'v1',
      proposal_version: 'v1',
    },
    {
      id: 'b',
      title: 'Explain refunds',
      facts: { request: 'Refund eligibility' },
      following: false,
      version: 'v2',
      hold: 'Clarify audience',
    },
  ],
  baseline: {
    open: 2,
    visible: 2,
    evidence: 2,
    conversations: 1,
    known_customers: 1,
    repeat_analyses: 1,
    other_signals: 0,
    singletons: 2,
    drafts: 0,
    following: 0,
    missing_vectors: 0,
    explicit_exclusions: 0,
    queue: { pending: 0, stale: 0, eligible: 0, retried: 0 },
  },
  analyses: [first, second],
  comparisons: [comparison],
  arrivals: [second],
  results: [{ kind: 'compare', id: 'a', fingerprint: 'hash-a' }],
  report: {
    remaining: 2,
    combined: 0,
    splits: 0,
    additional_items: 0,
    pending: 0,
    unresolved: 1,
    excluded: 0,
    mapping: null,
  },
  attachment_report: { attached: 0, pending: 1, mapping: null },
}

describe('private improvement checks', () => {
  it('reuses decisions for the same operation and keeps the previous prompt independent', () => {
    expect(previewJobs(snapshot, 'compare')).toEqual([])
    expect(previewJobs(snapshot, 'baseline')).toEqual([comparison])
    expect(previewJobs(snapshot, 'attach')).toEqual([second])
    expect(previewJobs(snapshot, 'analyze')).toEqual([first, second])
  })
  it('withholds uncertain items from proposed edits and never submits free text', () => {
    expect(previewJobs(snapshot, 'propose')).toEqual([{ source_id: 'a', fingerprint: 'v1' }])
    expect(previewJobs({ ...snapshot, comparisons: null }, 'baseline')).toEqual([])
  })
  it('does not resubmit a deferred check on page refresh', () => {
    const deferred: ReplaySnapshot = {
      ...snapshot,
      results: [{ kind: 'attach', id: 'b', fingerprint: 'hash-b', error: 'schema' }],
    }
    expect(previewJobs(deferred, 'attach')).toEqual([])
  })
})
