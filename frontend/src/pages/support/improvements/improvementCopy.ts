import type {
  SupportCoverageGapListItem,
  SupportCoverageGapDetail,
} from '@/lib/supportCoverageTypes'

export function reviewAction(
  item: Pick<
    SupportCoverageGapListItem,
    'gap_kind' | 'v1_gap_type' | 'related_article_id'
  >,
) {
  switch (item.v1_gap_type) {
    case 'no_fix':
      return 'Review whether a change is needed'
    case 'improve_workflow':
      return 'Review a support process'
    case 'create_website_page':
    case 'update_website_page':
      return 'Check website guidance'
    case 'add_data':
      return 'Check what data the AI needs'
    case 'add_action':
      return 'Check what the AI can do'
    case 'define_policy':
      return 'Clarify a policy'
  }
  switch (item.gap_kind) {
    case 'data':
      return 'Check what data the AI needs'
    case 'policy':
      return 'Clarify a policy'
    case 'action':
      return 'Investigate why the AI couldn’t act'
    default:
      if (
        item.v1_gap_type === 'missing_article' ||
        item.v1_gap_type === 'create_article'
      )
        return 'Write a missing answer'
      if (
        item.related_article_id ||
        item.v1_gap_type === 'update_article' ||
        item.v1_gap_type === 'weak_article' ||
        item.v1_gap_type === 'outdated_or_conflicting_article'
      )
        return 'Check an existing answer'
      return 'Review a customer question'
  }
}

export function conversationCount(count: number) {
  return `${count} conversation${count === 1 ? '' : 's'}`
}

export function followUpdate(
  item: SupportCoverageGapListItem,
  savedDraft = false,
) {
  if (item.new_conversations)
    return `${conversationCount(item.new_conversations)} since you followed`
  if (item.recurrence_reopened && item.status === 'open')
    return 'The issue was reopened'
  if (item.status === 'done') return 'Marked resolved'
  if (item.status === 'rejected') return 'Closed without a fix'
  if (item.follow_decision === 'kept_answer')
    return 'You kept the current answer'
  if (item.result_document_id || savedDraft) return 'A document draft was saved'
  return 'No new conversations since you followed'
}

export function nextStep(gap: SupportCoverageGapDetail) {
  const open = gap.recommendations?.filter((rec) => rec.status === 'open')
  const recommendation =
    open?.find((rec) => rec.priority === 'primary') ?? open?.[0]
  if (recommendation?.suggested_change.trim())
    return recommendation.suggested_change.trim()
  if (gap.gap_category === 'bug' || gap.failure_mode === 'product_bug')
    return 'Check the steps to reproduce the bug and whether a task already covers it.'
  if (gap.gap_category === 'incorrect_data')
    return 'Check how the AI interpreted the account data and which value it should have used.'
  if (gap.gap_category === 'action_failed')
    return 'Check the AI action, its inputs and the error it returned.'
  if (
    gap.gap_category === 'outdated_knowledge' ||
    gap.gap_category === 'incorrect_knowledge' ||
    gap.v1_gap_type === 'outdated_or_conflicting_article'
  )
    return 'Confirm which answer is correct and replace the outdated wording in the original article.'
  if (gap.failure_mode === 'no_retrieval')
    return 'Check why the AI couldn’t find the existing answer.'
  if (
    gap.v1_gap_type === 'no_fix' ||
    gap.failure_mode === 'customer_requested_human'
  )
    return 'Check whether the handoff was appropriate. If no change is needed, you can ignore this improvement.'
  switch (gap.gap_kind) {
    case 'action':
      return 'Check which step failed and who can complete it for the customer.'
    case 'data':
      return 'Find the information the customer needed and check whether the agent can access it.'
    case 'policy':
      return 'Confirm which rule applies and when a teammate should take over.'
    default:
      return gap.related_articles?.length
        ? 'Compare the customer’s question with the linked guide. Check whether the answer is missing or hard to find.'
        : 'Check for an existing answer before drafting guidance for the next customer.'
  }
}

export function recordDate(date: string) {
  return new Date(date).toLocaleDateString(undefined, {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
  })
}
