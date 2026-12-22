import { api } from '../api'
import { unwrapRequired } from '../queryUtils'

export type ReplayQuery = {
  source_id: string
  origin_id?: string
  fingerprint: string
  candidates?:
    | {
        id: string
        origin_id?: string
        same_thread?: boolean
        shared_source?: boolean
        score: number
      }[]
    | null
}

type Source = {
  conversation_id: string
  display_id: number
  message_id?: string
  customer_at?: string
  channel: string
  warning?: string
  question?: string
  ai_answer?: string
  answer?: string
}

export type PreviewItem = {
  id: string
  origin_id?: string
  title: string
  version: string
  proposal_version?: string
  following: boolean
  facts: {
    request: string
    missing?: string
    ai_failure?: string
    observed_response?: string
    proposed_change?: string
    conditions?: string
    source?: string
    unknowns?: string
  }
  sources?: Source[]
  citations?: { conversation_id: string; message_id: string; customer_at: string }[]
  documents?: string[]
  evidence?: string[]
  drafts?: number
  follows?: number
  decisions?: number
  hold?: string
  exclusion?: string
  issues?: {
    request: string
    change: string
    conditions: string
    messages: string[]
    source_quote?: string
  }[]
}

export type ReplayKind = 'analyze' | 'compare' | 'attach' | 'baseline' | 'propose'

export type CheckResult = {
  kind: ReplayKind
  id: string
  fingerprint: string
  error?: string
  cached?: boolean
  escalated?: boolean
  escalation_reason?: string
  extraction?: { status: string; reason: string }
  decisions?: {
    id: string
    verdict: string
    confidence: number
    reason: string
    change: string
    scope: string
  }[]
  proposal?: { action: string; change: string; basis: string; test: string; unknowns: string }
  baseline?: { match_id: string; confidence: number; decided?: boolean }
  usage?: {
    operation: string
    model: string
    input_tokens: number
    output_tokens: number
    charged_microusd: number
    latency_ms: number
    unsettled?: boolean
  }[]
}

export type ReplayMapping = {
  id: string
  target: string
  review_target?: string
  outcome: 'unchanged' | 'combine' | 'attach' | 'review' | 'pending' | 'excluded' | 'split'
  change?: string
  reason?: string
  scope?: string
  conversations: number
}

export type ReplaySnapshot = {
  retained_usage?: {
    checks: number
    charged_microusd: number
    unsettled: number
    from: string
  }
  policy: string
  report_version?: string
  revision: string
  captured_at: string
  baseline: {
    open: number
    visible: number
    evidence: number
    conversations: number
    known_customers: number
    repeat_analyses: number
    withheld?: { spam: number; merged: number; missing: number }
    other_signals: number
    singletons: number
    drafts: number
    following: number
    missing_vectors: number
    explicit_exclusions: number
    queue: {
      pending: number
      stale: number
      eligible: number
      retried: number
      waiting?: number
      needs_review?: number
      in_progress?: number
      oldest?: string
    }
  }
  items: PreviewItem[]
  changes?: PreviewItem[]
  analyses: ReplayQuery[]
  comparisons: ReplayQuery[] | null
  results: CheckResult[]
  arrivals: ReplayQuery[] | null
  attachment_report: {
    attached: number
    pending: number
    unresolved?: number
    mapping: ReplayMapping[] | null
    changes?: ReplayMapping[]
  }
  report: {
    remaining: number
    combined: number
    splits: number
    additional_items: number
    pending: number
    unresolved: number
    excluded: number
    mapping: ReplayMapping[] | null
    changes?: ReplayMapping[]
  }
}

// Keep isolated evidence failures in the report. Pause on recurring invalid
// answers or any error that could affect the next request or its cost.
export function previewStep(result: CheckResult, consecutive = 0) {
  const calls = result.usage ?? []
  const spent = result.cached ? 0 : calls.reduce((sum, u) => sum + u.charged_microusd, 0)
  const uncertain =
    (!result.cached && !result.error && !calls.length) ||
    calls.some(
      (u) => u.unsettled || !Number.isSafeInteger(u.charged_microusd) || u.charged_microusd < 0,
    )
  let problem = ''
  if (uncertain) problem = 'Usage could not be verified. Checks paused.'
  else if (result.error === 'budget') problem = 'The next call would exceed this limit.'
  else if (
    result.error &&
    (!['schema', 'input_limit', 'missing_source'].includes(result.error) || consecutive >= 2)
  ) {
    problem = `Checks paused after a deferred check (${result.error}).`
  }
  return {
    spent: Number.isSafeInteger(spent) && spent >= 0 ? spent : 0,
    consecutive: result.error ? consecutive + 1 : 0,
    problem,
  }
}

export function previewJobs(snapshot: ReplaySnapshot, kind: ReplayKind) {
  const done = new Set(snapshot.results.filter((r) => r.kind === kind).map((r) => r.id))
  const queries =
    kind === 'analyze'
      ? snapshot.analyses
      : kind === 'propose'
        ? [...snapshot.items, ...(snapshot.changes ?? [])]
            .filter((i) => !i.hold && !i.exclusion && i.proposal_version)
            .map((i) => ({
              source_id: i.id,
              ...(i.origin_id ? { origin_id: i.origin_id } : {}),
              fingerprint: i.proposal_version!,
            }))
        : kind === 'attach'
          ? (snapshot.arrivals ?? [])
          : (snapshot.comparisons ?? [])
  return queries.filter((q) => !done.has(q.source_id))
}

export async function getImprovementReplay(workspace: string) {
  return unwrapRequired(
    await api.get<ReplaySnapshot>(
      `/support/improvements/replay?workspace_id=${encodeURIComponent(workspace)}`,
    ),
    'Improvement snapshot',
  )
}

export async function checkImprovement(
  workspace: string,
  kind: ReplayKind,
  query: ReplayQuery,
  budget: number,
) {
  return unwrapRequired(
    await api.post<CheckResult>(
      `/support/improvements/replay/check?workspace_id=${encodeURIComponent(workspace)}`,
      { kind, query, budget_microusd: Math.min(budget, 1_000_000) },
    ),
    'Improvement check',
  )
}

export function exportImprovementReplay(snapshot: ReplaySnapshot, slug: string) {
  const file = new Blob([JSON.stringify(snapshot)], { type: 'application/json' })
  const url = URL.createObjectURL(file)
  const link = document.createElement('a')
  link.download = `improvement-review-${slug}-${snapshot.revision.slice(0, 10)}.json`
  link.href = url
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 30_000)
}
