// @vitest-environment jsdom
import { act, useState, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { SupportReportOverview, SupportReportSummary, SupportReportTopic } from '@/lib/supportReportTypes'

const mockOverview = vi.fn()
const mockExport = vi.fn()
const mockSLAConversations = vi.fn()
const mockOlderQuestions = vi.fn()

vi.mock('@/hooks/queries/useSupport', () => ({
  useInboxScopes: () => ({
    data: { shared_inbox: { id: 'shared', name: 'Shared inbox' }, mailboxes: [{ id: 'mailbox-1', name: 'Billing' }] },
  }),
}))
vi.mock('@/hooks/queries/useSupportReports', () => ({
  useSupportReportOverview: (...args: unknown[]) => mockOverview(...args),
  useOlderUnansweredQuestions: (...args: unknown[]) => mockOlderQuestions(...args),
  useSupportReportSLAConversations: (...args: unknown[]) => mockSLAConversations(...args),
}))
vi.mock('@/lib/services/supportReportsService', () => ({
  supportReportsService: { exportConversations: (...args: unknown[]) => mockExport(...args) },
}))
vi.mock('@/stores/workspaceStore', () => ({
  useWorkspaceStore: (selector: (state: unknown) => unknown) => selector({ currentWorkspace: { id: 'ws-1', slug: 'acme' } }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, params, search, className, children }: { to: string; params: Record<string, string>; search?: Record<string, string | undefined>; className?: string; children: ReactNode }) => {
    const path = to.replace(/\$(\w+)/g, (_, key: string) => params[key])
    if (!search) return <a className={className} href={path}>{children}</a>
    const query = new URLSearchParams(Object.entries(search).filter((entry): entry is [string, string] => entry[1] !== undefined))
    return <a className={className} href={`${path}?${query}`}>{children}</a>
  },
}))

import { TooltipProvider } from '@/components/ui/tooltip'
import type { SupportReportSearch } from '@/lib/supportReportFormat'
import { SupportReportsPage } from '../SupportReportsPage'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

function Reports({ initial = {} }: { initial?: SupportReportSearch }) {
  const [search, setSearch] = useState(initial)
  return <SupportReportsPage search={search} onChange={(changes) => setSearch((current) => ({ ...current, ...changes }))} />
}

function summary(overrides: Partial<SupportReportSummary> = {}): SupportReportSummary {
  const duration = { count: 0, median_seconds: null, p90_seconds: null }
  return {
    conversations_created: 0, conversations_resolved: 0, resolved_by_ai: 0, resolved_by_human: 0,
    first_response: duration, first_human_response: duration, resolution: duration,
    ai_involved: 0, ai_resolved: 0, ai_resolved_confirmed: 0, ai_resolved_assumed: 0, ai_handoffs: 0,
    ai_involvement_rate: null, ai_resolution_rate: null, ai_handoff_rate: null,
    csat_responses: 0, csat_average: null, csat_positive_rate: null,
    ...overrides,
  }
}

function topic(overrides: Partial<SupportReportTopic> = {}): SupportReportTopic {
  const duration = { count: 0, median_seconds: null, p90_seconds: null }
  return {
    tag_id: '', name: '', color: null, conversations_created: 0, previous_conversations_created: 0, ai_involved: 0,
    ai_resolved: 0, ai_handoffs: 0, ai_resolution_rate: null, ai_handoff_rate: null, first_human_response: duration, resolution: duration,
    csat_responses: 0, csat_average: null,
    ...overrides,
  }
}

const report: SupportReportOverview = {
  range: { from: '2026-10-01T00:00:00Z', to: '2026-10-08T00:00:00Z', previous_from: '2026-09-24T00:00:00Z', previous_to: '2026-10-01T00:00:00Z', timezone: 'UTC' },
  summary: summary({
    conversations_created: 12, conversations_resolved: 9,
    first_human_response: { count: 6, median_seconds: 600, p90_seconds: 7200 },
    resolution: { count: 9, median_seconds: 5400, p90_seconds: 86400 },
    ai_involved: 8, ai_resolved: 4, ai_resolved_confirmed: 3, ai_resolved_assumed: 1, ai_handoffs: 2,
    ai_resolution_rate: 0.5, ai_involvement_rate: 0.6667, ai_handoff_rate: 0.25,
    csat_responses: 3, csat_average: 4.3, csat_positive_rate: 0.6667,
  }),
  previous: summary({ conversations_created: 10, conversations_resolved: 9, first_human_response: { count: 4, median_seconds: 900, p90_seconds: 900 } }),
  daily: [
    { date: '2026-10-01', conversations_created: 3, conversations_resolved: 1, resolved_by_ai: 1, median_first_human_response_seconds: 300 },
    { date: '2026-10-02', conversations_created: 1, conversations_resolved: 2, resolved_by_ai: 0, median_first_human_response_seconds: null },
  ],
  // Billing and Login overlap: their rows add up to more than 12.
  topics: [
    topic({
      tag_id: 'tag-billing', name: 'Billing', color: '#0f766e', conversations_created: 6, previous_conversations_created: 4,
      ai_involved: 5, ai_resolved: 2, ai_handoffs: 3, ai_resolution_rate: 0.4, ai_handoff_rate: 0.6,
      first_human_response: { count: 3, median_seconds: 900, p90_seconds: 1800 },
      resolution: { count: 4, median_seconds: 7200, p90_seconds: 9000 }, csat_responses: 2, csat_average: 4.5,
    }),
    topic({ tag_id: 'tag-login', name: 'Login', conversations_created: 5, previous_conversations_created: 5 }),
    topic({ conversations_created: 3, previous_conversations_created: 1 }),
  ],
  channels: [{ channel: 'widget', conversations_created: 10, conversations_resolved: 7, first_human_response: { count: 5, median_seconds: 480, p90_seconds: 900 } }],
  teammates: [{ user_id: 'u1', name: 'Uma One', resolved: 4, replies_sent: 11, first_human_response: { count: 3, median_seconds: 420, p90_seconds: 600 }, csat_responses: 2, csat_average: 4.5 }],
  csat: {
    distribution: [0, 0, 1, 0, 2], ai_average: 5, ai_responses: 1, human_average: 3.5, human_responses: 2,
    recent_comments: [{ conversation_id: 'c1', display_id: 7, subject: 'Refund', rating: 5, comment: 'Great help', channel: 'widget', resolved_by: 'human', submitted_at: '2026-10-02T10:00:00Z' }],
  },
  sla: {
    conversations: 6,
    first_response: { met: 4, missed: 1, hit_rate: 0.8 },
    next_response: { met: 2, missed: 0, hit_rate: 1 },
    resolution: { met: 1, missed: 3, hit_rate: 0.25 },
  },
}

describe('SupportReportsPage', () => {
  let container: HTMLDivElement
  let root: Root

  function selectTab(label: string) {
    const target = Array.from(container.querySelectorAll<HTMLButtonElement>('[role="tab"]')).find((tab) => tab.textContent === label)
    expect(target).toBeDefined()
    act(() => target!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })))
    expect(target!.getAttribute('aria-selected')).toBe('true')
  }

  function sortBy(label: string) {
    const header = container.querySelector<HTMLButtonElement>(`th button[aria-label="${label}"]`)
    expect(header).not.toBeNull()
    act(() => header!.click())
  }

  beforeEach(() => {
    vi.clearAllMocks()
    Object.assign(globalThis, { ResizeObserver: class { observe() {} unobserve() {} disconnect() {} } })
    mockOlderQuestions.mockReturnValue({})
    mockSLAConversations.mockReturnValue({ data: undefined, isLoading: false, error: null, hasNextPage: false })
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
  })

  afterEach(() => {
    act(() => root.unmount())
    container.remove()
  })

  it('moves the period end forward when the tab regains focus', () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    try {
      vi.setSystemTime(new Date(2026, 9, 26, 7, 10, 30))
      mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
      act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
      const endOf = () => new Date((mockOverview.mock.calls.at(-1) as [string, { to: string }])[1].to)
      expect(endOf()).toEqual(new Date(2026, 9, 26, 7, 11))

      // A rating given in another tab a few minutes later.
      vi.setSystemTime(new Date(2026, 9, 26, 7, 13, 39))
      act(() => window.dispatchEvent(new Event('focus')))
      expect(endOf()).toEqual(new Date(2026, 9, 26, 7, 14))
    } finally {
      vi.useRealTimers()
    }
  })

  it('shows headline metrics, trends, CSAT and teammates', () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))

    const text = container.textContent ?? ''
    expect(text).toContain('New conversations12')
    expect(text).toContain('+20% vs previous period')
    expect(text).toContain('First team response10m')
    expect(text).toContain('−5m vs previous period')
    expect(text).toContain('90% within 2h')
    const channel = container.querySelector('table[aria-label="Conversations by channel"] tbody tr')
    expect(Array.from(channel!.querySelectorAll('td'), (cell) => cell.textContent)).toEqual(['Chat', '10', '83%', '7', '78%', '8m'])
    expect(container.querySelectorAll('[data-testid="report-day"]')).toHaveLength(2)
    expect(text).not.toContain('Uma One')
    selectTab('Team')
    expect(container.textContent).toContain('Uma One')
    selectTab('AI & self-service')
    expect(container.textContent).toContain('AI resolution rate50%')
    const resolutionInfo = container.querySelector<HTMLButtonElement>('button[aria-label="About AI resolution rate"]')!
    act(() => resolutionInfo.click())
    expect(document.body.querySelector('[role="tooltip"]')?.textContent).toContain('3 confirmed and 1 assumed')
    selectTab('Quality')
    expect(container.textContent).toContain('Customer satisfaction3 ratings')
    expect(container.textContent).toContain('SLA targets6 conversations')
    expect(container.textContent).toContain('4.3 / 5')
    expect(container.textContent).toContain('Great help')
    expect(container.textContent).toContain('First response80%4 met · 1 missed')
    expect(container.textContent).toContain('Resolution25%1 met · 3 missed')
    expect(container.querySelector<HTMLAnchorElement>('a[href="/w/acme/support/c1"]')?.target).toBe('_blank')

    const [, params] = mockOverview.mock.calls.at(-1) as [string, { from: string; to: string; mailboxIds: string[] }]
    expect(params.mailboxIds).toEqual([])
    expect(new Date(params.to).getTime() - new Date(params.from).getTime()).toBeGreaterThanOrEqual(29 * 86_400_000)
    expect(new Date(params.to).getTime()).toBeGreaterThanOrEqual(Date.now() - 1000)
    expect(new Date(params.to).getTime()).toBeLessThanOrEqual(Date.now() + 60_000)
  })

  it('distinguishes small channel shares from a period with no resolutions', () => {
    const channels = [999, 1, 0].map((count, index) => ({
      ...report.channels[0], channel: ['email', 'widget', 'portal'][index], conversations_created: count, conversations_resolved: 0,
    }))
    mockOverview.mockReturnValue({ data: { ...report, summary: summary({ conversations_created: 1000 }), channels } })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))

    const rows = container.querySelectorAll('table[aria-label="Conversations by channel"] tbody tr')
    expect(Array.from(rows, (row) => [row.children[2].textContent, row.children[4].textContent]))
      .toEqual([['>99%', '—'], ['<1%', '—'], ['0%', '—']])
  })

  it('explains SLA targets and lists the conversations behind a count', () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    expect(container.querySelector('button[aria-label="About First team response"]')).not.toBeNull()
    selectTab('Quality')
    expect(container.querySelector('button[aria-label="About First response"]')).not.toBeNull()
    // Empty counts are plain text.
    const buttons = Array.from(container.querySelectorAll('button')).map((button) => button.textContent)
    expect(buttons).toContain('3 missed')
    expect(buttons).not.toContain('0 missed')
    expect(mockSLAConversations).toHaveBeenLastCalledWith('ws-1', expect.anything(), null)

    const rows = [{
      id: 'conv-9', display_id: 42, subject: 'Export broken', status: 'open', priority: 'urgent', customer_name: 'Ada', customer_email: 'ada@acme.test',
      company_name: 'Acme', policy_name: 'Gold', assignee_name: null, created_at: '2026-10-02T09:00:00Z',
      outcome_at: new Date(Date.now() - 2 * 3_600_000).toISOString(), next_response_breaches: 0,
    }]
    mockSLAConversations.mockReturnValue({
      data: { pages: [{ data: rows, total: 3, page: 1, per_page: 50 }] }, isLoading: false, error: null, hasNextPage: true, isFetchingNextPage: false, fetchNextPage: vi.fn(),
    })
    const missed = Array.from(container.querySelectorAll('button')).find((button) => button.textContent === '3 missed')
    act(() => missed?.click())
    expect(mockSLAConversations).toHaveBeenLastCalledWith('ws-1', expect.objectContaining({ mailboxIds: [] }), { metric: 'resolution', outcome: 'breached' })
    const sheet = document.body.querySelector('[role="dialog"]')
    expect(sheet?.textContent).toContain('Resolution missed')
    expect(sheet?.textContent).toContain('3 conversations created in this period.')
    expect(sheet?.textContent).toContain('Ada · Acme')
    expect(sheet?.textContent).toContain('#42 Export broken')
    expect(sheet?.textContent).toContain('Gold')
    expect(sheet?.textContent).toContain('Unassigned')
    expect(sheet?.textContent).toMatch(/Missed 2 ?h/)
    expect(sheet?.textContent).toContain('Show more (2 left)')
    expect(sheet?.querySelector('a[href="/w/acme/support/conv-9"]')).not.toBeNull()
  })

  it('shows portal self-service only when customers wrote portal requests', () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    selectTab('AI & self-service')
    expect(container.textContent).not.toContain('Portal self-service')

    const portal_intake = { with_suggestions: 9, opened: 5, submitted_after_opening: 2, likely_deflected: 3, submitted_without_suggestions: 4 }
    mockOverview.mockReturnValue({ data: { ...report, portal_intake }, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports key="populated" initial={{ tab: 'ai' }} /></TooltipProvider>))
    const text = container.textContent ?? ''
    expect(text).toContain('Portal self-service')
    expect(text).toContain('Likely answered by an article3')
    expect(text).toContain('Opened an article5')
    expect(text).toContain('Of 9 forms that showed suggestions')
    expect(text).toContain('Asked after reading2')
    expect(text).toContain('Nothing to suggest4')
    expect(container.querySelector('a[href="/w/acme/support/coverage"]')).not.toBeNull()
  })

  it('keeps the active inbox and period when switching reports', () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports initial={{ period: '7d', inbox: 'mailbox-1' }} /></TooltipProvider>))
    expect(Array.from(container.querySelectorAll('h2'), (h) => h.textContent)).toEqual(['Volume and speed', 'Conversations per day', 'Channels'])
    const params = mockOverview.mock.calls.at(-1)?.[1]
    selectTab('Topics')
    expect(mockOverview.mock.calls.at(-1)?.[1]).toEqual(params)
    expect(container.querySelector('a')?.href).toContain('mailbox_ids=mailbox-1')
    expect(container.querySelector('[aria-label="Period: Last 7 days"]')).not.toBeNull()
    expect(container.querySelector('[aria-label="Inbox: Billing"]')).not.toBeNull()
  })

  it('shows topics by tag with links to their conversations', () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))

    selectTab('Topics')
    const section = container.querySelector('[role="tabpanel"]')
    const rows = Array.from(section?.querySelectorAll('tbody tr') ?? []).map((row) => Array.from(row.querySelectorAll('td')).map((cell) => cell.textContent))
    expect(rows).toEqual([
      ['Billing', '6', '50%', '+2 vs previous period', '+50% vs previous period', '2', '40%', '3', '60%', '15m', '2h', '4.5 (2)'],
      ['Login', '5', '42%', '0 vs previous period', '0% vs previous period', '0', '—', '0', '—', '—', '—', '—'],
      ['No tag', '3', '25%', '+2 vs previous period', '+200% vs previous period', '0', '—', '0', '—', '—', '—', '—'],
    ])
    expect(container.textContent).toContain('Conversations with several tags count under each tag.')

    const [, params] = mockOverview.mock.calls.at(-1) as [string, { from: string }]
    const from = new Date(params.from)
    const createdFrom = `${from.getFullYear()}-${String(from.getMonth() + 1).padStart(2, '0')}-${String(from.getDate()).padStart(2, '0')}`
    const billing = Array.from(container.querySelectorAll('a')).find((link) => link.textContent === 'Billing')
    expect(billing?.getAttribute('href')).toBe(`/w/acme/support/search?tag_ids=tag-billing&created_from=${createdFrom}`)
  })

  it('sorts the full topic list before collapsing it and preserves the order on expansion', () => {
    const many = Array.from({ length: 10 }, (_, index) => topic({ tag_id: `tag-${index}`, name: `Topic ${index}`, conversations_created: 1 }))
    mockOverview.mockReturnValue({ data: { ...report, topics: many }, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    selectTab('Topics')
    const topicLinks = () => Array.from(container.querySelectorAll('a')).filter((link) => link.textContent?.startsWith('Topic '))
    expect(topicLinks()).toHaveLength(8)
    sortBy('Topic')
    sortBy('Topic')
    expect(topicLinks()[0].textContent).toBe('Topic 9')
    const showAll = Array.from(container.querySelectorAll('button')).find((button) => button.textContent === 'Show all 10 topics')
    act(() => showAll?.click())
    expect(topicLinks()).toHaveLength(10)
    expect(topicLinks().at(-1)?.textContent).toBe('Topic 0')
  })

  it('sorts topics by signed change and duration, keeping missing values and the untagged row at the end', () => {
    const topics = [
      ...report.topics,
      topic({ tag_id: 'access', name: 'Access', conversations_created: 8, previous_conversations_created: 20,
        resolution: { count: 1, median_seconds: 900, p90_seconds: 900 } }),
    ]
    mockOverview.mockReturnValue({ data: { ...report, topics } })
    act(() => root.render(<TooltipProvider><Reports initial={{ tab: 'topics' }} /></TooltipProvider>))
    const names = () => Array.from(container.querySelectorAll('tbody tr'), (row) => row.firstElementChild?.textContent)
    sortBy('Change')
    expect(names()).toEqual(['Billing', 'Login', 'Access', 'No tag'])
    sortBy('Change')
    expect(names()).toEqual(['Access', 'Login', 'Billing', 'No tag'])
    sortBy('Resolution')
    expect(names()).toEqual(['Access', 'Billing', 'Login', 'No tag'])
    sortBy('Resolution')
    expect(names()).toEqual(['Billing', 'Access', 'Login', 'No tag'])
  })

  it('sorts topic rates independently of counts and handles missing counts and zero baselines', () => {
    const topics = [
      topic({ name: 'Large', tag_id: 'a', conversations_created: 20, ai_involved: 20, ai_resolved: 5, ai_handoffs: 12 }),
      topic({ name: 'Small', tag_id: 'b', conversations_created: 4, previous_conversations_created: 8, ai_involved: 4, ai_resolved: 3, ai_handoffs: 1 }),
      topic({ name: 'Legacy', tag_id: 'c', ai_resolved: undefined, ai_handoffs: undefined, ai_resolution_rate: 0.6, ai_handoff_rate: 0.4 }),
    ]
    mockOverview.mockReturnValue({ data: { ...report, topics } })
    act(() => root.render(<TooltipProvider><Reports initial={{ tab: 'topics' }} /></TooltipProvider>))
    const names = () => Array.from(container.querySelectorAll('tbody tr'), (row) => row.firstElementChild?.textContent)
    sortBy('AI resolved')
    expect(names()).toEqual(['Large', 'Small', 'Legacy'])
    sortBy('AI resolution rate')
    expect(names()).toEqual(['Small', 'Legacy', 'Large'])
    const cells = (i: number) => Array.from(container.querySelectorAll('tbody tr')[i].children, (cell) => cell.textContent)
    expect(cells(0).slice(3, 5)).toEqual(['−4 vs previous period', '−50% vs previous period'])
    expect(cells(1).slice(5, 9)).toEqual(['—', '60%', '—', '40%'])
    expect(cells(2).slice(3, 5)).toEqual(['+20 vs previous period', '—'])
    sortBy('AI handoff rate')
    expect(names()).toEqual(['Large', 'Legacy', 'Small'])
  })

  it('shows a day’s numbers in a tooltip on hover', () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    const [firstDay] = container.querySelectorAll('[data-testid="report-day"]')
    act(() => { firstDay.dispatchEvent(Object.assign(new MouseEvent('pointerover', { bubbles: true }), { pointerType: 'mouse' })) })
    const stats = document.body.querySelector('[data-testid="report-day-stats"]')
    expect(stats?.textContent).toBe('Created3Resolved1Resolved by AI1First response (team)5m')
    act(() => { firstDay.parentElement?.dispatchEvent(Object.assign(new MouseEvent('pointerout', { bubbles: true, relatedTarget: document.body }), { pointerType: 'mouse' })) })
    expect(document.body.querySelector('[data-testid="report-day-stats"]')).toBeNull()
  })

  it('shows the help assistant only when visitors asked it questions', () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    selectTab('AI & self-service')
    expect(container.textContent).not.toContain('Help center AI agent')

    const help_assistant = { conversations: 3, questions: 4, answered: 3, handed_off: 1, failed: 0, helpful: 2, not_helpful: 1, unanswered: [0, 1].map((daysAgo) => ({ question: 'Can I get a refund?', asked_at: new Date(Date.now() - daysAgo * 86_400_000).toISOString() })) }
    mockOverview.mockReturnValue({ data: { ...report, help_assistant }, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports key="populated" initial={{ tab: 'ai' }} /></TooltipProvider>))
    const text = container.textContent ?? ''
    expect(text).toContain('Help center AI agent3 conversations')
    expect(text).toContain('Answered from the articles75%')
    expect(text).toContain('3 of 4 questions')
    expect(text).toContain('Rated helpful67%')
    expect(text).toContain('Can I get a refund?2 times')
    expect(container.querySelectorAll('li')).toHaveLength(1)
  })

  it('shows older unanswered questions after portal activity and keeps the expanded period fixed', () => {
    const data = {
      ...report,
      portal_intake: { with_suggestions: 2, opened: 1, submitted_after_opening: 0, likely_deflected: 1, submitted_without_suggestions: 0 },
      help_assistant: {
        conversations: 10, questions: 11, answered: 0, handed_off: 11, failed: 0, helpful: 0, not_helpful: 0,
        unanswered: Array.from({ length: 5 }, (_, i) => ({ question: `Question ${i + 1}`, asked_at: report.range.to, count: i === 0 ? 3 : 1 })),
        unanswered_next_cursor: 'first-cursor',
      },
    }
    mockOverview.mockReturnValue({ data })
    const fetchNextPage = vi.fn()
    mockOlderQuestions.mockImplementation((_id, _params, cursor) => cursor ? {
      data: { pages: [{ data: [{ question: 'Older question', asked_at: report.range.from, count: 4 }] }] },
      hasNextPage: true, fetchNextPage,
    } : {})
    act(() => root.render(<TooltipProvider><Reports initial={{ tab: 'ai' }} /></TooltipProvider>))
    const button = (label: string) => Array.from(container.querySelectorAll('button')).find((b) => b.textContent === label)!
    expect(Array.from(container.querySelectorAll('h2'), (h) => h.textContent).slice(-2)).toEqual(['Portal self-service', 'Unanswered questions'])
    expect(container.querySelectorAll('li')).toHaveLength(5)
    act(() => button('Show more').click())
    expect(container.querySelectorAll('li')).toHaveLength(6)
    expect(container.textContent).toContain('Older question4 times')
    mockOverview.mockReturnValue({ data: { ...data, range: { ...data.range, to: '2026-10-08T00:01:00Z' } } })
    act(() => root.render(<TooltipProvider><Reports initial={{ tab: 'ai' }} /></TooltipProvider>))
    expect(mockOlderQuestions).toHaveBeenLastCalledWith('ws-1', expect.objectContaining({ to: report.range.to }), 'first-cursor')
    act(() => button('Show more').click())
    expect(fetchNextPage).toHaveBeenCalledOnce()
    act(() => button('Show fewer').click())
    expect(container.querySelectorAll('li')).toHaveLength(5)
  })

  it('explains an empty CSAT period', () => {
    const emptySLA = { met: 0, missed: 0, hit_rate: null }
    mockOverview.mockReturnValue({ data: { ...report, summary: summary(), teammates: [], channels: [], topics: [topic({ conversations_created: 2 })], sla: { conversations: 0, first_response: emptySLA, next_response: emptySLA, resolution: emptySLA } }, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    selectTab('Topics')
    expect(container.textContent).toContain('None of the conversations in this period have tags.')
    selectTab('Quality')
    expect(container.textContent).toContain('No ratings in this period')
    expect(container.textContent).toContain('Customer satisfaction0 ratings')
    expect(container.textContent).toContain('SLA targets0 conversations')
    expect(container.querySelector('a[href="/w/acme/settings/support-sla"]')).not.toBeNull()
    selectTab('Team')
    expect(container.textContent).toContain('No teammate replies or resolutions in this period.')
  })

  it('sorts teammates by replies and omits the CSAT column when nobody was rated', () => {
    const first = { ...report.teammates[0], csat_responses: 0, csat_average: null }
    const teammates = [first, { ...first, user_id: 'u2', name: 'Jo Lane', resolved: 0, replies_sent: 20 }]
    mockOverview.mockReturnValue({ data: { ...report, teammates } })
    act(() => root.render(<TooltipProvider><Reports initial={{ tab: 'team' }} /></TooltipProvider>))
    expect(container.querySelector('tbody tr')?.textContent).toContain('Uma One')
    const button = Array.from(container.querySelectorAll('th button')).find((item) => item.textContent === 'Replies sent')
    act(() => (button as HTMLButtonElement).click())
    expect(container.querySelector('tbody tr')?.textContent).toContain('Jo Lane')
    const activity = Array.from(container.querySelectorAll('tbody tr'), (row) =>
      Array.from(row.querySelectorAll('td')).slice(1, 5).map((cell) => cell.textContent),
    )
    expect(activity).toEqual([['0', '0%', '20', '65%'], ['4', '100%', '11', '35%']])
    expect(container.querySelector('th[aria-sort="descending"]')?.textContent).toContain('Replies sent')
    expect(container.querySelector('thead')?.textContent).not.toContain('CSAT')
    sortBy('Share of team resolutions')
    expect(container.querySelector('tbody tr')?.textContent).toContain('Uma One')
    sortBy('Share of team replies')
    expect(container.querySelector('tbody tr')?.textContent).toContain('Jo Lane')
    sortBy('Share of team replies')
    expect(container.querySelector('tbody tr')?.textContent).toContain('Uma One')
    sortBy('Teammate')
    expect(container.querySelector('tbody tr')?.textContent).toContain('Jo Lane')
  })

  it('offers a retry when the report fails', () => {
    const refetch = vi.fn()
    mockOverview.mockReturnValue({ data: undefined, isLoading: false, isFetching: false, error: new Error('choose a report period of up to one year'), refetch })
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    expect(container.textContent).toContain('The report could not load')
    const retry = Array.from(container.querySelectorAll('button')).find((button) => button.textContent === 'Try again')
    act(() => retry?.click())
    expect(refetch).toHaveBeenCalled()
  })

  it('keeps the failed export actionable in the header', async () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    mockExport.mockRejectedValueOnce(new Error('Export unavailable')).mockRejectedValueOnce(new Error('Still unavailable'))
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    const button = container.querySelector<HTMLButtonElement>('[aria-label="Export conversations as CSV"]')!
    expect(button.textContent).toContain('Export CSV')
    await act(async () => button.click())
    expect(container.querySelector('[role=alert]')?.textContent).toContain('Export unavailable')
    await act(async () => container.querySelector<HTMLButtonElement>('[role=alert] button')!.click())
    expect(container.querySelector('[role=alert]')?.textContent).toContain('Still unavailable')
  })

  it('exports the current period as CSV', async () => {
    mockOverview.mockReturnValue({ data: report, isLoading: false, isFetching: false, error: null, refetch: vi.fn() })
    mockExport.mockResolvedValue({ blob: new Blob(['a,b']), filename: 'support.csv' })
    const createObjectURL = vi.fn(() => 'blob:report')
    const revokeObjectURL = vi.fn()
    Object.assign(URL, { createObjectURL, revokeObjectURL })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    act(() => root.render(<TooltipProvider><Reports /></TooltipProvider>))
    const exportButton = Array.from(container.querySelectorAll('button')).find((button) => button.textContent?.includes('Export CSV'))
    await act(async () => { exportButton?.click() })
    expect(mockExport).toHaveBeenCalledWith('ws-1', expect.objectContaining({ mailboxIds: [] }))
    expect(click).toHaveBeenCalled()
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:report')
    click.mockRestore()
  })
})
