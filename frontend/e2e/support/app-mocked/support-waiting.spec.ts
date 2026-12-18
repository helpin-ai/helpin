import { expect, test } from '@playwright/test'
import { buildConversation, CONVERSATION_ID, installSupportAppMocks, WORKSPACE_SLUG } from '../fixtures/supportE2E'

test('Waiting groups have separate counts, preserve follow-ups and switch explicitly', async ({ page }) => {
  test.setTimeout(90_000)
  await installSupportAppMocks(page)
  const base = '/api/support/inbox/conversations'
  const thread = base + '/' + CONVERSATION_ID
  const now = new Date()
  await page.clock.setFixedTime(now)
  const started = now.getTime() - 132 * 60_000
  const current = { ...buildConversation(), status: 'waiting_on_team', waiting_since: new Date(started).toISOString() }
  const customer = { ...current, id: 'conv-2', customer_name: 'Maya Lin', status: 'waiting_on_customer' }
  const changes: string[] = []
  await page.route(url => url.pathname === base, route => {
    const reason = new URL(route.request().url()).searchParams.get('statuses')
    const data = [current, customer].filter(c => c.status === reason)
    const total = reason === 'waiting_on_customer' ? data.length + 50 : data.length
    return route.fulfill({ json: { data, total, page: 1, total_pages: Math.ceil(total / 50), per_page: 50 } })
  })
  await page.route(url => url.pathname === thread, route => route.fulfill({ json: current }))
  await page.route(url => url.pathname === thread + '/status', route => {
    current.status = route.request().postDataJSON().status
    current.waiting_since = current.status === 'open' ? '' : new Date().toISOString()
    changes.push(current.status)
    return route.fulfill({ json: current })
  })
  await page.route(url => url.pathname === thread + '/assignees', route => route.fulfill({ json: [] }))
  await page.goto(`/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}?view=waiting`)
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const option = (name: string) => page.getByRole('option', { name, exact: true })
  const clock = button('Change waiting status')
  await expect(clock).toHaveText('2h', { timeout: 60_000 })
  const customerGroup = page.getByRole('region', { name: 'Waiting on customer' })
  const teamGroup = page.getByRole('region', { name: 'Waiting on team' })
  await expect(customerGroup.getByRole('button', { name: /Waiting on customer/ })).toContainText('51')
  await customerGroup.getByRole('button', { name: /Waiting on customer/ }).click()
  await expect(customerGroup.getByText('Maya Lin')).toBeHidden()
  await expect(teamGroup.locator('[data-conversation-id]')).toHaveCount(1)
  await button('Conversation filters').click()
  await expect(button('Waiting on team')).toBeDisabled()
  await expect(button('Waiting on customer')).toHaveAttribute('aria-pressed', 'true')
  await expect(button('High')).toBeEnabled()
  await page.keyboard.press('Escape')

  await page.waitForFunction(() => window.__supportE2E?.isReady === true)
  await page.evaluate(() => window.__supportE2E.emit({
    entity: 'support_conversation_message', action: 'created', workspace_id: 'ws-1', entity_id: 'msg-2', parent_id: 'conv-1',
    actor_id: 'user-a', data: { sender_type: 'user', message_type: 'reply', is_internal: false, content: 'We are still investigating.', created_at: new Date().toISOString() },
  }))
  await expect(clock).toHaveText('2h')
  await clock.hover()
  await expect(page.getByRole('tooltip', { name: /Waiting on team.*W/ })).toBeVisible()
  await page.keyboard.press('w')
  await expect(option('Waiting on team')).toContainText('2h 12m')
  await option('Waiting on team').click()
  await expect(option('Waiting on team')).toBeHidden()
  expect(changes).toEqual([])
  await clock.click()
  await option('Waiting on customer').click()
  await expect(clock).toHaveText('')
  await expect(teamGroup).toHaveCount(0)
  await clock.click()
  await expect(option('Waiting on customer')).toContainText('<1m')
  await page.keyboard.press('End')
  await expect(option('Stop waiting')).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('Enter')
  await expect(button('Mark as waiting')).toBeVisible()
  await expect(page).toHaveURL(/view=waiting/)
  await expect(customerGroup).toBeVisible()
  expect(changes).toEqual(['waiting_on_customer', 'open'])
})
