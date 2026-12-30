import { expect, test, type Page } from '@playwright/test';
import { installSupportAppMocks, WORKSPACE_ID } from '../../support/fixtures/supportE2E';

const STATES = ['Backlog', 'To Do', 'Doing', 'Review', 'Testing', 'Ready'].map((name, position) => ({
  id: `st-${position}`, workflow_id: 'wf-1', name, state_type: position === 0 ? 'backlog' : 'started', position, color: null,
}));
const TASK = {
  id: 'task-1', workspace_id: WORKSPACE_ID, display_id: 1, task_key: 'TSK-1', team_id: 'team-a', name: 'Task 1', task_type: 'feature',
  workflow_id: 'wf-1', workflow_state_id: 'st-0', state_type: 'backlog', state_name: 'Backlog', owner_member_ids: ['wm-1'],
  priority: 'none', severity: 'none', position: 0, labels: [], created_at: '2026-12-09T00:00:00Z', updated_at: '2026-12-09T00:00:00Z',
};

async function openBoard(page: Page, reducedMotion: 'reduce' | 'no-preference' = 'reduce') {
  await page.emulateMedia({ reducedMotion });
  await page.setViewportSize({ width: 1280, height: 800 });
  await installSupportAppMocks(page, { pmAccess: true, pmTeams: [{ id: 'team-a', name: 'Engineering', workspace_id: WORKSPACE_ID }] });
  await page.route('**/api/pm/**', route => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/pm/workflows') {
      return route.fulfill({ json: [{ workflow: { id: 'wf-1', workspace_id: WORKSPACE_ID, name: 'Engineering', team_id: 'team-a', default_state_id: 'st-0' }, states: STATES }] });
    }
    if (pathname === '/api/pm/tasks/board') {
      return route.fulfill({ json: STATES.map((state, index) => ({ state, tasks: index ? [] : [TASK], task_count: index ? 0 : 1, point_total: 0, has_more: false })) });
    }
    if (pathname === '/api/pm/tasks/board/grid') {
      return route.fulfill({ json: [{ group: 'wm-1', column: 'st-0', tasks: [TASK], task_count: 1, point_total: 0, has_more: false }] });
    }
    return route.fulfill({ json: [] });
  });
  await page.goto('/w/workspace/pm/tasks', { waitUntil: 'domcontentloaded' });
  await expect(page.locator('[data-pm-task-card]')).toHaveCount(1, { timeout: 90_000 });
}

async function pull(page: Page, from: { x: number; y: number }, dx: number) {
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.mouse.move(from.x + dx, from.y, { steps: 8 });
  await page.mouse.up();
}

const scrollLeft = (page: Page, board: string) => page.locator(board).evaluate(view => view.scrollLeft);

test.beforeEach(() => { test.setTimeout(120_000); });

test('pulling empty space or a header moves the board, and a card keeps its own drag', async ({ page }) => {
  await openBoard(page);
  const board = '[data-pm-board-columns]';
  const column = (await page.locator(`${board} section`).nth(1).boundingBox())!;

  await pull(page, { x: column.x + 200, y: column.y + 400 }, -150);
  expect(await scrollLeft(page, board)).toBe(150);
  expect(await page.evaluate(() => getSelection()?.toString())).toBe('');

  await pull(page, { x: column.x + 60, y: column.y + 28 }, 150);
  expect(await scrollLeft(page, board)).toBe(0);

  // Selected text must not turn the pull into a browser drag.
  await page.evaluate(() => getSelection()?.selectAllChildren(document.body));
  await pull(page, { x: column.x + 200, y: column.y + 400 }, -150);
  expect(await scrollLeft(page, board)).toBe(150);
  await pull(page, { x: column.x + 60, y: column.y + 28 }, 150);
  await page.evaluate(() => getSelection()?.removeAllRanges());

  const card = page.locator('[data-pm-task-card]');
  await expect(card).toHaveCSS('cursor', 'pointer');
  const box = (await card.boundingBox())!;
  await page.mouse.move(box.x + 60, box.y + 30);
  await page.mouse.down();
  await page.mouse.move(box.x + 100, box.y + 40, { steps: 5 });
  await expect(page.locator('[data-pm-board-drop-placeholder]')).toBeVisible();
  expect(await scrollLeft(page, board)).toBe(0);
  await page.keyboard.press('Escape');
  await page.mouse.up();
});

test('momentum continues after release but stops when a card receives focus', async ({ page }) => {
  await page.clock.install();
  await openBoard(page, 'no-preference');
  const board = '[data-pm-board-columns]';
  const card = page.locator('[data-pm-task-card]');
  const { x, y } = (await page.locator(board).boundingBox())!;

  // Keep the flick and the focus change independent of browser and CI speed.
  await page.clock.pauseAt(new Date(Date.now() + 1000));
  await page.mouse.move(x + 500, y + 400);
  await page.mouse.down();
  await page.clock.runFor(40);
  await page.mouse.move(x + 280, y + 400);
  await page.mouse.up();
  await page.clock.runFor(48);
  expect(await scrollLeft(page, board)).toBeGreaterThan(220);
  await expect(card).not.toBeInViewport();

  await card.focus();
  await page.clock.runFor(600);
  await expect(card).toBeFocused();
  await expect(card).toBeInViewport();
});

test('a pull that starts on a collapsed column does not expand it', async ({ page }) => {
  await openBoard(page);
  const board = '[data-pm-board-columns]';
  const column = page.locator(`${board} section`).nth(1);
  await column.hover();
  await column.getByRole('button').first().click();
  await expect(column).toHaveCSS('width', '44px');
  const box = (await column.boundingBox())!;
  await pull(page, { x: box.x + 20, y: box.y + 400 }, -60);
  expect(await scrollLeft(page, board)).toBe(60);
  await expect(column).toHaveCSS('width', '44px');
  await column.click();
  await expect(column).not.toHaveCSS('width', '44px');
});

test('the grouped board can be pulled, and cards come back when grouping is turned off', async ({ page }) => {
  await openBoard(page);
  await page.getByRole('button', { name: 'Group by: None' }).click();
  await page.getByRole('option', { name: 'Members' }).click();
  const cell = (await page.locator('[data-swimlane-cell="wm-1|st-1"]').boundingBox())!;
  await pull(page, { x: cell.x + 200, y: cell.y + 40 }, -150);
  expect(await scrollLeft(page, '[data-pm-board-swimlanes]')).toBe(150);

  await page.getByRole('button', { name: 'Group by: Members' }).click();
  await page.getByRole('option', { name: 'None' }).click();
  await expect(page.locator('[data-pm-board-columns] [data-pm-task-card]')).toHaveCount(1);
});
