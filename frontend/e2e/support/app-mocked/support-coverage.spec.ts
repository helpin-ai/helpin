import { expect, test, type Page } from '@playwright/test'
import { installCoverageMocks } from '../fixtures/coverageE2E'
import { WORKSPACE_SLUG } from '../fixtures/supportE2E'

const now = '2026-09-20T10:00:00Z'
const gap = {
  id: 'gap-1',
  workspace_id: 'ws-1',
  title: 'Customers cannot cancel a scheduled job',
  canonical_title: 'Customers cannot cancel a scheduled job',
  topic_title: '',
  gap_kind: 'action',
  v1_gap_type: 'needs_review',
  status: 'open',
  confidence: 0.9,
  evidence_count: 12,
  evidence_30d: 8,
  impact_tier: 'medium',
  first_seen_at: now,
  last_seen_at: now,
  suggestions: [],
  recommendations: [],
  analysis_explanation: {
    customer_need: 'Cancel a job before it runs.',
    ai_failure: 'No cancellation tool was available.',
    human_resolution: 'The team cancelled the job.',
  },
  evidence: [{
    id: 'source', gap_id: 'gap-1', evidence_type: 'daily_conversation_analysis',
    conversation_id: 'conv-1', excerpt: 'Can I cancel the scheduled job?', created_at: now,
  }],
  related_articles: [],
}

async function setup(
  page: Page,
  options: { listFails?: boolean; detailFails?: boolean } = {},
) {
  await page.route('https://unpkg.com/react-scan/**', (route) => route.abort())
  await installCoverageMocks(page)
  await page.route('**/api/support/coverage/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    const json = (body: unknown, status = 200) =>
      route.fulfill({
        status,
        contentType: 'application/json',
        body: JSON.stringify(body),
      })
    if (path.endsWith('/summary'))
      return json({
        total_open_gaps: 1,
        new_gaps_this_week: 1,
        gaps_fixed_this_week: 0,
        total_evidence_count: 12,
      })
    if (path.endsWith('/gaps')) {
      if (options.listFails) return json({ error: 'Unavailable' }, 503)
      const params = new URL(route.request().url()).searchParams
      return json(
        params.has('has_merge_suggestions') || params.get('status') !== 'open' ||
        (params.has('gap_kind') && params.get('gap_kind') !== gap.gap_kind)
          ? { items: [], total: 0 }
          : { items: [gap], total: 1 },
      )
    }
    if (path.endsWith('/gaps/gap-1'))
      return options.detailFails
        ? json({ error: 'Unavailable' }, 503)
        : json(gap)
    if (path.endsWith('/status')) return json({ error: 'Save failed' }, 500)
    if (path.endsWith('/merge-suggestions')) return json([])
    if (path.endsWith('/latest')) return json(null)
    if (path.endsWith('/v2/health'))
      return json({
        healthy: true,
        latest_batch: null,
        failures: [],
        rollout: { read_v2_enabled: true, capture_enabled: true },
      })
    return json({ error: 'Unexpected coverage request' }, 500)
  })
  await page.route('**/api/agents?*', (route) => route.fulfill({ json: [] }))
  await page.route('**/api/docs/spaces?*', (route) =>
    route.fulfill({ json: [] }),
  )
  await page.goto(`/w/${WORKSPACE_SLUG}/support/coverage`)
  await expect(
    page.getByRole('heading', { name: 'Support coverage', exact: true }),
  ).toBeVisible({ timeout: 20_000 })
}

test('keyboard filtering links actionable gaps directly to source evidence', async ({ page }) => {
  await setup(page)
  const item = page.getByRole('button', { name: /Customers cannot cancel/ })
  await expect(item).toContainText('Action or workflow')
  await expect(page.getByRole('tab', { name: 'Customer topics' })).toHaveCount(0)
  await page.screenshot({ path: test.info().outputPath('coverage-desktop.png') })
  await page.getByRole('tab', { name: 'All gaps' }).focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('tab', { name: 'Content gaps' })).toBeFocused()
  await expect(page.getByText('No gaps match this filter')).toBeVisible()
  await expect(item).toHaveCount(0)
  await page.getByRole('tab', { name: 'Action gaps' }).click()
  await item.click()
  const findings = page.locator('[data-agent-context-message]')
  await expect(findings).toContainText('No cancellation tool was available.')
  await expect(findings).toContainText('The team cancelled the job.')
  await expect(findings.getByRole('link', { name: /Can I cancel the scheduled job/ })).toHaveAttribute(
    'href', '/w/workspace/support/conv-1',
  )
})

test('coverage shows load failures with a retry instead of an empty success state', async ({
  page,
}) => {
  await setup(page, { listFails: true })
  await expect(page.getByRole('alert')).toContainText(
    'Could not load coverage gaps',
  )
  await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible()
  await expect(page.getByText('No open coverage gaps.')).not.toBeVisible()
})

test('failed detail requests stop loading and can be retried', async ({
  page,
}) => {
  await setup(page, { detailFails: true })
  await page.getByRole('button', { name: /Customers cannot cancel/ }).click()
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText(
    'Could not load this gap',
  )
  await expect(
    page.getByRole('dialog').getByRole('button', { name: 'Try again' }),
  ).toBeVisible()
})

test('failed status changes keep the gap open for review', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: /Customers cannot cancel/ }).click()
  await page.getByRole('button', { name: 'Mark resolved' }).click()
  await expect(
    page.getByText('Could not update this gap. Your changes were not saved.'),
  ).toBeVisible()
  await expect(page.getByRole('dialog')).toBeVisible()
})

test('a stale decision sends the status shown and reloads the team’s decision', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: /Customers cannot cancel/ }).click()
  await expect(page.getByRole('button', { name: 'Mark resolved' })).toBeVisible()
  await page.route('**/api/support/coverage/gaps/gap-1?*', (route) =>
    route.fulfill({ json: { ...gap, status: 'done', issue_resolved: true } }),
  )
  await page.route('**/api/support/coverage/gaps/gap-1/status?*', (route) =>
    route.fulfill({ status: 409, json: { error: 'Already resolved' } }),
  )
  const request = page.waitForRequest('**/api/support/coverage/gaps/gap-1/status?*')
  await page.getByRole('button', { name: 'Mark resolved' }).click()
  expect((await request).postDataJSON()).toEqual({ status: 'done', from_status: 'open' })
  await expect(page.getByText('This gap changed. Check its current status and try again.')).toBeVisible()
  await expect(page.getByRole('dialog').getByRole('button', { name: /Reopen/ })).toBeVisible()
})

test('coverage is usable at a narrow width and in dark mode', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await setup(page)
  await expect(page.locator('html')).toHaveClass(/dark/)
  await expect(
    page.getByRole('button', { name: /Customers cannot cancel/ }),
  ).toBeVisible()
  const overflowing = await page.evaluate(
    () => document.documentElement.scrollWidth > window.innerWidth,
  )
  expect(overflowing).toBe(false)
  await page.screenshot({ path: test.info().outputPath('coverage-mobile-dark.png') })
  await page.getByRole('tab', { name: 'Content gaps' }).click()
  await expect(page.getByText('No gaps match this filter')).toBeVisible()
  await page.getByText('Clear filters', { exact: true }).click()
  await expect(page.getByRole('button', { name: /Customers cannot cancel/ })).toBeVisible()
})

test('failed keep-separate decisions retain the suggestion and source evidence for retry', async ({ page }) => {
  await setup(page)
  await page.route('**/api/support/coverage/gaps/gap-1/merge-suggestions?*', (route) =>
    route.fulfill({ json: [{
      id: 'pair', source_gap_id: gap.id, target_gap_id: 'other', status: 'pending',
      target_gap: { id: 'other', title: 'Reschedule an existing job' },
      similarity_score: 0.84, combined_evidence_count: 14,
    }] }),
  )
  let attempts = 0
  await page.route('**/api/support/coverage/merge-suggestions/pair/dismiss?*', (route) => {
    attempts++
    return attempts === 1
      ? route.fulfill({ status: 409, json: { error: 'Review could not be saved' } })
      : route.fulfill({ json: { success: true } })
  })
  await page.getByRole('button', { name: /Customers cannot cancel/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByText('Similar gaps (1)').click()
  const keepSeparate = dialog.getByRole('button', { name: 'Keep separate' })
  await keepSeparate.click()
  await expect(page.locator('[data-sonner-toast][data-type="error"]')).toBeVisible()
  await expect(dialog.getByText('Reschedule an existing job')).toBeVisible()
  await expect(dialog.locator('[data-agent-context-message]')).toContainText('No cancellation tool was available.')
  await expect(keepSeparate).toBeEnabled()
  await keepSeparate.click()
  await expect(dialog.getByText('Similar gaps (1)')).toHaveCount(0)
  expect(attempts).toBe(2)
})
