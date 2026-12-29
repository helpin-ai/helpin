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
  team_id: 'team-a',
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

const TEAM_A = { id: 'team-a', name: 'Engineering', workspace_id: WORKSPACE_ID };
const TEAM_B = { id: 'team-b', name: 'Design', workspace_id: WORKSPACE_ID };

async function installBoardMocks(page: Page, teams = [TEAM_A]) {
  await installSupportAppMocks(page, { pmAccess: true, pmTeams: teams });
  const boardRequests: URLSearchParams[] = [];
  const gridRequests: URLSearchParams[] = [];
  const updates: Array<{ id: string; body: Record<string, unknown> }> = [];
  await page.route('**/api/pm/**', async (route) => {
    const url = new URL(route.request().url());
    const json = (body: unknown) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    if (url.pathname === '/api/pm/workflows') {
      return json(teams.map((team, index) => ({
        workflow: { id: `wf-${index + 1}`, workspace_id: WORKSPACE_ID, name: team.name, team_id: team.id, default_state_id: 'st-todo' },
        states: STATES,
      })));
    }
    if (url.pathname === '/api/pm/tasks/board' || url.pathname === '/api/pm/tasks') {
      boardRequests.push(url.searchParams);
      const team = url.searchParams.get('team_id');
      const all = [TASK_1, TASK_2, TASK_3, { ...task(4, 'st-todo', []), team_id: 'team-b', workflow_id: 'wf-2' }];
      const visible = all.filter(t => !team || t.team_id === team);
      if (url.pathname === '/api/pm/tasks') {
        return json({ data: visible, total_pages: 1, total: visible.length, page: 1 });
      }
      return json(STATES.map((state) => {
        const tasks = visible.filter(t => t.workflow_state_id === state.id);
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
  return { boardRequests, gridRequests, updates };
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

test('Tasks restores one team, preserves the URL and switches without mixing cards', async ({ page }) => {
  const { boardRequests } = await installBoardMocks(page, [TEAM_A, TEAM_B]);
  const memberRequests: string[] = [];
  page.on('request', request => {
    if (new URL(request.url()).pathname === `/api/workspaces/${WORKSPACE_ID}/assignable-members`) {
      memberRequests.push(request.url());
    }
  });
  await page.addInitScript(() => {
    if (!localStorage.getItem('pm_workflow_ws-1')) localStorage.setItem('pm_workflow_ws-1', 'wf-2');
  });
  await page.goto('/w/workspace/pm/tasks', { waitUntil: 'domcontentloaded' });
  const cards = page.locator('[data-pm-task-card]');
  await expect(page).toHaveURL(/team=team-b/);
  await expect(cards).toHaveCount(1);
  await expect(cards.first()).toHaveAttribute('data-pm-task-card-id', 'task-4');
  expect(memberRequests).toHaveLength(1);
  await page.getByLabel('Task team').click();
  await expect(page.getByRole('option', { name: 'All teams' })).toHaveCount(0);
  await page.getByRole('option', { name: 'Engineering' }).click();
  await expect(page).toHaveURL(/team=team-a/);
  await expect(cards).toHaveCount(3);
  await expect(page.locator('[data-pm-task-card-id="task-4"]')).toHaveCount(0);
  await page.reload({ waitUntil: 'domcontentloaded' });
  await expect(cards).toHaveCount(3);
  await page.goto('/w/workspace/pm/tasks?team=removed&epic=test-epic', { waitUntil: 'domcontentloaded' });
  await expect(page).toHaveURL(/team=team-a/);
  expect(new URL(page.url()).searchParams.get('epic')).toBe('test-epic');
  await expect(cards).toHaveCount(3);
  expect(boardRequests.at(-1)?.get('epic_id')).toBe('test-epic');
  for (const request of boardRequests) {
    expect(request.get('team_id')).toBe(request.get('workflow_id') === 'wf-1' ? 'team-a' : 'team-b');
  }
});

test('List view follows the selected team', async ({ page }) => {
  const { boardRequests } = await installBoardMocks(page, [TEAM_A, TEAM_B]);
  await page.setViewportSize({ width: 820, height: 900 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/w/workspace/pm/tasks?team=team-a', { waitUntil: 'domcontentloaded' });
  await page.getByRole('button', { name: 'List view' }).click();
  await expect(page.getByText('Task 1', { exact: true }).first()).toBeVisible();
  await page.getByLabel('Task team').press('ArrowDown');
  await expect(page.getByRole('option', { name: 'Design' })).toBeVisible();
  await page.keyboard.press('End');
  await page.keyboard.press('Enter');
  await expect(page.getByText('Task 4', { exact: true }).first()).toBeVisible();
  await expect(page.getByText('Task 1', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'List view' })).toHaveAttribute('aria-pressed', 'true');
  expect(boardRequests.every(params => params.has('team_id'))).toBe(true);
});

test('Tasks ignores inaccessible teams in the link and in saved preferences', async ({ page }) => {
  const { boardRequests } = await installBoardMocks(page, [TEAM_A, TEAM_B]);
  await page.route(url => url.pathname === `/api/workspaces/${WORKSPACE_ID}/me`, route => route.fulfill({
    json: {
      workspace_id: WORKSPACE_ID,
      membership: { id: 'wm-2', role: 'member', status: 'active' },
      permissions: ['workspace.read', 'workspace.members.read', 'pm.read'],
      modules: ['pm'],
      team_memberships: [{ team_id: TEAM_B.id, role: 'member' }],
    },
  }));
  await page.addInitScript(() => localStorage.setItem('pm_workflow_ws-1', 'wf-1'));
  await page.goto('/w/workspace/pm/tasks?team=team-a', { waitUntil: 'domcontentloaded' });
  await expect(page).toHaveURL(/team=team-b/);
  await expect(page.locator('[data-pm-task-card]')).toHaveCount(1);
  await expect(page.getByLabel('Task team')).toHaveCount(0);
  expect(boardRequests.map(params => params.get('team_id'))).toEqual(['team-b']);
});

test('Tasks without an accessible team never requests a board', async ({ page }) => {
  const { boardRequests } = await installBoardMocks(page, []);
  await page.goto('/w/workspace/pm/tasks?team=removed', { waitUntil: 'domcontentloaded' });
  await expect(page.getByText('You need access to a team to view tasks.')).toBeVisible();
  expect(boardRequests).toHaveLength(0);
});

test('Tasks does not fall back to another team when its workflow fails to load', async ({ page }) => {
  const { boardRequests } = await installBoardMocks(page, [TEAM_A, TEAM_B]);
  await page.route(url => url.pathname === '/api/pm/workflows', route => route.fulfill({ json: [] }));
  await page.route(url => url.pathname === '/api/pm/workflows/resolve', route => route.fulfill({
    json: { workflow: { id: 'wf-1', team_id: 'team-a' }, states: STATES },
  }));
  await page.goto('/w/workspace/pm/tasks?team=team-b', { waitUntil: 'domcontentloaded' });
  await expect(page.getByText('Failed to resolve team workflow')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Add task' })).toBeDisabled();
  expect(boardRequests).toHaveLength(0);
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
  expect(gridRequests.at(-1)?.get('team_id')).toBe('team-a');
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

test('reopening a card removes it from the Done date group on drop', async ({ page }) => {
  test.setTimeout(90_000);
  const pages: string[] = [];
  page.on('request', request => {
    if (new URL(request.url()).pathname === '/api/pm/tasks/board/column') pages.push(request.url());
  });
  await installBoardMocks(page);
  const done = { ...STATES[0], id: 'st-done', name: 'Done', state_type: 'done' };
  const completed = { ...TASK_1, workflow_state_id: done.id, state_name: done.name, state_type: 'done', completed: true, completed_at: TASK_1.updated_at };
  await page.route('**/api/pm/tasks/board?**', route => route.fulfill({ json: [
    { state: done, tasks: [completed], task_count: 1, point_total: 0, has_more: false, task_groups: [{ key: 'today', label: 'Today', tasks: [completed] }] },
    { state: STATES[1], tasks: [TASK_2], task_count: 1, point_total: 0, has_more: false },
  ] }));
  await page.route('**/api/pm/tasks/task-1/move?**', route => route.fulfill({ json: { task: { ...TASK_1, workflow_state_id: 'st-doing', state_type: 'started', state_name: 'Doing', position: 0 } } }));
  await page.goto('/w/workspace/pm/tasks', { waitUntil: 'domcontentloaded' });
  const board = page.locator('[data-pm-board-columns]');
  const card = board.locator('[data-pm-task-card-id="task-1"]');
  const target = board.locator('[data-pm-task-card-id="task-2"]');
  await expect(board.getByText('Today', { exact: true })).toBeVisible({ timeout: 45_000 });
  const title = card.getByText('Task 1', { exact: true });
  await title.hover();
  const from = await center(title);
  const to = await center(target);
  await page.mouse.down();
  await page.mouse.move(from.x + 15, from.y, { steps: 4 });
  await expect(board.locator('[data-pm-board-drop-placeholder]')).toBeVisible();
  await page.mouse.move(to.x, to.y, { steps: 15 });
  const doing = board.locator('section').filter({ hasText: 'Doing' });
  await expect(doing.locator('[data-pm-board-drop-placeholder]')).toBeVisible();
  const saved = page.waitForRequest('**/api/pm/tasks/task-1/move?**', { timeout: 10_000 });
  await page.mouse.up();
  expect((await saved).postDataJSON().state_id).toBe('st-doing');
  await expect(board.getByText('Today', { exact: true })).toHaveCount(0);
  await expect(card).toHaveCount(1);
  await expect(doing.locator('[data-pm-task-card-id="task-1"]')).toBeVisible();
  expect(pages).toEqual([]);
});
