import {
  currentSavedSuggestion,
  hasSavedCoverageDraft,
} from '@/components/support/coverage/coverageUi'
import type { SupportCoverageGapDetail } from '@/lib/supportCoverageTypes'

// The dock attaches the authorized evidence separately. Keep customer messages,
// names, private account values and generated recommendations out of the input.
export function improvementHasDraft(gap: SupportCoverageGapDetail) {
  const documents =
    gap.related_work?.filter((item) => item.kind === 'document') ?? []
  if (
    documents.some((d) => ['draft', 'unpublished_changes'].includes(d.status))
  )
    return true
  const savedID =
    currentSavedSuggestion(gap)?.result_document_id ?? gap.result_document_id
  return hasSavedCoverageDraft(gap) && !documents.some((d) => d.id === savedID)
}

export function improvementAgentAction(
  gap: SupportCoverageGapDetail,
  canEditDocs: boolean,
  canReadTasks: boolean,
) {
  const subject = gap.title.replace(/\s+/g, ' ').trim().slice(0, 160)
  const issue = subject
    ? `Investigate ${JSON.stringify(subject)}.`
    : 'Investigate this improvement.'
  function action(label: string, request: string) {
    return {
      label: `Ask Agent to ${label}`,
      prompt: [
        issue,
        'Use the linked evidence.',
        request,
        'Cite sources and leave this open for review.',
      ].join(' '),
    }
  }
  const investigate = (request: string) => action('investigate', request)
  const quill = (label: string, request: string, assignment: string) =>
    canEditDocs
      ? action(
          label,
          `${request} If confirmed, ask Quill to ${assignment} Keep the work unpublished.`,
        )
      : investigate(`${request} Suggest wording here for a Docs editor.`)

  const proposal = gap.suggestions?.some(
    (s) => s.status === 'draft' && s.is_active !== false && !s.superseded_at,
  )
  if (proposal || improvementHasDraft(gap)) {
    return action(
      'review the draft',
      'Check the existing draft against the original question and current guidance. Link it, flag gaps and suggest precise corrections here. Do not create another draft or publish.',
    )
  }
  if (
    gap.related_work?.some(
      (d) => d.kind === 'document' && d.status === 'published',
    ) &&
    gap.gap_kind === 'content'
  ) {
    return action(
      'check the published answer',
      'Compare the linked published guidance with the customer’s question. Flag anything still missing or incorrect. Do not create another article or publish changes.',
    )
  }
  const tasks = canReadTasks
    ? 'Check for an existing task first. Link it or suggest one here.'
    : 'Suggest the next step and who can take it.'
  const recommendation =
    gap.recommendations?.find(
      (rec) =>
        rec.priority === 'primary' && ['open', 'draft'].includes(rec.status),
    )?.recommendation_type || gap.v1_gap_type
  if (
    recommendation === 'no_fix' ||
    gap.failure_mode === 'customer_requested_human'
  ) {
    return investigate(
      'Check whether a human handoff was appropriate. Explain whether anything should change and why. Do not start work or change the status.',
    )
  }
  if (gap.gap_category === 'bug' || gap.failure_mode === 'product_bug')
    return investigate(
      `Verify the bug against expected behavior. Summarize reproduction steps, impact and any workaround. ${tasks}`,
    )
  if (gap.gap_category === 'action_failed')
    return investigate(
      `Trace the attempted AI action. Check its inputs, permissions and error before suggesting a safe fix. ${tasks}`,
    )
  if (gap.gap_category === 'incorrect_data')
    return investigate(
      `Check how the AI interpreted the available account data. Explain the mistake and how to prevent it without disclosing private values. ${tasks}`,
    )
  if (
    gap.gap_category === 'incorrect_knowledge' ||
    gap.gap_category === 'outdated_knowledge'
  )
    return quill(
      'propose a correction',
      gap.gap_category === 'outdated_knowledge'
        ? 'Verify what changed and when against current authoritative guidance.'
        : 'Verify the inaccurate statement against an authoritative source. If unsure, ask me.',
      'propose replacing the inaccurate passage in place.',
    )
  if (recommendation === 'improve_workflow') {
    return investigate(
      `Identify where the handoff or process broke down and which step the AI or a teammate should handle differently. ${tasks}`,
    )
  }
  if (
    recommendation === 'create_website_page' ||
    recommendation === 'update_website_page'
  ) {
    return investigate(
      'Compare the website with the authoritative guidance. Suggest wording and where it belongs. Do not publish changes.',
    )
  }
  const kind =
    recommendation === 'add_data'
      ? 'data'
      : recommendation === 'add_action'
        ? 'action'
        : recommendation === 'define_policy'
          ? 'policy'
          : gap.gap_kind
  switch (kind) {
    case 'data':
      return investigate(
        `Which account information did the AI need? Check for missing data, missing access or incorrect use. Suggest a fix without exposing private values. ${tasks}`,
      )
    case 'action':
      return investigate(
        `Trace the failed step. Was the AI missing a capability or permission, using it incorrectly, or blocked by a product bug? Recommend a fix. ${tasks}`,
      )
    case 'policy':
      return investigate(
        'Find the rule that applies and when a teammate must step in. If the policy is unclear, ask for the specific decision needed. Do not invent a rule.',
      )
  }
  if (gap.v1_gap_type === 'outdated_or_conflicting_article') {
    return quill(
      'propose a correction',
      'Check the conflicting guidance against an authoritative source. If unsure, ask me.',
      'propose replacing the inaccurate passage in place.',
    )
  }
  if (gap.failure_mode === 'no_retrieval') {
    return investigate(
      'Check whether correct guidance already exists. Inspect publication, visibility and search terms. Recommend how the AI can find it without duplicating the article.',
    )
  }
  if (
    recommendation === 'update_article' ||
    gap.v1_gap_type === 'weak_article' ||
    gap.failure_mode === 'weak_retrieval'
  ) {
    return quill(
      'improve the answer',
      'Compare the existing article with the solution that helped the customer. Identify what is missing.',
      'propose a targeted edit to the existing article.',
    )
  }
  if (
    recommendation === 'create_article' ||
    gap.v1_gap_type === 'missing_article' ||
    gap.failure_mode === 'missing_content'
  ) {
    return quill(
      'draft an answer',
      'Search existing guidance first and confirm what solved the problem.',
      'draft the missing answer, reusing an existing article where possible.',
    )
  }
  return investigate(
    `Check the evidence before assuming this needs a new article. Identify the cause and propose a fix or ask for the missing fact. ${tasks}`,
  )
}
