import { expect, test, type Page } from '@playwright/test';
import { installSupportAppMocks, WORKSPACE_ID } from '../../support/fixtures/supportE2E';

const STATES = [
  { id: 'st-todo', workflow_id: 'wf-1', name: 'To Do', state_type: 'unstarted', position: 0, color: null },
  { id: 'st-doing', workflow_id: 'wf-1', name: 'Doing', state_type: 'started', position: 1, color: null },
  { id: 'st-review', workflow_id: 'wf-1', name: 'Review', state_type: 'started', position: 2, color: null },
];

const task = (displayId: number, stateId: string, owners: string[]) => ({
  id: `task-${displayId}`,
  workspace_id: WORKSPACE_ID,
  display_id: displayId,
  task_key: `TSK-${displayId}`,
  name: `Task ${displayId}`,
  task_type: 'feature',
  workflow_id: 'wf-1',
  workflow_state_id: stateId,
  state_type: STATES.find((state) => state.id === stateId)!.state_type,
  state_name: STATES.find((state) => state.id === stateId)!.name,
  owner_member_ids: owners,
  priority: 'none',
  severity: 'none',
  position: displayId,
  labels: [],
  created_at: '2026-12-09T00:00:00Z',
  updated_at: '2026-12-09T00:00:00Z',
});

// Task 1 is shared by Alice (wm-1) and Charlie (wm-3); Task 2 belongs to Bob (wm-2).
const TASK_1 = task(1, 'st-todo', ['wm-1', 'wm-3']);
const TASK_2 = task(2, 'st-doing', ['wm-2']);
const TASK_3 = { ...task(3, 'st-review', []), name: 'Task 3 ' + 'long_identifier_'.repeat(10) };

async function installBoardMocks(page: Page) {
  await installSupportAppMocks(page, { pmAccess: true });
  const gridRequests: URLSearchParams[] = [];
  const updates: Array<{ id: string; body: Record<string, unknown> }> = [];
  await page.route('**/api/pm/**', async (route) => {
    const url = new URL(route.request().url());
    const json = (body: unknown) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    if (url.pathname === '/api/pm/workflows') {
      return json([{ workflow: { id: 'wf-1', workspace_id: WORKSPACE_ID, name: 'Default', team_id: null, default_state_id: 'st-todo' }, states: STATES }]);
    }
    if (url.pathname === '/api/pm/tasks/board') {
      return json(STATES.map((state) => {
        const tasks = [TASK_1, TASK_2, TASK_3].filter((t) => t.workflow_state_id === state.id);
        return { state, tasks, task_count: tasks.length, point_total: 0, has_more: false };
      }));
    }
    if (url.pathname === '/api/pm/tasks/board/grid') {
      gridRequests.push(url.searchParams);
      const byType = url.searchParams.get('columns') === 'state_type';
      const column = (t: typeof TASK_1) => (byType ? t.state_type : t.workflow_state_id);
      return json([
        { group: 'wm-1', column: column(TASK_1), tasks: [TASK_1], task_count: 1, point_total: 0, has_more: false },
        { group: 'wm-3', column: column(TASK_1), tasks: [TASK_1], task_count: 1, point_total: 0, has_more: false },
        { group: 'wm-2', column: column(TASK_2), tasks: [TASK_2], task_count: 1, point_total: 0, has_more: false },
        { group: '', column: column(TASK_3), tasks: [TASK_3], task_count: 1, point_total: 0, has_more: false },
      ]);
    }
    if (route.request().method() === 'PUT' && url.pathname.startsWith('/api/pm/tasks/')) {
      const id = url.pathname.split('/').pop()!;
      updates.push({ id, body: route.request().postDataJSON() });
      return json({ task: { id } });
    }
    return json([]);
  });
  return { gridRequests, updates };
}

async function dragTo(page: Page, from: { x: number; y: number }, to: () => Promise<{ x: number; y: number }>) {
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.mouse.move(from.x + 12, from.y + 12, { steps: 4 });
  const target = await to();
  await page.mouse.move(target.x, target.y, { steps: 12 });
  await page.mouse.up();
}

const center = async (locator: ReturnType<Page['locator']>) => {
  const box = (await locator.boundingBox())!;
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
};

test.beforeEach(async ({ page }) => {
  test.setTimeout(240_000);
  await page.setViewportSize({ width: 1600, height: 1000 });
});

test('long task titles do not expand board columns', async ({ page }) => {
  await installBoardMocks(page);
  await page.goto('/w/workspace/pm/tasks', { waitUntil: 'domcontentloaded' });
  await page.getByRole('button', { name: 'Categories' }).click({ timeout: 90_000 });
  await expect(page.locator('[data-category-column="started"]').getByText(TASK_3.name)).toBeVisible();
  const columns = page.locator('[data-pm-board-columns]');
  expect(await columns.evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0);

  await page.getByRole('button', { name: 'Group by: None' }).click();
  await page.getByRole('option', { name: 'Epic' }).click();
  const board = page.locator('[data-pm-board-swimlanes]');
  await expect(board.getByText(TASK_3.name)).toBeVisible();
  expect(await board.evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0);

  await page.setViewportSize({ width: 820, height: 900 });
  await expect(board.locator('[data-swimlane-cell]').first()).toHaveCSS('width', '300px');
});

test('category columns and member swimlanes move only the dragged member', async ({ page }, testInfo) => {
  const { gridRequests, updates } = await installBoardMocks(page);
  await page.goto('/w/workspace/pm/tasks', { waitUntil: 'domcontentloaded' });
  await page.getByRole('button', { name: 'Categories' }).click({ timeout: 90_000 });

  const inProgress = page.locator('[data-category-column="started"]');
  await expect(inProgress.getByText('In Progress', { exact: true })).toBeVisible();
  await expect(inProgress.getByText('Task 2')).toBeVisible();
  await expect(inProgress.getByText('Task 3')).toBeVisible();

  await page.getByRole('button', { name: 'Group by: None' }).click();
  await page.getByRole('option', { name: 'Members' }).click();
  await expect(page.locator('[data-swimlane]')).toHaveCount(4);
  expect(gridRequests.at(-1)?.get('columns')).toBe('state_type');
  expect(gridRequests.at(-1)?.get('group_by')).toBe('owner');
  await expect(page.locator('[data-swimlane]').last()).toHaveAttribute('aria-label', 'Unassigned');
  await page.screenshot({ path: testInfo.outputPath('board-member-swimlanes.png'), animations: 'disabled' });

  // Drag Alice's copy of the shared task to Bob's lane, onto the Review state of In Progress.
  const card = page.locator('[data-swimlane="wm-1"]').getByText('Task 1');
  await dragTo(page, await center(card), () => center(page.locator('[data-swimlane-cell="wm-2|started"]').getByText('Review', { exact: true })));

  await expect.poll(() => updates.length).toBe(1);
  expect(updates[0]).toEqual({ id: 'task-1', body: { owner_member_ids: ['wm-3', 'wm-2'], workflow_state_id: 'st-review' } });
});

test('collapsed swimlanes and the layout survive a reload', async ({ page }) => {
  await installBoardMocks(page);
  await page.goto('/w/workspace/pm/tasks', { waitUntil: 'domcontentloaded' });
  await page.getByRole('button', { name: 'Group by: None' }).click({ timeout: 90_000 });
  await page.getByRole('option', { name: 'Members' }).click();
  const bobDivider = page.locator('[data-swimlane="wm-2"] > button');
  await bobDivider.click();
  await expect(bobDivider).toHaveAttribute('aria-expanded', 'false');

  await page.reload({ waitUntil: 'domcontentloaded' });
  await expect(page.getByRole('button', { name: 'Group by: Members' })).toBeVisible({ timeout: 90_000 });
  await expect(page.locator('[data-swimlane="wm-2"] > button')).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('[data-swimlane="wm-2"] [data-swimlane-cell]')).toHaveCount(0);
  await expect(page.locator('[data-swimlane="wm-1"] [data-swimlane-cell]').first()).toBeVisible();
});
