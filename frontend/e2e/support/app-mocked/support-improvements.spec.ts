import { expect, test, type Page } from '@playwright/test'
import { installSupportAppMocks, WORKSPACE_SLUG } from '../fixtures/supportE2E'

const path = `/w/${WORKSPACE_SLUG}/support/improvements`
const item = {
  id: 'gap-1',
  workspace_id: 'ws-1',
  confidence: 0.9,
  first_seen_at: '2026-10-10T12:00:00Z',
  v1_gap_type: 'needs_review',
  title: 'Why did the invitation fail?',
  gap_kind: 'action',
  status: 'open',
  last_seen_at: '2026-10-10T12:00:00Z',
  conversations_all: 1,
  analysis_explanation: {
    customer_need:
      'A customer had a free seat and could not invite a teammate.',
  },
  evidence: [
    {
      id: 'ev',
      conversation_id: 'conv-1',
      customer_name: 'Sam',
      message_id: 'm',
      sender_role: 'customer',
      excerpt: 'Why can’t I invite a teammate?',
      created_at: '2026-10-10T12:00:00Z',
    },
  ],
  recommendations: [],
  related_articles: [],
  suggestions: [],
}

async function setup(page: Page) {
  await installSupportAppMocks(page, { improvementsReviewer: true })
  let followed = false
  await page.route(
    (url) => url.pathname.startsWith('/api/support/improvements'),
    async (route) => {
      const url = new URL(route.request().url())
      if (url.pathname.endsWith('/follow')) {
        followed = route.request().method() === 'PUT'
        return route.fulfill({ status: 204 })
      }
      if (url.pathname.endsWith(item.id)) return route.fulfill({ json: item })
      const rows =
        followed === (url.searchParams.get('view') === 'following')
          ? [item]
          : []
      return route.fulfill({ json: { items: rows, total: rows.length } })
    },
  )
  await page.goto(path)
  await expect(
    page.getByRole('heading', { name: 'Support Improvements', exact: true }),
  ).toBeVisible({ timeout: 20000 })
}

test('review with inline evidence, item chat and persistent Following', async ({
  page,
}) => {
  await setup(page)
  const sidebar = page.getByRole('button', {
    name: 'Support Improvements',
    exact: true,
  })
  const coverage = page.getByRole('button', {
    name: 'Coverage Gaps',
    exact: true,
  })
  await expect(sidebar).toBeVisible()
  expect((await sidebar.boundingBox())!.y).toBeLessThan(
    (await coverage.boundingBox())!.y,
  )
  await expect(
    page.getByRole('link', { name: /Sam’s conversation/ }),
  ).toHaveAttribute('target', '_blank')
  await page.getByRole('button', { name: 'Ask Agent', exact: true }).click()
  const chat = page.getByRole('dialog', { name: 'Ask Agent' })
  await expect(chat).toBeVisible()
  expect((await chat.boundingBox())!.x).toBeGreaterThan(
    page.viewportSize()!.width / 2,
  )
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Follow for later' }).click()
  await expect(page.getByText('No items need review.')).toBeVisible()
  await page.reload()
  await page.getByRole('button', { name: /^Following 1/ }).click()
  await expect(page.getByRole('heading', { name: item.title })).toBeVisible()
  await page.getByRole('button', { name: 'Stop following' }).click()
  await expect(
    page.getByText('Items you follow will appear here.'),
  ).toBeVisible()
})

test('direct URL and sidebar do not expose the preview without reviewer access', async ({
  page,
}) => {
  await installSupportAppMocks(page)
  const reads: string[] = []
  page.on('request', (req) => {
    if (req.url().includes('/api/support/improvements')) reads.push(req.url())
  })
  await page.goto(path)
  await expect(page).toHaveURL(
    new RegExp(`/w/${WORKSPACE_SLUG}/support(?:/conv-1)?/?(\\?.*)?$`),
  )
  await expect(
    page.getByRole('button', { name: 'Coverage Gaps', exact: true }),
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Support Improvements', exact: true }),
  ).toHaveCount(0)
  expect(reads).toEqual([])
})

test('narrow screens open one item and return to the queue', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await setup(page)
  await page
    .getByRole('button', { name: new RegExp(item.title.slice(0, -1)) })
    .click()
  await expect(page.getByRole('heading', { name: item.title })).toBeVisible()
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390)
  await page.getByRole('button', { name: 'Needs review', exact: true }).click()
  await expect(page.getByRole('heading', { name: item.title })).toHaveCount(0)
})

test('Following links the saved wording to the actual document and remembers the selection on reload', async ({
  page,
}) => {
  await installSupportAppMocks(page, { improvementsReviewer: true })
  const saved = {
    ...item,
    followed_at: item.first_seen_at,
    new_conversations: 2,
    related_articles: [
      { document_id: 'doc-1', article_title: 'Managing seats' },
    ],
    suggestions: [
      {
        id: 'proposal',
        status: 'applied',
        suggestion_type: 'update_article',
        result_document_id: 'doc-1',
        title: 'Proposed section title',
        applied_at: item.last_seen_at,
        content: {
          type: 'doc',
          content: [
            {
              type: 'paragraph',
              content: [
                {
                  type: 'text',
                  text: 'Check pending invitations before adding a seat.',
                },
              ],
            },
          ],
        },
      },
    ],
  }
  await page.route('**/api/workspaces/ws-1/me', (route) =>
    route.fulfill({
      json: {
        workspace_id: 'ws-1',
        membership: { user_id: 'user-b', role: 'owner', status: 'active' },
        modules: ['support', 'docs'],
        permissions: ['support.read', 'docs.read'],
        can_review_support_improvements: true,
        can_use_ask_agents: false,
        team_memberships: [],
      },
    }),
  )
  await page.route(
    (url) => url.pathname.startsWith('/api/support/improvements'),
    (route) => {
      const url = new URL(route.request().url())
      const rows = url.searchParams.get('view') === 'following' ? [saved] : []
      return route.fulfill({
        json: url.pathname.endsWith(saved.id)
          ? saved
          : { items: rows, total: rows.length },
      })
    },
  )
  await page.route('**/api/docs/documents/doc-1?*', (route) =>
    route.fulfill({ json: { id: 'doc-1', title: 'Managing seats' } }),
  )
  await page.goto(path + '?view=following&item=gap-1')
  await page.reload()
  await expect(
    page.getByRole('heading', { name: '2 conversations since you followed' }),
  ).toBeVisible()
  await expect(
    page.getByText('Check pending invitations before adding a seat.', {
      exact: true,
    }),
  ).toBeVisible()
  const guide = page.getByRole('link', { name: /Managing seats/ })
  await expect(guide).toHaveAttribute(
    'href',
    '/w/workspace/docs/documents/doc-1',
  )
  await expect(guide).toHaveAttribute('target', '_blank')
  await expect(guide).toContainText('↗')
  await expect(
    page.getByRole('combobox', { name: 'Select followed item' }),
  ).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Mark resolved' })).toHaveCount(
    0,
  )
})

test('a shared link selects the specified improvement outside the first page', async ({
  page,
}) => {
  await installSupportAppMocks(page, { improvementsReviewer: true })
  const other = {
    ...item,
    id: 'gap-61',
    title: 'Help customers find an invoice',
  }
  await page.route(
    (url) => url.pathname.startsWith('/api/support/improvements'),
    (route) => {
      const url = new URL(route.request().url())
      if (url.pathname.endsWith(other.id)) return route.fulfill({ json: other })
      if (url.pathname.endsWith(item.id)) return route.fulfill({ json: item })
      const requested = url.searchParams.get('item')
      if (requested)
        return route.fulfill({
          json:
            requested === other.id
              ? { items: [other], total: 1 }
              : { items: [], total: 0 },
        })
      return route.fulfill({ json: { items: [item], total: 61 } })
    },
  )
  await page.goto(path + '?item=gap-61')
  await expect(page.getByRole('heading', { name: other.title })).toBeVisible()
  await page.goto(path + '?item=gap-moved')
  await expect(
    page.getByText('This item is no longer available', { exact: false }),
  ).toBeVisible()
  await expect(page.getByRole('heading', { name: item.title })).toHaveCount(0)
})

test('replay preview requires reviewer access even with a direct URL', async ({
  page,
}) => {
  await installSupportAppMocks(page)
  const reads: string[] = []
  page.on('request', (req) => {
    if (req.url().includes('/api/support/improvements')) reads.push(req.url())
  })
  await page.goto(path + '?replay=1')
  await expect(
    page.getByRole('button', { name: 'Coverage Gaps', exact: true }),
  ).toBeVisible()
  await expect(page).not.toHaveURL(/improvements/)
  expect(reads).toEqual([])
})

test('replay reads are free, budgeted checks are explicit and a reload does not resubmit', async ({
  page,
}) => {
  await installSupportAppMocks(page, { improvementsReviewer: true })
  const q = {
    source_id: item.id,
    fingerprint: 'a'.repeat(64),
    candidates: [{ id: 'gap-2', score: 0.83 }],
  }
  const posts: unknown[] = []
  let reads = 0
  await page.route(
    (url) => url.pathname.startsWith('/api/support/improvements'),
    (route) => {
      const req = route.request()
      const url = new URL(req.url())
      if (req.method() !== 'GET') {
        posts.push(req.postDataJSON())
        expect(url.pathname).toBe('/api/support/improvements/replay/check')
        return route.fulfill({
          json: {
            kind: 'compare',
            id: item.id,
            fingerprint: q.fingerprint,
            usage: [{ charged_microusd: 567, model: 'fake' }],
          },
        })
      }
      reads++
      expect(url.pathname).toBe('/api/support/improvements/replay')
      return route.fulfill({
        json: {
          policy: 'test-policy',
          revision: 'r1',
          captured_at: item.first_seen_at,
          baseline: {
            open: 2,
            visible: 2,
            following: 0,
            drafts: 0,
            evidence: 2,
            conversations: 2,
            known_customers: 1,
            queue: { pending: 1, stale: 0, retried: 0, eligible: 1 },
          },
          items: [
            {
              id: item.id,
              title: item.title,
              facts: { request: 'Seat unavailable' },
              citations: [
                {
                  conversation_id: 'conv-1',
                  message_id: 'one',
                  customer_at: '2026-10-10T12:00:00Z',
                },
                {
                  conversation_id: 'conv-1',
                  message_id: 'two',
                  customer_at: '2026-10-11T12:00:00Z',
                },
              ],
              sources: [
                {
                  conversation_id: 'conv-1',
                  display_id: 15,
                  question: 'Could you check my invitation?',
                },
              ],
            },
            {
              id: 'gap-2',
              title: 'Invite another teammate',
              facts: { request: 'How to invite?' },
            },
          ],
          comparisons: [q],
          analyses: [],
          results: posts.length
            ? [
                {
                  id: item.id,
                  kind: 'compare',
                  decisions: [
                    {
                      id: 'gap-2',
                      verdict: 'different',
                      reason: 'The invite failed.',
                    },
                  ],
                },
              ]
            : [],
          report: {
            remaining: 2,
            combined: 0,
            excluded: 0,
            pending: posts.length ? 0 : 1,
            unresolved: 0,
            mapping: [
              {
                id: item.id,
                target: item.id,
                outcome: posts.length ? 'unchanged' : 'pending',
                conversations: 1,
              },
              {
                id: 'gap-2',
                target: 'gap-2',
                outcome: 'unchanged',
                conversations: 1,
              },
            ],
          },
        },
      })
    },
  )
  await page.goto(path + '?replay=1')
  const run = page.getByRole('button', { name: 'Run 1 check' })
  await expect(run).toBeEnabled()
  await page
    .locator('summary')
    .filter({ hasText: 'Conversation #15' })
    .click({ position: { x: 5, y: 8 } })
  await expect(
    page.getByText('Based on 2 customer messages', { exact: false }),
  ).toBeVisible()
  const before = reads
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect.poll(() => reads).toBeGreaterThan(before)
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Download private report' }).click()
  expect((await download).suggestedFilename()).toBe(
    'improvement-review-' + WORKSPACE_SLUG + '-r1.json',
  )
  expect(posts).toEqual([])
  await page.getByLabel('Usage limit (USD)').fill('0')
  await expect(run).toBeDisabled()
  await page.getByLabel('Usage limit (USD)').fill('0.02')
  await run.click()
  await expect(
    page.getByText('1 checked · $0.0006 used.', { exact: false }),
  ).toBeVisible()
  expect(posts).toEqual([{ kind: 'compare', query: q, budget_microusd: 20000 }])
  await page.reload()
  await expect(page.getByText('0 available')).toBeVisible({ timeout: 20000 })
  await page.getByRole('searchbox').fill('Seat unavailable')
  await expect(page.getByText('1 result', { exact: true })).toBeVisible()
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(
    page.getByRole('heading', { name: 'Improvement comparison' }),
  ).toBeVisible()
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390)
  expect(posts).toHaveLength(1)
})

test('reviewing a split keeps the original link and separate permissions for each change', async ({
  page,
}) => {
  await installSupportAppMocks(page, { improvementsReviewer: true })
  const synthetic = [
    {
      id: 'renew',
      origin_id: item.id,
      title: 'Stop renewal',
      facts: {
        request: 'Stop renewal',
        proposed_change: 'Show the renewal controls',
      },
      proposal_version: 'renew-version',
    },
    {
      id: 'refund',
      origin_id: item.id,
      title: 'Check refund eligibility',
      facts: {
        request: 'Check refund eligibility',
        proposed_change: 'Confirm refund terms',
      },
      proposal_version: 'refund-version',
    },
  ]
  const bodies: unknown[] = []
  await page.route(
    (url) => url.pathname.startsWith('/api/support/improvements'),
    (route) => {
      const request = route.request()
      if (request.method() === 'POST') {
        bodies.push(request.postDataJSON())
        return route.fulfill({
          json: {
            id: 'refund',
            kind: 'propose',
            fingerprint: 'refund-version',
            usage: [{ charged_microusd: 180 }],
          },
        })
      }
      return route.fulfill({
        json: {
          revision: 'r2',
          captured_at: item.first_seen_at,
          policy: 'private',
          baseline: {
            open: 1,
            visible: 1,
            following: 0,
            drafts: 0,
            evidence: 1,
            conversations: 1,
            known_customers: 1,
            repeat_analyses: 0,
            queue: { pending: 0, eligible: 0, retried: 0, stale: 0 },
          },
          items: [
            {
              id: item.id,
              title: 'Billing requests',
              facts: { request: 'Stop renewal and ask for a refund' },
              hold: 'Separate changes',
              issues: synthetic.map((x) => ({
                change: x.facts.proposed_change,
              })),
            },
          ],
          changes: synthetic,
          analyses: [],
          comparisons: [],
          arrivals: [],
          results: [],
          report: {
            remaining: 2,
            combined: 0,
            excluded: 0,
            splits: 1,
            additional_items: 1,
            pending: 0,
            unresolved: 0,
            mapping: [
              {
                id: item.id,
                target: item.id,
                outcome: 'split',
                conversations: 1,
              },
            ],
            changes: synthetic.map((x) => ({
              id: x.id,
              target: x.id,
              outcome: 'unchanged',
              conversations: 1,
            })),
          },
        },
      })
    },
  )
  await page.goto(path + '?replay=1')
  await page
    .getByRole('button', { name: 'Confirm refund terms Unchanged' })
    .click()
  await expect(
    page.getByRole('link', { name: /Check refund eligibility/ }),
  ).toHaveAttribute('href', path + '?item=' + item.id)
  await expect(
    page.getByText('Show the renewal controls', { exact: true }),
  ).toHaveCount(0)
  await page.getByRole('button', { name: 'Part of Billing requests' }).click()
  await expect(
    page.getByRole('heading', { name: 'Independent changes' }),
  ).toBeVisible()
  expect(bodies).toEqual([])
  await page
    .getByRole('combobox', { name: 'Check', exact: true })
    .selectOption('propose')
  await page
    .getByRole('button', { name: 'Confirm refund terms Unchanged' })
    .click()
  await page.getByRole('button', { name: 'Select for one check' }).click()
  await page.getByRole('button', { name: 'Run 1 check' }).click()
  await expect(page.getByText(/1 checked · \$0.0002 used/)).toBeVisible()
  expect(bodies).toEqual([
    {
      kind: 'propose',
      query: {
        source_id: 'refund',
        origin_id: item.id,
        fingerprint: 'refund-version',
      },
      budget_microusd: 100000,
    },
  ])
})

test('an interrupted batch keeps the receipt visible and refresh only reads saved work', async ({
  page,
}) => {
  await installSupportAppMocks(page, { improvementsReviewer: true })
  let posted = 0
  let offline = false
  const analyses = ['first', 'second'].map((source_id) => ({
    source_id,
    fingerprint: 'v-' + source_id,
  }))
  await page.route(
    (url) => url.pathname.startsWith('/api/support/improvements'),
    (route) => {
      if (route.request().method() === 'POST') {
        posted++
        if (posted === 2) {
          offline = true
          return route.abort('failed')
        }
        return route.fulfill({
          json: {
            kind: 'analyze',
            id: 'first',
            fingerprint: 'v-first',
            usage: [{ charged_microusd: 230 }],
          },
        })
      }
      if (offline)
        return route.fulfill({ status: 503, json: { error: 'Unavailable' } })
      return route.fulfill({
        json: {
          revision: 'v1',
          policy: 'private',
          captured_at: item.first_seen_at,
          baseline: {
            open: 2,
            visible: 2,
            following: 0,
            drafts: 0,
            evidence: 2,
            conversations: 2,
            known_customers: 2,
            queue: { pending: 0, eligible: 0, stale: 0, retried: 0 },
          },
          items: analyses.map((q) => ({
            id: q.source_id,
            title: 'Review ' + q.source_id,
            facts: { request: 'Test ' + q.source_id },
          })),
          analyses,
          comparisons: [],
          arrivals: [],
          attachment_report: { attached: 0, pending: 0, mapping: [] },
          results: posted
            ? [
                {
                  kind: 'analyze',
                  id: 'first',
                  fingerprint: 'v-first',
                  cached: true,
                },
              ]
            : [],
          report: {
            remaining: 2,
            combined: 0,
            excluded: 0,
            pending: 0,
            unresolved: 0,
            mapping: analyses.map((q) => ({
              id: q.source_id,
              target: q.source_id,
              outcome: 'unchanged',
              conversations: 1,
            })),
          },
        },
      })
    },
  )
  await page.goto(path + '?replay=1')
  await page
    .getByRole('combobox', { name: 'Check', exact: true })
    .selectOption('analyze')
  await page.getByLabel('Number of checks').fill('2')
  await page.getByRole('button', { name: 'Run 2 checks' }).click()
  await expect(
    page.getByText('Refresh to see saved checks.', { exact: false }),
  ).toBeVisible()
  await expect(
    page.getByText(/1 checked · \$0.0002 used.*interrupted/),
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Download private report' }),
  ).toBeDisabled()
  await expect(page.getByText('Review first', { exact: true })).toHaveCount(0)
  expect(posted).toBe(2)
  offline = false
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(page.getByText('1 available', { exact: true })).toBeVisible()
  await expect(page.getByLabel('Usage limit (USD)')).toHaveValue('')
  await expect(page.getByRole('button', { name: 'Run 1 check' })).toBeDisabled()
  expect(posted).toBe(2)
})
