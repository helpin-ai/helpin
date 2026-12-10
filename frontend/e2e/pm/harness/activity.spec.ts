import { expect, test } from '@playwright/test';

const stamp = '2026-09-10T12:00:00Z';
const actor = { id: 'morgan', full_name: 'Morgan Lee', email: 'morgan@example.com', avatar_style: 'personas', avatar_seed: 'morgan' };
function change(id: string, action: string) {
  return {
    id, kind: 'change', occurred_at: stamp, actor,
    activity: { id, entity_type: 'task', entity_id: 'launch', workspace_id: 'ws', created_at: stamp, action },
  };
}

for (const theme of ['light', 'dark']) {
  test(`task changes show who, what changed, and earlier history in ${theme} mode`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route('**/api/pm/tasks/launch/updates**', async route => {
      const earlier = new URL(route.request().url()).searchParams.has('cursor');
      await route.fulfill({ json: {
        data: earlier ? [change('early', 'created this task in Backlog')] : [change('latest', 'changed priority from low to urgent')],
        next_cursor: earlier ? undefined : 'older', read_initialized: true,
      } });
    });
    await page.goto(`/e2e/pm/harness/activity.html?theme=${theme}`);
    const row = page.getByText('Morgan Lee changed priority from low to urgent', { exact: true });
    await expect(row).toBeVisible();
    await expect(row.locator('strong')).toHaveText(['Morgan Lee', 'low', 'urgent']);
    await expect(page.locator('img[alt="Morgan Lee"]')).toBeVisible();
    await page.getByRole('button', { name: 'Show earlier updates' }).click();
    await expect(page.getByText('Morgan Lee created this task in Backlog', { exact: true })).toBeVisible();
    await expect(row).toHaveCount(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({path: testInfo.outputPath('task-activity.png')});
  });
}

test('epic history emphasizes the member and both state names', async ({ page }) => {
  await page.goto('/e2e/pm/harness/activity.html?entity=epic');
  const row = page.getByText('Morgan Lee moved this epic from Planning to In progress', { exact: true });
  await expect(row.locator('strong')).toHaveText(['Morgan Lee', 'Planning', 'In progress']);
  await expect(page.getByText('state-2')).toHaveCount(0);
});
