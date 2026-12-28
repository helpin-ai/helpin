import { expect, test, type Page } from '@playwright/test'
import { CONVERSATION_ID, installSupportAppMocks, WORKSPACE_SLUG } from '../fixtures/supportE2E'

const path = `/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}`

async function throttleNextRead(page: Page, pattern = '**/api/auth/me') {
  await page.route(pattern, (route) => route.fulfill({
    status: 429,
    headers: { 'Retry-After': '5', 'Access-Control-Expose-Headers': 'Retry-After' },
    json: { error: 'rate limit exceeded, retry shortly' },
  }), { times: 1 })
}

test('a rate-limited session check keeps the conversation URL until retry succeeds', async ({ page }) => {
  test.setTimeout(90_000)
  await installSupportAppMocks(page)
  const row = page.locator(`[data-conversation-id="${CONVERSATION_ID}"]`)
  await page.goto(path)
  await expect(row).toBeVisible({ timeout: 60_000 })

  await throttleNextRead(page)
  await page.reload()
  const heading = page.getByRole('heading', { name: /Too many requests/ })
  await expect(heading).toHaveText(/Too many requests\. Try again in [2-5] seconds\./, { timeout: 15_000 })
  await expect(page.getByText('Your session is saved.', { exact: false })).toHaveCount(0)
  await expect(page).toHaveURL(path)
  await expect(row).toHaveCount(0)
  await expect(heading).toHaveText('Too many requests. Try again in 1 second.')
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
  await throttleNextRead(page)
  await page.goto(path)
  await expect(page.getByRole('heading', { name: /Too many requests/ })).toBeVisible({ timeout: 60_000 })
  await expect(page).toHaveURL((url) => url.pathname === '/login' && url.searchParams.get('redirect') === path, { timeout: 15_000 })
})

test('a rate-limited inbox automatically retries the list without showing a raw error', async ({ page }) => {
  test.setTimeout(90_000)
  await installSupportAppMocks(page)
  await throttleNextRead(page, '**/api/support/inbox/conversations?*per_page=50*')
  await page.goto(path)
  const timer = page.getByRole('timer').filter({ hasText: 'Too many requests.' })
  await expect(timer).toHaveText(/^Too many requests\. Try again in [2-5] seconds\.$/, { timeout: 60_000 })
  await expect(timer).toHaveText('Too many requests. Try again in 1 second.')
  await expect(page.locator(`[data-conversation-id="${CONVERSATION_ID}"]`)).toBeVisible({ timeout: 15_000 })
  await expect(timer).toHaveCount(0)
})

test('a network failure still offers a manual retry', async ({ page }) => {
  test.setTimeout(90_000)
  await installSupportAppMocks(page)
  await page.route('**/api/auth/me', (route) => route.abort(), { times: 1 })
  await page.goto(path)
  await expect(page.getByText('Check your connection and try again.')).toBeVisible({ timeout: 60_000 })
  await page.getByRole('button', { name: 'Retry', exact: true }).press('Enter')
  await expect(page.locator(`[data-conversation-id="${CONVERSATION_ID}"]`)).toBeVisible({ timeout: 15_000 })
})
