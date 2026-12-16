import { expect, test } from '@playwright/test'
import { AGENT_BOB, CONVERSATION_ID, installSupportAppMocks, WORKSPACE_ID, WORKSPACE_SLUG } from '../fixtures/supportE2E'

const conversation = `/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}`
const accessPath = `/api/workspaces/${WORKSPACE_ID}/me`
const membershipPath = `/api/workspaces/${WORKSPACE_ID}/my-membership`

test('a locked workspace reaches Billing without mounting the conversation', async ({ page }) => {
  test.skip(process.env.VITE_EDITION !== 'ee', 'Billing is available in Enterprise')
  await installSupportAppMocks(page)
  await page.route(url => url.pathname === `/api/workspaces/${WORKSPACE_ID}/billing`, route =>
    route.fulfill({ json: { workspace_id: WORKSPACE_ID, locked: true, status: 'canceled', plan: 'starter' } }),
  )
  const inboxRequests: string[] = []
  page.on('request', request => {
    const path = new URL(request.url()).pathname
    if (path.startsWith('/api/support/inbox/conversations')) inboxRequests.push(path)
  })

  await page.goto(conversation, { waitUntil: 'domcontentloaded' })
  await expect(page).toHaveURL(/\/settings\/billing$/)
  const heading = page.getByRole('heading', { name: 'Billing', exact: true })
  await expect(heading).toBeVisible()
  await page.reload({ waitUntil: 'domcontentloaded' })
  await expect(heading).toBeVisible()
  expect(inboxRequests).toEqual([])
})

test('a direct conversation link shares the workspace list and access request', async ({ page }) => {
  await installSupportAppMocks(page)
  const reads: URL[] = []
  page.on('request', request => {
    if (request.method() === 'GET') reads.push(new URL(request.url()))
  })

  await page.goto(conversation, { waitUntil: 'domcontentloaded' })
  await expect(page.locator('[data-support-reply-composer] [contenteditable="true"]')).toBeVisible()

  const lists = reads.filter(url => url.pathname === '/api/workspaces')
  expect(lists).toHaveLength(1)
  expect(lists[0].searchParams.has('organization_id')).toBe(false)
  expect(reads.filter(url => url.pathname === accessPath)).toHaveLength(1)
  expect(reads.some(url => url.pathname === membershipPath)).toBe(false)
})

test('a workspace MFA challenge blocks settings and the thread until access is refreshed', async ({ page }) => {
  await installSupportAppMocks(page)
  const reads: string[] = []
  page.on('request', request => {
    if (request.method() === 'GET') reads.push(new URL(request.url()).pathname)
  })
  let verified = false
  await page.route(url => url.pathname === accessPath, route => {
    if (verified) return route.fallback()
    return route.fulfill({ json: {
      workspace_id: WORKSPACE_ID,
      membership: { id: 'membership-1', user_id: AGENT_BOB.id, role: 'owner', status: 'active' },
      modules: ['support'],
      permissions: ['support.read'],
      team_memberships: [],
      security_policy: { mfa_required: true, mfa_enabled: true },
    } })
  })
  await page.route(url => url.pathname === '/api/auth/2fa/step-up', route => {
    verified = true
    return route.fulfill({ json: { user: { id: AGENT_BOB.id, email: AGENT_BOB.email, full_name: AGENT_BOB.name } } })
  })

  await page.goto(conversation, { waitUntil: 'domcontentloaded' })
  await expect(page.getByText('Two-factor authentication required')).toBeVisible()
  expect(reads).not.toContain('/api/settings')
  expect(reads.some(path => path.startsWith('/api/support/inbox/conversations'))).toBe(false)
  await page.getByLabel('Authenticator code').fill('123456')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.locator('[data-support-message-list]')).toContainText('Initial message')
  expect(reads.filter(path => path === accessPath)).toHaveLength(2)
  expect(reads.filter(path => path === '/api/settings')).toHaveLength(1)
  expect(reads).not.toContain(membershipPath)
})
