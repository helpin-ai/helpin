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
