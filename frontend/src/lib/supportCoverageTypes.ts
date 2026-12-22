// --- Gap types ---

export type SupportCoverageV1GapType =
  | 'missing_article'
  | 'weak_article'
  | 'outdated_or_conflicting_article'
  | 'needs_review'
  // Daily analysis also records its primary recommendation in this field.
  | 'create_article'
  | 'update_article'
  | 'create_website_page'
  | 'update_website_page'
  | 'add_data'
  | 'add_action'
  | 'define_policy'
  | 'improve_workflow'
  | 'no_fix'

export type SupportCoverageGapStatus =
  | 'open'
  | 'done'
  | 'rejected'

// --- DTOs ---

export interface SupportCoverageGapListItem {
  human_after_ai_30d?: number
  improvement_category?: string
  work_statuses?: string[]
  has_agent_chat?: boolean
  status_changed_at?: string | null
  follow_decision?: string
  followed_at?: string
  new_conversations?: number
  id: string
  workspace_id: string
  topic_id: string | null
  dedupe_key: string
  gap_category: string
  v1_gap_type: SupportCoverageV1GapType
  title: string
  issue_key: string
  status: SupportCoverageGapStatus
  confidence: number
  evidence_count: number
  evidence_30d: number
  conversations_30d?: number
  conversations_all?: number
  evidence_records_30d?: number
  evidence_all?: number
  distinct_customers_30d?: number
  distinct_customers_all?: number
  impact_score?: number
  impact_explanation?: string
  impact_tier: 'low' | 'medium' | 'high'
  gap_kind: string
  closed_at: string | null
  closed_evidence_count: number | null
  result_document_id: string | null
  rejection_reason: string | null
  failure_mode: string
  source_signal: string
  first_seen_at: string
  last_seen_at: string
  topic_title: string
  canonical_title: string
  suggestion_count: number
  related_article_id: string | null
  nearest_content_score?: number
  nearest_content_title?: string
  embedding_provider?: string
  embedding_model?: string
  embedding_version?: string
  embedding_updated_at?: string | null
  split_review_needed?: boolean
  recurrence_reopened?: boolean
}

export interface SupportGapEvidence {
  conversation_number?: number
  conversation_title?: string
  id: string
  gap_id: string
  evidence_type: string
  conversation_id: string | null
  message_id: string | null
  document_id: string | null
  source_signal: string
  excerpt: string
  sender_role: string
  customer_name?: string
  customer_email?: string
  metadata?: { customer_need?: string; ai_failure?: string } | null
  created_at: string
}

export interface SupportGapSuggestion {
  id: string
  gap_id: string
  suggestion_type: string
  status: string
  is_active: boolean
  superseded_at: string | null
  title: string
  content: unknown
  evidence_summary: string
  target_collection_id?: string | null
  target_space_id: string | null
  target_document_id: string | null
  target_document_title?: string | null
  result_document_id: string | null
  applied_at: string | null
  created_at: string
}

export interface SupportCoverageAnalysisExplanation {
  customer_need: string
  ai_failure: string
  human_resolution: string
  decision_reason: string
}

export interface SupportCoverageRecommendation {
  id: string
  workspace_id: string
  gap_id: string
  analysis_id: string | null
  recommendation_type: string
  target_type: string
  target_id: string | null
  target_title: string
  target_url: string
  priority: 'primary' | 'secondary' | string
  status: 'open' | 'accepted' | 'dismissed' | 'applied' | string
  rationale: string
  suggested_change: string
  implementation_notes: string
  suggestion_id: string | null
  created_at: string
  updated_at: string
}

export interface SupportImprovementWork {
  kind: 'document' | 'task'
  id: string
  title: string
  status: string
  proposal_ids?: string[]
  conversation_ids?: string[]
  team?: string
  owners?: string[]
}

export interface SupportCoverageGapDetail {
  gap_category?: string
  agent_chat?: 'continue' | 'read_only'
  related_work?: SupportImprovementWork[]
  id: string
  workspace_id: string
  v1_gap_type: SupportCoverageV1GapType
  title: string
  issue_key: string
  status: SupportCoverageGapStatus
  confidence: number
  evidence_count: number
  evidence_30d?: number
  conversations_30d?: number
  conversations_all?: number
  evidence_records_30d?: number
  evidence_all?: number
  distinct_customers_30d?: number
  distinct_customers_all?: number
  impact_score?: number
  impact_explanation?: string
  gap_kind: string
  closed_at: string | null
  closed_evidence_count: number | null
  result_document_id: string | null
  rejection_reason: string | null
  failure_mode: string
  nearest_content_score?: number
  nearest_content_title?: string
  embedding_provider?: string
  embedding_model?: string
  embedding_version?: string
  embedding_updated_at?: string | null
  split_review_needed?: boolean
  recurrence_reopened?: boolean
  first_seen_at: string
  last_seen_at: string
  status_changed_by: string | null
  status_changed_at: string | null
  status_changed_by_name: string
  issue_resolved: boolean | null
  topic_title: string
  analysis_explanation?: SupportCoverageAnalysisExplanation | null
  recommendations: SupportCoverageRecommendation[]
  evidence: SupportGapEvidence[]
  suggestions: SupportGapSuggestion[]
  related_articles: { id: string; gap_id: string; document_id: string; article_title: string }[]
}

export interface CoverageRebuildProgress {
  total: number
  checked: number
  /** Previous results that still match the current gap and inbox. */
  reused?: number
  waiting: number
  exhausted: number
  next?: string
}

export interface SupportCoverageClusterRebuildRun {
  id: string
  workspace_id: string
  status: 'running' | 'completed' | 'failed' | string
  gaps_scanned: number
  clusters_found: number
  auto_merged: number
  suggestions_created: number
  skipped: number
  error_message: string | null
  metadata?: (Record<string, unknown> & { progress?: CoverageRebuildProgress }) | null
  started_at: string
  completed_at: string | null
}

export interface SupportCoverageClusterRebuildResult {
  progress?: CoverageRebuildProgress
  run_id: string
  status: string
  gaps_scanned: number
  clusters_found: number
  auto_merged: number
  /** Pairs the AI judged to be different needs. */
  kept_separate?: number
  /** Merge suggestions still waiting for a person after the check. */
  suggestions_created: number
  skipped: number
  embedding_status?: string
  embedding_error?: string
  embeddings_created?: number
  missing_embeddings?: number
  started_at: string
  completed_at?: string | null
}

export interface SupportCoverageGapMergeSuggestion {
  id: string
  workspace_id: string
  run_id: string | null
  source_gap_id: string
  target_gap_id: string
  status: 'pending' | 'applied' | 'dismissed' | string
  similarity_score: number
  reason: string
  combined_evidence_count: number
  source_gap?: {
    id: string
    title: string
    evidence_count: number
  } | null
  target_gap?: {
    id: string
    title: string
    evidence_count: number
  } | null
  created_at: string
}

export interface SupportCoverageSummary {
  unreviewed_detection_count?: number
  new_gaps_this_week: number
  top_recurring_gaps: number
  gaps_fixed_this_week: number
  total_open_gaps: number
  total_evidence_count: number
  handoffs_after_fixes: number
  last_analyzed_at?: string | null
}

export interface SupportConversationCoverageState {
  docs_issue_feedback_submitted: boolean
  docs_issue_value: boolean | null
  gap_id: string | null
}

export interface SupportCoverageGapListResponse {
  items: SupportCoverageGapListItem[]
  total: number
}

export interface CoverageAnalysisAttemptV2 {
  id: string
  source_kind: string
  source_id: string
  status: string
  stage: string
  failure_class: string
  failure_message: string
  retry_budget_used: number
  created_at: string
}

export interface CoverageBatchV2 {
  started_at?: string | null
  created_at?: string
  id: string
  status: string
  candidate_count: number
  succeeded_count: number
  retryable_count: number
  dead_letter_count: number
  failure_class: string
  failure_message: string
  completed_at?: string | null
}

export interface CoveragePipelineHealthV2 {
  last_completed_at?: string | null
  reanalysis_status?: 'queued' | 'running' | 'retrying' | 'failed' | 'unavailable'
  /** Attempt number of the reassessment in progress; 1 is the first try. */
  reanalysis_attempt?: number
  /** Why the latest reassessment failed, or why its last attempt failed. */
  reanalysis_error?: string
  schedule_status?: 'scheduled' | 'missing' | 'stopped' | 'delayed'
  /** When the next automatic analysis starts; absent while one is running. */
  next_run_at?: string | null
  latest_batch: CoverageBatchV2 | null
  /** Current unresolved sources across all batches. Older servers only return the sample. */
  failure_counts?: { dead_letter: number; paused_configuration: number; retryable: number }
  /** At most 25 diagnostics, with failures needing attention first. */
  failures: CoverageAnalysisAttemptV2[]
  /** False only when a person needs to act; automatic retries do not count. */
  healthy: boolean
  rollout: {
    requested_mode: 'disabled' | 'shadow' | 'v2_read' | 'v2_write'
    capture_enabled: boolean
    assignment_enabled: boolean
    read_v2_enabled: boolean
    write_v2_enabled: boolean
    pause_reasons?: string[]
  }
}

export const V1_GAP_TYPE_LABELS: Record<SupportCoverageV1GapType, string> = {
  missing_article: 'Missing Article',
  weak_article: 'Weak Article',
  outdated_or_conflicting_article: 'Outdated / Conflicting',
  needs_review: 'Unclassified',
  create_article: 'Missing article',
  update_article: 'Article needs changes',
  create_website_page: 'Missing website page',
  update_website_page: 'Website page needs changes',
  add_data: 'AI needs data',
  add_action: 'AI needs a capability',
  define_policy: 'Unclear policy',
  improve_workflow: 'Process needs changes',
  no_fix: 'No change suggested',
}

// Gap kind is the high-level grouping (content, data, action/policy).
// gap_category is the granular sub-type — we map it to one of 3 kinds for display.
export const GAP_KIND_LABELS: Record<string, string> = {
  content: 'Content',
  data: 'Data',
  action: 'Action',
  policy: 'Action',
}

export const GAP_KIND_DESCRIPTIONS: Record<string, string> = {
  content: 'Missing or incomplete docs and knowledge',
  data: 'AI lacked customer or account data',
  action: 'AI couldn\'t perform the required operation',
}

export const GAP_KIND_COLORS: Record<string, { bg: string; text: string; border: string; dot: string }> = {
  content: { bg: 'bg-blue-50 dark:bg-blue-950/30', text: 'text-blue-700 dark:text-blue-400', border: 'border-blue-200 dark:border-blue-800', dot: 'bg-blue-500' },
  data: { bg: 'bg-amber-50 dark:bg-amber-950/30', text: 'text-amber-700 dark:text-amber-400', border: 'border-amber-200 dark:border-amber-800', dot: 'bg-amber-500' },
  action: { bg: 'bg-purple-50 dark:bg-purple-950/30', text: 'text-purple-700 dark:text-purple-400', border: 'border-purple-200 dark:border-purple-800', dot: 'bg-purple-500' },
  policy: { bg: 'bg-purple-50 dark:bg-purple-950/30', text: 'text-purple-700 dark:text-purple-400', border: 'border-purple-200 dark:border-purple-800', dot: 'bg-purple-500' },
}

// Resolve gap_kind to display kind (policy → action).
export function resolveGapKindDisplay(gapKind: string): string {
  if (gapKind === 'policy') return 'action'
  return gapKind || 'content'
}

export const GAP_STATUS_LABELS: Record<SupportCoverageGapStatus, string> = {
  open: 'Open',
  done: 'Done',
  rejected: 'Rejected',
}

export interface CoverageSuggestionReview {
  route?: 'create_article' | 'update_article' | 'replace_block'
  block_id?: string
  revision?: number
  target_document_id?: string
  target_space_id?: string
  target_collection_id?: string
  title?: string
  content?: unknown
}
