import { expect, test } from '@playwright/test'
import { installSupportAppMocks, WORKSPACE_ID, WORKSPACE_SLUG } from '../fixtures/supportE2E'
import { installCoverageMocks } from '../fixtures/coverageE2E'

for (const colorScheme of ['light', 'dark'] as const) {
  test(`coverage keeps the next run and exact failure counts visible in ${colorScheme} mode`, async ({ page }) => {
    if (colorScheme === 'dark') await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ colorScheme })
    await installSupportAppMocks(page)
    const writes: string[] = []
    page.on('request', (request) => {
      if (request.url().includes('/api/support/coverage/') && request.method() !== 'GET') {
        writes.push(request.method())
      }
    })
    await page.route('**/api/support/coverage/v2/health?*', (route) =>
      route.fulfill({
        json: {
          healthy: false,
          schedule_status: 'scheduled',
          next_run_at: '2099-07-14T06:00:00Z',
          latest_batch: { status: 'succeeded' },
          failure_counts: { dead_letter: 61, paused_configuration: 1, retryable: 7 },
          failures: Array.from({ length: 25 }, () => ({
            status: 'dead_letter', failure_message: 'internal diagnostic',
          })),
          rollout: { capture_enabled: true, read_v2_enabled: true },
        },
      }),
    )
    await page.goto(`/w/${WORKSPACE_SLUG}/support/coverage`)
    const notice = page.locator('p[role="status"]').filter({ hasText: '61 conversations' })
    await expect(notice).toBeVisible({ timeout: 20_000 })
    await expect(notice).toContainText('1 conversation is waiting for an administrator')
    await expect(notice).toContainText('7 conversations will be retried in the next run')
    await expect(page.locator('[data-sonner-toast]')).toHaveCount(0)
    const next = page.locator('time').filter({ hasText: 'Next analysis' })
    await expect(next).toBeVisible()
    await next.focus()
    await expect(next).toBeFocused()
    await expect(page.getByRole('tooltip')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.getByText('internal diagnostic')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Re-analyze' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Check for duplicate gaps' })).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    expect(writes).toEqual([])
    await page.screenshot({ path: test.info().outputPath(`analysis-${colorScheme}.png`), animations: 'disabled' })
  })
}

test('a partial duplicate check keeps review counts on reload without resubmitting', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await installCoverageMocks(page)
  let submissions = 0
  const result = {
    run_id: 'run', status: 'completed', gaps_scanned: 3, auto_merged: 0, suggestions_created: 1,
    embedding_status: 'partial', missing_embeddings: 1, completed_at: '2026-06-17T14:00:02Z',
    progress: { total: 3, checked: 2, reused: 80, waiting: 1, exhausted: 0, next: '2026-06-17T14:15:02Z' },
  }
  await page.route('**/api/support/coverage/clusters/rebuild?*', (route) => {
    expect(route.request().method()).toBe('POST')
    submissions++
    return route.fulfill({ json: result })
  })
  await page.route('**/api/support/coverage/clusters/rebuild/latest?*', (route) =>
    route.fulfill({ json: submissions ? {
      ...result, workspace_id: WORKSPACE_ID, id: result.run_id,
      metadata: { embedding_status: 'partial', missing_embeddings: 1, progress: result.progress },
    } : null }),
  )
  await page.goto(`/w/${WORKSPACE_SLUG}/support/coverage`)
  const button = page.getByRole('button', { name: 'Check for duplicate gaps' })
  await expect(button).toBeEnabled({ timeout: 20_000 })
  await button.focus()
  await expect(page.getByRole('tooltip')).toContainText('A reviewer decides')
  await button.press('Enter')
  await expect(page.locator('[data-sonner-toast][data-type="warning"]')).toContainText('1 queued for retry')
  const summary = page.getByText('2 of 3 gaps checked · 80 unchanged · 1 queued for retry · 1 pair awaiting review')
  await expect(summary).toBeVisible()
  await expect(page.getByRole('button', { name: 'Show 1 gap with suggestions' })).toBeVisible()
  await page.reload()
  await expect(summary).toBeVisible()
  await expect(page.locator('[data-sonner-toast]')).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  expect(submissions).toBe(1)
  await page.screenshot({ path: test.info().outputPath('partial-check.png'), animations: 'disabled' })
})
