import { expect, test, type Page } from '@playwright/test'
import { CONVERSATION_ID, installSupportAppMocks, WORKSPACE_SLUG } from '../fixtures/supportE2E'

const path = `/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}`

async function throttleNextSessionCheck(page: Page) {
  await page.route('**/api/auth/me', (route) => route.fulfill({
    status: 429,
    headers: { 'Retry-After': '60' },
    json: { error: 'rate limit exceeded, retry shortly' },
  }), { times: 1 })
}

test('a rate-limited session check keeps the conversation URL until retry succeeds', async ({ page }) => {
  test.setTimeout(90_000)
  await installSupportAppMocks(page)
  const row = page.locator(`[data-conversation-id="${CONVERSATION_ID}"]`)
  await page.goto(path)
  await expect(row).toBeVisible({ timeout: 60_000 })

  await throttleNextSessionCheck(page)
  await page.reload()
  const retry = page.getByRole('button', { name: 'Retry', exact: true })
  await expect(retry).toBeVisible({ timeout: 15_000 })
  await expect(page).toHaveURL(path)
  await expect(row).toHaveCount(0)

  await retry.press('Enter')
  await expect(row).toBeVisible({ timeout: 15_000 })
  await expect(page).toHaveURL(path)
})

test('a retry with an expired session still goes to sign-in with the original destination', async ({ page }) => {
  test.setTimeout(90_000)
  await page.setViewportSize({ width: 375, height: 720 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await installSupportAppMocks(page)
  await page.route(/\/api\/auth\/(me|refresh)$/, (route) =>
    route.fulfill({ status: 401, json: { error: 'Session expired' } }))
  await throttleNextSessionCheck(page)
  await page.goto(path)
  await page.getByRole('button', { name: 'Retry', exact: true }).click({ timeout: 60_000 })
  await expect(page).toHaveURL((url) => url.pathname === '/login' && url.searchParams.get('redirect') === path)
})
