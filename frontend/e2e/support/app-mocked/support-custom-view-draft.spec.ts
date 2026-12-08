import { expect, test } from '@playwright/test'
import { installSupportAppMocks, WORKSPACE_SLUG } from '../fixtures/supportE2E'

// The web sidebar remounts as a sheet below 768px; the custom-view editor must not go with it.
test('an unsaved custom view survives resizing across the mobile breakpoint', async ({ page, baseURL }) => {
  test.setTimeout(90_000)
  await page.setViewportSize({ width: 1440, height: 900 })
  await installSupportAppMocks(page)

  await page.goto(`${baseURL}/w/${WORKSPACE_SLUG}/support`, { waitUntil: 'domcontentloaded' })
  await page.getByRole('button', { name: 'Create custom view' }).click({ timeout: 60_000 })
  const dialog = page.getByRole('dialog', { name: 'Create view' })
  await dialog.getByLabel('Name').fill('Tier 2 escalations')

  // Below the breakpoint the open conversation's mobile sheet covers the editor,
  // so check the draft is still mounted rather than visible.
  await page.setViewportSize({ width: 700, height: 900 })
  await expect(page.locator('#support-custom-view-name')).toHaveValue('Tier 2 escalations')

  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByLabel('Name')).toHaveValue('Tier 2 escalations')
})
