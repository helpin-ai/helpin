import type {
  CoverageRebuildProgress,
  SupportCoverageClusterRebuildResult,
  SupportCoverageClusterRebuildRun,
} from '@/lib/supportCoverageTypes'

export function isClusterRebuildResult(value: unknown): value is SupportCoverageClusterRebuildResult {
  if (!value || typeof value !== 'object') return false
  const result = value as Partial<SupportCoverageClusterRebuildResult>
  return (
    typeof result.run_id === 'string' &&
    result.run_id.length > 0 &&
    typeof result.gaps_scanned === 'number' &&
    typeof result.auto_merged === 'number' &&
    typeof result.suggestions_created === 'number'
  )
}

function pendingReview(count: number): string {
  return `${count} ${count === 1 ? 'pair' : 'pairs'} awaiting review`
}

function progressSummary(progress?: CoverageRebuildProgress): string | null {
  if (!progress || (progress.checked === progress.total && !progress.next)) return null
  const { checked, total, waiting, exhausted, next } = progress
  const parts = [`${checked} of ${total} ${total === 1 ? 'gap' : 'gaps'} checked`]
  if (progress.reused) parts.push(`${progress.reused.toLocaleString()} unchanged`)
  if (next && waiting > 0) parts.push(`${waiting} queued for retry`)
  if (next && !waiting) parts.push('More checks scheduled')
  if (exhausted || !next) {
    const count = next ? exhausted : total - checked
    parts.push(`${count} ${count === 1 ? 'gap needs' : 'gaps need'} a manual retry`)
  }
  return parts.join(' · ')
}

export function formatClusterRunSummary(run: SupportCoverageClusterRebuildRun): string {
  const progress = progressSummary(run.metadata?.progress)
  if (progress) return run.status === 'failed' ? progress : `${progress} · ${pendingReview(run.suggestions_created)}`
  if (run.status === 'failed') return 'Duplicate check failed'
  const missing = run.metadata?.missing_embeddings
  const merged = run.auto_merged > 0 ? `${run.auto_merged} merged · ` : ''
  const reused = run.metadata?.progress?.reused
  const unchanged = reused ? `${reused.toLocaleString()} unchanged · ` : ''
  const summary = unchanged + merged + pendingReview(run.suggestions_created)
  if (run.metadata?.embedding_status === 'partial') {
    if (typeof missing !== 'number' || missing <= 0) return `Partial check · ${summary}`
    return `${missing} ${missing === 1 ? 'gap' : 'gaps'} skipped · ${summary}`
  }
  return `${run.gaps_scanned} ${run.gaps_scanned === 1 ? 'gap' : 'gaps'} checked · ${summary}`
}

export function formatClusterRebuildSuccess(result: SupportCoverageClusterRebuildResult): string {
  const progress = progressSummary(result.progress)
  if (progress) return progress
  if (result.status === 'failed' || result.embedding_status === 'failed') {
    return `Duplicate check failed: ${result.embedding_error || 'gap comparison failed'}`
  }
  if (result.embedding_status === 'partial') {
    const missing = result.missing_embeddings
    const skipped = missing ? `${missing} ${missing === 1 ? 'gap' : 'gaps'}` : 'Some gaps'
    return `${skipped} could not be compared. Try checking for duplicates again later.`
  }
  const checked = `${result.gaps_scanned} ${result.gaps_scanned === 1 ? 'gap' : 'gaps'}`
  const merged = result.auto_merged > 0 ? `${result.auto_merged} merged, ` : ''
  return `Checked ${checked} for duplicates. ${merged}${result.kept_separate ?? 0} kept separate, ${pendingReview(result.suggestions_created)}.`
}
