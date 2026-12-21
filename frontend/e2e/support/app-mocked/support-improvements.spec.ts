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
  evidence_count: 1,
  analysis_explanation: {
    customer_need:
      'A customer had a free seat and could not invite a teammate.',
  },
  evidence: [
    {
      id: 'ev',
      conversation_id: 'conv-1',
      customer_name: 'Sam',
      conversation_number: 42,
      conversation_title: 'Trouble adding a teammate',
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

async function setup(
  page: Page,
  issue: Pick<typeof item, 'gap_kind' | 'id'> = item,
  beforeOpen?: () => Promise<void>,
) {
  await installSupportAppMocks(page, { improvementsReviewer: true })
  if (issue.gap_kind === 'content') {
    await page.route('**/api/workspaces/ws-1/me', (route) =>
      route.fulfill({
        json: {
          workspace_id: 'ws-1',
          membership: { user_id: 'user-b', role: 'owner', status: 'active' },
          modules: ['support', 'docs', 'pm'],
          permissions: [
            'support.read',
            'support.edit',
            'docs.read',
            'docs.edit',
            'pm.read',
            'pm.edit',
          ],
          can_review_support_improvements: true,
          can_use_ask_agents: true,
          team_memberships: [],
        },
      }),
    )
  }
  await page.route('**/api/support/coverage/v2/health**', (route) =>
    route.fulfill({ json: analysisHealth() }),
  )
  let status = 'open'
  let reason = ''
  const writes: string[] = []
  await page.route('**/api/dock/**', async (route) => {
    const url = new URL(route.request().url())
    if (route.request().method() !== 'GET') writes.push(url.pathname)
    if (url.pathname.endsWith('/coverage-gap')) {
      expect(url.searchParams.get('gap_id')).toBe(issue.id)
      return route.fulfill({ contentType: 'application/json', body: 'null' })
    }
    if (url.pathname.endsWith('/ai-defaults'))
      return route.fulfill({ json: { ai_profile_id: null } })
    return route.fulfill({ json: { chats: [], runs: [] } })
  })
  await page.route(
    (url) => url.pathname.startsWith('/api/support/improvements'),
    async (route) => {
      const url = new URL(route.request().url())
      const method = route.request().method()
      if (url.pathname.endsWith('/rebuild')) return route.fallback()
      if (method !== 'GET') {
        writes.push(method + ' ' + url.pathname)
        const ignore = url.pathname.endsWith('/ignore')
        if (method === 'PUT') {
          status = ignore ? 'rejected' : 'done'
          reason = ignore ? route.request().postDataJSON().reason : ''
        } else if (method === 'DELETE') {
          expect(status).toBe(ignore ? 'rejected' : 'done')
          status = 'open'
          reason = ''
        }
        return route.fulfill({ status: 204 })
      }
      const current = { ...issue, status, rejection_reason: reason }
      if (url.pathname.endsWith(issue.id))
        return route.fulfill({ json: current })
      const view =
        status === 'open'
          ? 'needs_action'
          : status === 'done'
            ? 'resolved'
            : 'ignored'
      const rows = url.searchParams.get('view') === view ? [current] : []
      return route.fulfill({ json: { items: rows, total: rows.length } })
    },
  )
  await beforeOpen?.()
  await page.goto(path)
  await expect(
    page.getByRole('heading', { name: 'Support Improvements', exact: true }),
  ).toBeVisible({ timeout: 20000 })
  return writes
}

test('opens a scoped editable Ask Agent draft without sending or losing edits', async ({
  page,
}) => {
  const writes = await setup(page)
  await expect(page).toHaveTitle('Support Improvements · Helpin')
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
    page.getByRole('link', { name: /#42 · Trouble adding a teammate/ }),
  ).toHaveAttribute('target', '_blank')
  await expect(page.getByText('Why can’t I invite a teammate?')).toHaveCount(0)
  const ask = page.getByRole('button', {
    name: 'Ask Agent to investigate',
    exact: true,
  })
  await ask.click()
  const chat = page.getByRole('dialog', { name: 'Ask Agent' })
  await expect(chat).toBeVisible()
  expect((await chat.boundingBox())!.x).toBeGreaterThan(
    page.viewportSize()!.width / 2,
  )
  const input = chat.getByRole('textbox').last()
  await expect(input).toHaveValue(/Why did the invitation fail/)
  await expect(input).toHaveValue(/Trace the failed step/)
  await input.fill('My unfinished investigation')
  await page.keyboard.press('Escape')
  await ask.click()
  await expect(input).toHaveValue('My unfinished investigation')
  expect(writes).toEqual([])
})

test('a documentation correction sends the edited prompt only on explicit submit to the attached issue', async ({
  page,
}) => {
  const issue = {
    ...item,
    id: 'gap-2',
    title: 'Which refund window applies?',
    analysis_explanation: {
      customer_need:
        'The refund policy and the help article give different deadlines.',
    },
    evidence: [
      {
        ...item.evidence[0],
        conversation_title: 'Refund deadline',
        excerpt: 'Can I get a refund after 14 days?',
      },
    ],
    gap_kind: 'content',
    v1_gap_type: 'outdated_or_conflicting_article',
  }
  const writes = await setup(page, issue)
  await expect(page.getByText(/replace the outdated wording/)).toBeVisible()
  await expect(
    page.getByRole('button', {
      name: /generate a draft|prepare a document draft/i,
    }),
  ).toHaveCount(0)
  const chat = {
    id: 'chat-2',
    workspace_id: 'ws-1',
    user_id: 'user-b',
    title: issue.title,
    visibility: 'module',
    module_id: 'support',
    coverage_gap_id: issue.id,
  }
  await page.route('**/api/dock/chats?*', (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    expect(route.request().postDataJSON().coverage_gap_id).toBe(issue.id)
    writes.push('create')
    return route.fulfill({ json: chat })
  })
  await page.route('**/api/dock/chats/chat-2**', (route) => {
    const url = new URL(route.request().url())
    if (url.pathname.endsWith('/messages')) {
      if (route.request().method() === 'GET')
        return route.fulfill({ json: { messages: [] } })
      const data = route.request().postDataJSON()
      expect(data.page_context).toMatchObject({
        entity_type: 'support_coverage_gap',
        entity_id: issue.id,
      })
      expect(url.searchParams.get('workspace_id')).toBe('ws-1')
      writes.push(data.content)
    }
    return route.fulfill({ json: { chat, run: null, plan_ids: [] } })
  })
  await page
    .getByRole('button', { name: 'Ask Agent to propose a correction' })
    .click()
  const input = page
    .getByRole('dialog', { name: 'Ask Agent' })
    .getByRole('textbox')
    .last()
  await expect(input).toHaveValue(/Quill.*replacing the inaccurate passage/)
  const edited = (await input.inputValue()) + ' Check the annual plan too.'
  await input.fill(edited)
  expect(writes).toEqual([])
  await input.press('Enter')
  await expect.poll(() => writes).toEqual(['create', edited])
})

test('resumes the attached chat, then refreshes related work without resolving', async ({
  page,
}, testInfo) => {
  const guide = {
    kind: 'document',
    id: 'doc-1',
    title: 'Managing seats',
    status: 'unpublished_changes',
    proposal_ids: ['change-new', 'change-old'],
  }
  const task = {
    kind: 'task',
    id: 'task-1',
    title: 'SUP-9 · Invite failure',
    status: 'In progress',
    owners: ['Sam'],
  }
  const issue = {
    ...item,
    gap_kind: 'content',
    agent_chat: 'continue',
    related_articles: [{ document_id: guide.id, article_title: guide.title }],
    related_work: [guide, task],
  }
  const writes = await setup(page, issue)
  const chat = {
    id: 'existing',
    workspace_id: item.workspace_id,
    user_id: 'user-b',
    title: item.title,
    visibility: 'module',
    module_id: 'support',
    coverage_gap_id: item.id,
  }
  await page.route('**/api/dock/chats/coverage-gap?*', (route) =>
    route.fulfill({ json: chat }),
  )
  await page.route('**/api/dock/chats/existing**', (route) => {
    const url = new URL(route.request().url())
    if (url.pathname.endsWith('/messages')) {
      if (route.request().method() === 'GET')
        return route.fulfill({ json: { messages: [], next_before: null } })
      const data = route.request().postDataJSON()
      expect(data.page_context.entity_id).toBe(item.id)
      writes.push(data.content)
    }
    return route.fulfill({ json: { chat, run: null, plan_ids: [] } })
  })
  const work = page.getByRole('region', { name: 'Related work' })
  await expect(page.getByRole('link', { name: guide.title })).toHaveCount(1)
  await expect(work.getByText('Unpublished changes')).toBeVisible()
  await expect(work.getByText('Owned by Sam')).toBeVisible()
  await expect(work.getByRole('link', { name: task.title })).toHaveAttribute(
    'href',
    /\/pm\/tasks\/task-1$/,
  )
  await expect(
    page.getByRole('button', { name: 'Create a task manually' }),
  ).toHaveCount(0)
  for (const [i, id] of guide.proposal_ids.entries()) {
    const link = work.getByRole('link', { name: 'Review proposal ' + (i + 1) })
    await expect(link).toHaveAttribute(
      'href',
      `/w/${WORKSPACE_SLUG}/docs/documents/doc-1?proposal=${id}`,
    )
    await expect(link).toHaveAttribute('target', '_blank')
  }
  await work.screenshot({ path: testInfo.outputPath('related-work.png') })
  await page.getByRole('button', { name: 'Continue with Ask Agent' }).click()
  const dock = page.getByRole('dialog', { name: 'Ask Agent' })
  const input = dock.locator('textarea').last()
  await expect(input).toHaveValue('')
  expect(writes).toEqual([])
  await input.fill('Check annual plans as well.')
  await input.press('Enter')
  await expect.poll(() => writes).toEqual(['Check annual plans as well.'])
  guide.status = 'published'
  guide.proposal_ids = []
  task.status = 'Fixed'
  await page.keyboard.press('Escape')
  await expect(work.getByText('Published', { exact: true })).toBeVisible()
  await expect(work.getByText('Fixed')).toBeVisible()
  await expect(work.getByRole('link', { name: /Review proposal/ })).toHaveCount(
    0,
  )
  await expect(
    page.getByRole('button', { name: 'Mark resolved' }),
  ).toBeVisible()
  await page.reload()
  await expect(work.getByText('Fixed')).toBeVisible()
  expect(writes).toEqual(['Check annual plans as well.'])
})

test('teammates can inspect the chat and expand long lists of work on mobile', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const issue = {
    ...item,
    gap_kind: 'content',
    agent_chat: 'read_only',
    related_work: Array.from({ length: 6 }, (_, i) => ({
      kind: 'document',
      id: 'doc-' + i,
      status: 'draft',
      title: 'Guide ' + i + ' to team seats and account settings',
    })),
  }
  const writes = await setup(page, issue)
  const chat = {
    id: 'existing',
    workspace_id: item.workspace_id,
    user_id: 'teammate',
    title: item.title,
    visibility: 'module',
    module_id: 'support',
    coverage_gap_id: item.id,
  }
  await page.route('**/api/dock/chats/coverage-gap?*', (route) =>
    route.fulfill({ json: chat }),
  )
  await page.route('**/api/dock/chats/existing**', (route) =>
    route.fulfill({ json: { chat, run: null, plan_ids: [], messages: [] } }),
  )
  await page
    .getByRole('button', { name: new RegExp(item.title.slice(0, -1)) })
    .click()
  const work = page.getByRole('region', { name: 'Related work' })
  await expect(work.getByRole('link')).toHaveCount(4)
  await work.getByRole('button', { name: 'Show all 6 items' }).click()
  await expect(work.getByRole('link')).toHaveCount(6)
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390)
  await page.getByRole('button', { name: 'View agent chat' }).click()
  await expect(
    page.getByText(/This conversation is managed by a teammate/),
  ).toBeVisible()
  await expect(
    page.getByRole('dialog', { name: 'Ask Agent' }).locator('textarea:enabled'),
  ).toHaveCount(0)
  expect(writes).toEqual([])
})

test('a correction requires the selected paragraph and a fresh revision', async ({
  page,
}, testInfo) => {
  const proposal = {
    id: 'correction',
    title: 'Refund request window',
    is_active: true,
    status: 'draft',
    suggestion_type: 'update_article',
    target_document_id: 'doc-1',
    result_document_id: '',
    content: {
      type: 'doc',
      content: [
        {
          type: 'paragraph',
          content: [{ type: 'text', text: 'Request a refund within 30 days.' }],
        },
      ],
    },
  }
  const article = { document_id: 'doc-1', article_title: 'Refunds' }
  const work = {
    kind: 'document',
    id: article.document_id,
    title: article.article_title,
    status: 'unpublished_changes',
  }
  const issue = {
    ...item,
    gap_kind: 'content',
    v1_gap_type: 'outdated_or_conflicting_article',
    related_articles: [article],
    suggestions: [proposal],
    related_work: [] as (typeof work)[],
  }
  const paragraph = {
    type: 'paragraph',
    id: 'second',
    document_id: 'doc-1',
    revision: 4,
    content_text: 'Refunds are available for 14 days.',
  }
  const writes = await setup(page, issue, () =>
    page.route('**/api/docs/documents/doc-1/blocks?*', (route) =>
      route.fulfill({
        json: [
          {
            ...paragraph,
            id: 'heading',
            type: 'heading',
            content_text: 'Policy',
          },
          { ...paragraph, id: 'first' },
          paragraph,
        ],
      }),
    ),
  )
  const attempts: number[] = []
  await page.route(
    '**/api/support/improvements/drafts/correction/save?*',
    (route) => {
      const data = route.request().postDataJSON()
      expect(data).toMatchObject({
        route: 'replace_block',
        target_document_id: 'doc-1',
        block_id: 'second',
        revision: paragraph.revision,
      })
      expect(JSON.stringify(data.content)).toContain('30 days')
      attempts.push(data.revision)
      if (attempts.length === 1) {
        paragraph.revision++
        paragraph.content_text = 'The old window was 21 days.'
        return route.fulfill({
          status: 400,
          json: { error: 'Review the paragraph again.' },
        })
      }
      proposal.status = 'applied'
      proposal.suggestion_type = 'replace_block'
      proposal.result_document_id = article.document_id
      issue.related_work = [work]
      return route.fulfill({ status: 204 })
    },
  )
  const review = page.getByRole('region', { name: 'Review proposed fix' })
  const save = review.getByRole('button', { name: 'Save correction' })
  const pick = review.getByRole('combobox', { name: 'Paragraph to replace' })
  await expect(save).toBeDisabled()
  await pick.click()
  await expect(page.getByRole('option')).toHaveCount(2)
  await page.getByRole('option', { name: /2 · Refunds/ }).click()
  await expect(review.locator('blockquote')).toHaveText(paragraph.content_text)
  await save.click()
  await expect(review.getByText(/This paragraph has changed/)).toBeVisible()
  await expect(save).toBeDisabled()
  await pick.click()
  await page.getByRole('option', { name: /2 · The old window/ }).click()
  await expect(review.locator('blockquote')).toHaveText(paragraph.content_text)
  await expect(page.locator('[role="option"]')).toHaveCount(0)
  await review.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('review-correction.png'),
  })
  await save.click()
  const section = page.getByRole('region', { name: 'Related work' })
  await expect(section.getByText(/30 days/)).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Mark resolved' }),
  ).toBeVisible()
  expect(attempts).toEqual([4, 5])
  expect(writes).toEqual([])
})

test('ignore, restore, resolve and reopen are separate team decisions', async ({
  page,
}) => {
  const writes = await setup(page)
  const tabs = page.getByRole('tablist', { name: 'Improvement views' })
  await expect(tabs.getByRole('tab')).toHaveCount(3)
  await page.getByRole('button', { name: 'Ignore', exact: true }).click()
  await expect(page.getByRole('dialog')).toHaveAccessibleDescription(
    /Confirmed repeats.*Different problems and uncertain matches go to Needs action/,
  )
  const reason = page.getByRole('textbox', { name: /Reason/ })
  await expect(reason).toHaveAccessibleDescription(/AI uses your reason/)
  await reason.fill('Requires a human decision')
  await page.getByRole('button', { name: 'Ignore improvement' }).click()
  await expect(page.getByText('No improvements need action.')).toBeVisible()
  await tabs.getByText('Resolved').click()
  await expect(
    page.getByText('No improvements have been resolved yet.'),
  ).toBeVisible()
  await tabs.getByText('Ignored').click()
  await page.reload()
  await expect(page.getByText(/Requires a human decision/)).toBeVisible()
  await expect(page.getByRole('button', { name: /Ask Agent to/ })).toHaveCount(
    0,
  )
  await page.getByRole('button', { name: 'Restore to Needs action' }).click()
  await expect(
    page.getByText('No improvements have been ignored.'),
  ).toBeVisible()
  await tabs.getByText('Needs action').click()
  await page.getByRole('button', { name: 'Mark resolved' }).click()
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: 'Mark resolved' })
    .click()
  await expect(page.getByText('No improvements need action.')).toBeVisible()
  await tabs.getByText('Resolved').click()
  await page.getByRole('button', { name: 'Reopen improvement' }).click()
  await expect(
    page.getByText('No improvements have been resolved yet.'),
  ).toBeVisible()
  await tabs.getByText('Needs action').click()
  await expect(page.getByRole('heading', { name: item.title })).toBeVisible()
  expect(writes).toEqual([
    'PUT /api/support/improvements/gap-1/ignore',
    'DELETE /api/support/improvements/gap-1/ignore',
    'PUT /api/support/improvements/gap-1/resolution',
    'DELETE /api/support/improvements/gap-1/resolution',
  ])
})

test('direct URL and sidebar do not expose the preview without reviewer access', async ({
  page,
}) => {
  await installSupportAppMocks(page)
  // Catch a brief disclosure while the access check and redirect are pending.
  await page.addInitScript(() => {
    const observer = new MutationObserver(() => {
      if (
        document.title.includes('Support Improvements') ||
        document.body?.textContent?.includes('Loading improvements')
      )
        sessionStorage.setItem('sawPrivatePage', 'yes')
    })
    observer.observe(document, {
      childList: true,
      subtree: true,
      characterData: true,
    })
  })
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
  expect(
    await page.evaluate(() => sessionStorage.getItem('sawPrivatePage')),
  ).toBeNull()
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
  await page.getByRole('button', { name: 'Needs action', exact: true }).click()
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
          retained_usage: posts.length
            ? {
                checks: 3,
                charged_microusd: 1329,
                unsettled: 1,
                from: item.first_seen_at,
              }
            : undefined,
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
                  kind: 'baseline',
                  baseline: {
                    match_id: 'gap-2',
                    confidence: 0.96,
                    decided: true,
                  },
                },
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
  await expect(
    page.getByText('$0.001329 for your 3 checks', { exact: false }),
  ).toBeVisible()
  await expect(
    page.getByText('Some charges still need confirmation.'),
  ).toBeVisible()
  await expect(
    page.getByRole('heading', { name: 'Previous prompt' }),
  ).toBeVisible()
  await expect(
    page.getByRole('link', { name: 'Invite another teammate' }).first(),
  ).toHaveAttribute('href', path + '?item=gap-2')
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

function analysisHealth() {
  const now = Date.now()
  return {
    healthy: true,
    schedule_status: 'scheduled',
    failures: [],
    latest_batch: null,
    last_completed_at: new Date(now - 12 * 3600000 - 120000).toISOString(),
    next_run_at: new Date(now + 3 * 3600000).toISOString(),
    rollout: { capture_enabled: true },
  }
}

test('filters and sorts the entire queue, persists the selection and updates counts', async ({
  page,
}) => {
  const requests: URLSearchParams[] = []
  const issue = {
    ...item,
    gap_category: 'bug',
    improvement_category: 'bug',
    work_statuses: ['started', 'draft'],
    last_seen_at: new Date(Date.now() - 3 * 3600000).toISOString(),
  }
  await setup(page, issue, async () => {
    await page.route(
      (url) => url.pathname === '/api/support/improvements',
      (route) => {
        const search = new URL(route.request().url()).searchParams
        requests.push(search)
        const total = search.get('q') ? 1 : 21
        const rows = search.get('view') === 'needs_action' ? [issue] : []
        return route.fulfill({
          json: {
            items: rows,
            total,
            counts: { needs_action: total, resolved: 3, ignored: 1 },
          },
        })
      },
    )
  })
  const tabs = page.getByRole('tablist', { name: 'Improvement views' })
  await expect(
    tabs.getByRole('tab', { name: /Needs action.*21/ }),
  ).toBeVisible()
  await expect(tabs.getByRole('tab', { name: /Resolved.*3/ })).toBeVisible()
  await expect(
    page.getByRole('complementary', { name: 'Needs action' }).getByText('Bug'),
  ).toBeVisible()
  await expect(page.getByText('Draft saved +1')).toBeVisible()
  await expect(page.getByRole('link', { name: /#42/ })).toBeVisible()
  await expect(page.getByText('Last analyzed 12 hours ago')).toBeVisible()
  const search = page.getByPlaceholder('Search improvements')
  await page.keyboard.press('s')
  await expect(search).toBeFocused()
  await expect(search).toHaveValue('')
  await page.keyboard.press('Escape')
  await expect(search).not.toBeFocused()
  const checkOverflow = async () => {
    expect(
      await page
        .locator('.impr-page')
        .evaluate((el) => el.scrollWidth - el.clientWidth),
    ).toBeLessThanOrEqual(1)
  }
  await checkOverflow()
  await page.getByRole('button', { name: /Workspace analysis/ }).click()
  await expect(page.getByText('in 3 hours')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Next page' }).click()
  await expect(page.getByText('Page 2 of 2')).toBeVisible()
  await page.getByRole('button', { name: 'Category', exact: true }).click()
  await page.getByRole('option', { name: 'Bug', exact: true }).click()
  await page.keyboard.press('Escape')
  await expect(page.getByText('Page 1 of 2')).toBeVisible()
  await page
    .getByRole('button', { name: 'Work status', exact: true })
    .first()
    .click()
  await page.getByRole('option', { name: 'Task in progress' }).click()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Sort improvements' }).click()
  await page.getByRole('option', { name: 'Title A–Z' }).click()
  await search.fill('#42')
  await expect(tabs.getByRole('tab', { name: /Needs action.*1/ })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Next page' })).toHaveCount(0)
  await page.reload()
  await expect(search).toHaveValue('#42')
  await expect(page.getByRole('link', { name: /#42/ })).toBeVisible()
  expect(Object.fromEntries(requests.at(-1)!)).toMatchObject({
    view: 'needs_action',
    category: 'bug',
    work: 'started',
    sort: 'alpha',
    q: '#42',
    page: '1',
  })
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(
    page.getByRole('region', { name: 'Improvement details' }),
  ).toHaveCount(0)
  await checkOverflow()
  expect((await search.boundingBox())!.width).toBeGreaterThan(220)
  await page.getByRole('button', { name: 'Clear search' }).click()
  await expect(search).toBeFocused()
  await expect(search).toHaveValue('')
  await expect(tabs.getByRole('tab', { name: /Needs action.*21/ })).toBeVisible()
})

test('an interrupted schedule is visible alongside the last completion', async ({
  page,
}) => {
  await setup(page, item, async () => {
    await page.route('**/api/support/coverage/v2/health**', (route) =>
      route.fulfill({
        json: { ...analysisHealth(), schedule_status: 'stopped' },
      }),
    )
  })
  await expect(
    page.getByText('Automatic analysis stopped', { exact: true }),
  ).toBeVisible()
  await expect(page.getByText('Last analyzed 12 hours ago')).toBeVisible()
  await page.getByRole('button', { name: /Workspace analysis/ }).click()
  await expect(page.getByText('Not scheduled', { exact: true })).toBeVisible()
  await expect(page.getByText('in 3 hours')).toHaveCount(0)
})

test('refreshes the queue when a check completes without starting a new analysis', async ({
  page,
}) => {
  await page.clock.install()
  let finished = false
  const requests: string[] = []
  await setup(page, item, async () => {
    await page.route('**/api/support/coverage/v2/health**', (route) => {
      requests.push(route.request().method())
      return route.fulfill({
        json: finished
          ? analysisHealth()
          : {
              ...analysisHealth(),
              last_completed_at: null,
              latest_batch: {
                status: 'running',
                started_at: new Date().toISOString(),
              },
            },
      })
    })
    await page.route(
      (url) => url.pathname === '/api/support/improvements',
      (route) => {
        const items = finished ? [item] : []
        return route.fulfill({
          json: {
            items,
            total: items.length,
            counts: { needs_action: items.length, resolved: 0, ignored: 0 },
          },
        })
      },
    )
  })
  await expect(
    page.getByText('Analysis in progress', { exact: true }),
  ).toBeVisible()
  await expect(page.getByText('No improvements yet')).toBeVisible()
  finished = true
  await page.clock.fastForward(31_000)
  await expect(page.getByText('Last analyzed 12 hours ago')).toBeVisible()
  await expect(page.getByRole('link', { name: /#42/ })).toBeVisible()
  expect(requests.length).toBeGreaterThan(1)
  expect(requests.every((method) => method === 'GET')).toBe(true)
})
test('rebuild is a resumable preview and approval targets the reviewed generation', async ({
  page,
}) => {
  const writes: string[] = []
  let status = ''
  const open = async () => {
    await page.getByRole('button', { name: /Workspace analysis/ }).click()
    await page.getByRole('button', { name: 'Rebuild improvements' }).click()
  }
  await setup(page, item, async () => {
    await page.route('**/api/support/improvements/rebuild**', (route) => {
      const req = route.request()
      expect(new URL(req.url()).searchParams.get('workspace_id')).toBe('ws-1')
      if (req.method() === 'POST') {
        const body = req.postDataJSON()
        writes.push(body.action)
        if (body.action === 'start') {
          expect(body).toEqual({ action: 'start' })
          status = 'analyzing'
        } else {
          expect(body).toEqual({
            action: body.action,
            id: 'preview',
            generation: 2,
          })
          status = body.action === 'apply' ? 'applied' : ''
        }
        return route.fulfill({ json: { ok: true } })
      }
      return route.fulfill({
        json: {
          run: status
            ? {
                id: 'preview',
                generation: 2,
                status,
                total: 15,
                processed: status === 'analyzing' ? 4 : 15,
                groups: 1,
                compared: 1,
                excluded: 0,
                added: 1,
                preserved: 0,
                retired: 1,
                updated_at: new Date().toISOString(),
              }
            : null,
          items:
            status === 'ready'
              ? [
                  {
                    id: 'rebuilt',
                    action: 'add',
                    title: 'Correct the invitation instructions',
                    reason: 'AI sent an outdated link.',
                    conversations: 2,
                  },
                  {
                    id: item.id,
                    action: 'archive',
                    title: item.title,
                    conversations: 1,
                  },
                ]
              : [],
          total: 2,
        },
      })
    })
  })
  await open()
  await expect(page.getByText(/oldest to newest/)).toBeVisible()
  expect(writes).toEqual([])
  await page.getByRole('button', { name: 'Start preview' }).click()
  await expect(page.getByText(/4 exchanges processed/)).toBeVisible()
  const dialog = page.getByRole('dialog', { name: 'Rebuilding improvements' })
  await dialog
    .getByRole('button', { name: 'Close', exact: true })
    .filter({ hasText: 'Close' })
    .last()
    .click()
  status = 'ready'
  await page.reload()
  await open()
  await expect(
    page.getByText('Correct the invitation instructions'),
  ).toBeVisible()
  await expect(page.getByText('Archive old item')).toBeVisible()
  await page.getByRole('button', { name: 'Apply rebuild' }).click()
  await expect(page.getByText(/Existing tasks, drafts/)).toBeVisible()
  expect(writes).toEqual(['start'])
  await page.getByRole('button', { name: 'Confirm replacement' }).click()
  await page.getByRole('button', { name: 'Undo rebuild' }).click()
  expect(writes).toEqual(['start', 'apply'])
  await page.getByRole('button', { name: 'Restore queue' }).click()
  await expect(page.getByText('Previous queue restored')).toBeVisible()
  expect(writes).toEqual(['start', 'apply', 'undo'])
})

test('rebuild controls are hidden for a reviewer without an admin role', async ({
  page,
}) => {
  await setup(page, item, async () => {
    await page.route('**/api/workspaces/ws-1/me', (route) =>
      route.fulfill({
        json: {
          workspace_id: 'ws-1',
          membership: { user_id: 'user-b', role: 'member', status: 'active' },
          modules: ['support'],
          permissions: ['support.read', 'support.edit'],
          can_review_support_improvements: true,
          can_use_ask_agents: true,
          team_memberships: [],
        },
      }),
    )
  })
  await page.getByRole('button', { name: /Workspace analysis/ }).click()
  await expect(page.getByText('Last completed')).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Rebuild improvements' }),
  ).toHaveCount(0)
})
test('mobile rebuild preview filters old items and refreshes a stale comparison', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  let generation = 1
  const actions: string[] = []
  await setup(page, item, async () => {
    await page.route('**/api/support/improvements/rebuild**', (route) => {
      const req = route.request()
      if (req.method() === 'POST') {
        const body = req.postDataJSON()
        actions.push(body.action)
        expect(body.generation).toBe(generation)
        if (body.action === 'apply')
          return route.fulfill({
            status: 409,
            json: {
              error:
                'The queue has changed. Refresh the comparison before applying.',
            },
          })
        if (body.action === 'refresh') generation++
        return route.fulfill({ json: { ok: true } })
      }
      const params = new URL(req.url()).searchParams
      const archived = params.get('section') === 'archive'
      const second = params.get('page') === '2'
      return route.fulfill({
        json: {
          run: {
            id: 'preview',
            generation,
            status: 'ready',
            total: 45,
            processed: 45,
            groups: 3,
            compared: 3,
            excluded: 0,
            added: 3,
            preserved: 1,
            retired: 21,
            updated_at: new Date().toISOString(),
          },
          items: Array.from({ length: second ? 1 : 20 }, (_, i) => ({
            id: String(i),
            action: archived ? 'archive' : 'add',
            title: archived
              ? 'Old invitation issue ' + (second ? 21 : i + 1)
              : 'Help customers update their invitations ' + (i + 1),
            reason: archived
              ? ''
              : 'The AI linked an older version of the team management settings.',
            conversations: 2,
          })),
          total: archived ? 21 : 25,
        },
      })
    })
  })
  await page.getByRole('button', { name: /Workspace analysis/ }).click()
  await page.getByRole('button', { name: 'Rebuild improvements' }).click()
  await page.getByRole('button', { name: 'All changes' }).click()
  await page.getByText('Items to archive', { exact: true }).click()
  await expect(
    page.getByText('Old invitation issue 1', { exact: true }),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Next', exact: true }).click()
  await expect(
    page.getByText('Old invitation issue 21', { exact: true }),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Apply rebuild' }).click()
  await page.getByRole('button', { name: 'Confirm replacement' }).click()
  await expect(page.getByText(/The queue has changed/)).toBeVisible()
  await page.getByRole('button', { name: 'Refresh comparison' }).click()
  await expect(page.getByRole('button', { name: 'All changes' })).toBeVisible()
  expect(actions).toEqual(['apply', 'refresh'])
})

test('review opens individual sources and stops approval when the comparison is stale', async ({
  page,
}, testInfo) => {
  await page.clock.install()
  let outdated = false
  let lookups = 0
  const actions: string[] = []
  await setup(page, item, async () => {
    await page.route('**/api/support/improvements/rebuild**', (route) => {
      const request = route.request()
      const params = new URL(request.url()).searchParams
      if (request.method() === 'POST') {
        actions.push(request.postDataJSON().action)
        outdated = false
        return route.fulfill({ json: { ok: true } })
      }
      if (params.get('section') === 'sources') {
        expect(params.get('entry')).toBe('proposal')
        expect(params.get('id')).toBe('preview')
        expect(params.get('generation')).toBe('2')
        lookups++
        if (lookups === 1)
          return route.fulfill({ status: 500, json: { error: 'Unavailable' } })
        const last = params.get('page') === '2'
        return route.fulfill({
          json: Array.from({ length: last ? 1 : 20 }, (_, i) => ({
            number: last ? 21 : i + 1,
            id: 'conv-' + (last ? 21 : i + 1),
            subject: last ? '' : 'Invite expired',
          })),
        })
      }
      return route.fulfill({
        json: {
          run: {
            id: 'preview',
            generation: 2,
            status: 'ready',
            total: 21,
            processed: 21,
            excluded: 0,
            groups: 2,
            compared: 2,
            added: 1,
            retired: 0,
            preserved: 1,
            updated_at: new Date().toISOString(),
          },
          outdated,
          total: outdated ? 0 : 3,
          items: outdated
            ? []
            : [
                {
                  id: 'proposal',
                  action: 'add',
                  title: 'Explain invitation expiry',
                  reason: 'AI missed the expiry limit.',
                  conversations: 21,
                  human_after_ai: 2,
                },
                {
                  id: 'keep',
                  action: 'keep',
                  title: 'Share a new invite',
                  reason: 'A source conversation is linked to a task.',
                  conversations: 1,
                },
                {
                  id: 'report',
                  action: 'ignored',
                  title: 'Send invitations outside the organization',
                  matched_id: 'prior',
                  matched_title: 'External invitation policy',
                  reason:
                    'This request matches a previously ignored policy exception.',
                  conversations: 1,
                },
              ],
        },
      })
    })
  })
  await page.getByRole('button', { name: /Workspace analysis/ }).click()
  await page.getByRole('button', { name: 'Rebuild improvements' }).click()
  const modal = page.getByRole('dialog', { name: 'Review the rebuilt queue' })
  await expect(
    modal.getByText('A source conversation is linked to a task.'),
  ).toBeVisible()
  await expect(
    modal.getByText('A teammate replied after AI in 2 conversations'),
  ).toBeVisible()
  await expect(
    modal.getByRole('link', { name: /External invitation policy/ }),
  ).toHaveAttribute('href', path + '?item=prior&view=ignored')
  expect(lookups).toBe(0)
  const show = modal.getByRole('button', { name: '21 conversations' })
  await show.focus()
  await page.keyboard.press('Enter')
  await expect(modal.getByText('Couldn’t load conversations.')).toBeVisible()
  await modal.getByRole('button', { name: 'Retry' }).click()
  const list = modal.getByRole('list', { name: 'Source conversations' })
  await expect(list.getByRole('link')).toHaveCount(20)
  const source = list.getByRole('link', { name: /#2 · Invite expired/ })
  await expect(source).toHaveAttribute('target', '_blank')
  await expect(source).toHaveAttribute(
    'href',
    `/w/${WORKSPACE_SLUG}/support/conv-2`,
  )
  await modal.getByRole('button', { name: 'Next conversations' }).click()
  await expect(
    list.getByRole('link', { name: /#21 · Untitled conversation/ }),
  ).toBeVisible()
  await modal.screenshot({ path: testInfo.outputPath('review.png') })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.evaluate(() => document.documentElement.classList.add('dark'))
  await expect
    .poll(() => modal.evaluate((el) => el.scrollWidth <= el.clientWidth))
    .toBe(true)
  await modal.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('review-mobile.png'),
  })
  await show.click()
  outdated = true
  await modal.getByRole('button', { name: 'Apply rebuild' }).click()
  await expect(modal.getByText('This preview is out of date')).toBeVisible()
  await expect(
    modal.getByRole('button', { name: /Apply rebuild|Confirm replacement/ }),
  ).toHaveCount(0)
  await expect(modal.getByText(/Needs action after approval/)).toHaveCount(0)
  await expect(modal.getByText('Explain invitation expiry')).toHaveCount(0)
  expect(actions).toEqual([])
  await modal.getByRole('button', { name: 'Refresh comparison' }).click()
  await expect(modal.getByText('Explain invitation expiry')).toBeVisible()
  outdated = true
  await page.clock.fastForward(31_000)
  await expect(modal.getByText('This preview is out of date')).toBeVisible()
  await modal.screenshot({ path: testInfo.outputPath('review-outdated.png') })
  expect(actions).toEqual(['refresh'])
})
