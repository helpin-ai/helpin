import { describe, expect, it } from 'vitest'
import type { SupportCoverageGapDetail } from '@/lib/supportCoverageTypes'
import { improvementAgentAction } from '../improvementAgent'

const issue = {
  title: 'What is the refund window?',
  status: 'open',
  gap_kind: 'content',
  v1_gap_type: 'missing_article',
  evidence: [
    {
      excerpt: 'private conversation text',
      customer_email: 'private@example.test',
    },
  ],
  recommendations: [{ suggested_change: 'publish immediately' }],
  suggestions: [],
} as unknown as SupportCoverageGapDetail

describe('Support improvement prompts', () => {
  it.each([
    ['missing_article', 'draft the missing answer'],
    ['create_article', 'draft the missing answer'],
    ['weak_article', 'targeted edit'],
    ['update_article', 'targeted edit'],
    ['outdated_or_conflicting_article', 'replacing the inaccurate passage'],
  ] as const)('uses Quill for %s with Docs access', (type, goal) => {
    const gap = { ...issue, v1_gap_type: type }
    const { prompt } = improvementAgentAction(gap, true, true)
    expect(prompt).toContain(issue.title)
    expect(prompt).toContain('Quill')
    expect(prompt).toContain(goal)
    expect(prompt).toContain('unpublished')
    expect(prompt).toContain('open for review')
    expect(prompt).not.toMatch(/private|publish immediately/)
    const restricted = improvementAgentAction(gap, false, false)
    expect(restricted.prompt).not.toContain('Quill')
    expect(restricted.prompt).toContain('Suggest wording here')
  })

  it.each([
    ['add_data', 'account information'],
    ['add_action', 'Trace the failed step'],
    ['define_policy', 'Find the rule'],
    ['improve_workflow', 'process broke down'],
    ['update_website_page', 'website'],
    ['create_website_page', 'website'],
    ['no_fix', 'human handoff'],
  ] as const)(
    'uses the active %s recommendation before a generic type',
    (type, goal) => {
      const gap = {
        ...issue,
        recommendations: [
          {
            priority: 'primary',
            status: 'dismissed',
            recommendation_type: 'create_article',
          },
          { priority: 'primary', status: 'open', recommendation_type: type },
        ],
      } as SupportCoverageGapDetail
      const { prompt } = improvementAgentAction(gap, true, true)
      expect(prompt).toContain(goal)
      expect(prompt).not.toContain('Quill')
    },
  )

  it.each([
    ['data', 'missing access'],
    ['action', 'product bug'],
    ['policy', 'Do not invent a rule'],
  ])(
    'investigates %s without assuming it needs an article',
    (gap_kind, goal) => {
      const { prompt } = improvementAgentAction(
        { ...issue, gap_kind },
        true,
        true,
      )
      expect(prompt).toContain(goal)
      expect(prompt).not.toContain('Quill')
      if (gap_kind !== 'policy') expect(prompt).toContain('existing task first')
      expect(
        improvementAgentAction({ ...issue, gap_kind }, true, false).prompt,
      ).not.toContain('task')
    },
  )

  it('distinguishes existing guidance the AI cannot find from missing guidance', () => {
    const request = improvementAgentAction(
      { ...issue, failure_mode: 'no_retrieval' },
      true,
      true,
    )
    expect(request.prompt).toContain('visibility and search terms')
    expect(request.prompt).not.toContain('Quill')
  })

  it('keeps old document changes as history until another draft is saved after reopening', () => {
    const reopened = {
      ...issue,
      status_changed_at: '2026-03-20T14:00:00Z',
      suggestions: [
        {
          status: 'applied',
          result_document_id: 'old',
          applied_at: '2026-03-20T13:59:00Z',
        },
      ],
    } as SupportCoverageGapDetail
    expect(improvementAgentAction(reopened, true, true).prompt).toContain(
      'Quill',
    )
    reopened.suggestions.push({
      ...reopened.suggestions[0],
      result_document_id: 'new',
      applied_at: '2026-03-20T14:01:00Z',
    })
    expect(improvementAgentAction(reopened, true, true).label).toContain(
      'review the draft',
    )
  })

  it('reviews existing work and skips superseded proposals', () => {
    const prepared = {
      ...issue,
      suggestions: [{ status: 'draft', is_active: true }],
    } as SupportCoverageGapDetail
    expect(improvementAgentAction(prepared, true, true).prompt).toContain(
      'Do not create another draft',
    )
    prepared.suggestions[0].superseded_at = '2026-01-01'
    expect(improvementAgentAction(prepared, true, true).prompt).toContain(
      'Quill',
    )
    const saved = { ...issue, result_document_id: 'doc-1' }
    expect(improvementAgentAction(saved, true, true).label).toContain(
      'review the draft',
    )
    expect(
      improvementAgentAction(
        { ...saved, recurrence_reopened: true },
        true,
        true,
      ).prompt,
    ).toContain('Quill')
  })
})

it.each([
  ['bug', 'reproduction steps'],
  ['action_failed', 'attempted AI action'],
  ['incorrect_data', 'interpreted the available'],
  ['incorrect_knowledge', 'inaccurate statement'],
  ['outdated_knowledge', 'what changed'],
])('prepares an evidence-specific prompt for %s', (category, expected) => {
  expect(
    improvementAgentAction({ ...issue, gap_category: category }, true, true)
      .prompt,
  ).toContain(expected)
})
it('uses the actual published state of a previously saved draft', () => {
  const gap = {
    ...issue,
    result_document_id: 'doc',
    related_work: [
      { id: 'doc', kind: 'document', title: 'Refunds', status: 'published' },
    ],
  } as SupportCoverageGapDetail
  expect(improvementAgentAction(gap, true, true).label).toContain(
    'published answer',
  )
})
