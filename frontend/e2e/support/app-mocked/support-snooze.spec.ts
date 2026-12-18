import { expect, test } from '@playwright/test'
import { buildConversation, CONVERSATION_ID, installSupportAppMocks, WORKSPACE_SLUG } from '../fixtures/supportE2E'

test('snoozing and unsnoozing move the sidebar count without widening the thread controls', async ({ page }) => {
  test.setTimeout(90_000)
  await page.setViewportSize({ width: 1440, height: 900 })
  await installSupportAppMocks(page)
  const path = `/api/support/inbox/conversations/${CONVERSATION_ID}`
  await page.route(url => url.pathname === `${path}/assignees`, route => route.fulfill({ json: [] }))
  let until = ''
  const conversation = () => ({ ...buildConversation(), snoozed_until: until || undefined })
  await page.route(url => url.pathname === path, route => route.fulfill({ json: conversation() }))
  await page.route(url => url.pathname === `${path}/snooze`, route => {
    until = route.request().method() === 'DELETE' ? '' : route.request().postDataJSON().until
    return route.fulfill({ json: conversation() })
  })
  await page.route(url => url.pathname === '/api/support/inbox/conversations', route => {
    const snoozedView = new URL(route.request().url()).searchParams.get('filter') === 'snoozed'
    const data = Boolean(until) === snoozedView ? [conversation()] : []
    return route.fulfill({ json: { data, total: data.length, page: 1, per_page: 50, total_pages: data.length } })
  })
  await page.route(url => url.pathname === '/api/support/inbox/unread-stats', route => route.fulfill({
    json: { inbox: 0, inbox_total: until ? 0 : 1, snoozed_total: until ? 1 : 0 },
  }))

  await page.goto(`/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}`)
  const count = (name: string) => page.locator('[data-sidebar="menu-button"]')
    .filter({ has: page.getByText(name, { exact: true }) }).locator('[data-slot="support-total-count"]')
  const clock = page.getByRole('button', { name: 'Snooze conversation' })
  await expect(clock).toBeVisible({ timeout: 60_000 })
  await expect(count('Inbox')).toHaveText('1')
  await expect(count('Snoozed')).toHaveCount(0)
  const width = await clock.evaluate(button => button.offsetWidth)
  await clock.hover()
  await expect(page.getByRole('tooltip', { name: /Snooze conversation.*Z/ })).toBeVisible()
  await clock.click()
  await page.getByRole('menuitem', { name: /Tomorrow/ }).click()

  await expect(count('Inbox')).toHaveCount(0)
  await expect(count('Snoozed')).toHaveText('1')
  const activeClock = page.getByRole('button', { name: /^Snoozed until/ })
  await expect(activeClock).toBeVisible()
  expect(await activeClock.evaluate(button => button.offsetWidth)).toBe(width)
  await activeClock.hover()
  await expect(page.getByRole('tooltip', { name: /Snoozed until.*Z/ })).toBeVisible()
  await activeClock.press('Enter')
  const menu = page.getByRole('menu')
  await expect(menu.locator('time')).toHaveAttribute('datetime', until)
  await expect(page.locator('[data-slot="tooltip-content"]')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(activeClock).toBeFocused()

  await activeClock.click()
  await expect(menu.locator('time')).toBeVisible()
  await expect(page.locator('[data-slot="tooltip-content"]')).toHaveCount(0)
  await menu.getByRole('menuitem', { name: 'Unsnooze' }).click()
  await expect(clock).toBeVisible()
  await expect(count('Snoozed')).toHaveCount(0)
  await expect(count('Inbox')).toHaveText('1')
})
