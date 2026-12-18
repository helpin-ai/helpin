import { expect, test, type Page } from '@playwright/test';
import { buildConversation, CONVERSATION_ID, installSupportAppMocks, WORKSPACE_SLUG } from '../fixtures/supportE2E';

// Enough teammates that the assignee menu keeps its search box.
const ASSIGNEES = ['Alice Agent', 'Bob Agent', 'Charlie Agent', 'Dana Lee', 'Eli Moss', 'Fay Wong', 'Gus Hart', 'Hana Ito', 'Ivan Ruiz', 'Jo Park', 'Kim Diaz', 'Lou Grant']
  .map((name, index) => ({
    id: `member-${index}`,
    user_id: `user-${index}`,
    role: 'member',
    email: `${name.split(' ')[0].toLowerCase()}@example.com`,
    display_name: name,
    avatar_url: null,
    status: 'active',
  }));

async function openInbox(page: Page) {
  await installSupportAppMocks(page, { pmAccess: true });
  await page.route((url) => url.pathname === `/api/support/inbox/conversations/${CONVERSATION_ID}/assignees`, (route) => route.fulfill({ json: ASSIGNEES }));
  const statuses: string[] = [];
  await page.route((url) => url.pathname === `/api/support/inbox/conversations/${CONVERSATION_ID}/status`, (route) => {
    const { status } = route.request().postDataJSON() as { status: string };
    statuses.push(status);
    return route.fulfill({ json: { ...buildConversation(), status } });
  });
  const assignments: unknown[] = [];
  await page.route((url) => url.pathname === `/api/support/inbox/conversations/${CONVERSATION_ID}/assign-user`, (route) => {
    assignments.push(route.request().postDataJSON());
    return route.fulfill({ json: { success: true } });
  });
  await page.goto(`/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}`);
  await expect(page.getByRole('button', { name: 'Resolve', exact: true })).toBeVisible({ timeout: 60_000 });
  return { statuses, assignments };
}

/** Moves focus out of every text field, where a key press is not typing. */
async function leaveTextFields(page: Page) {
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
}

test('a stray E or A changes nothing, Ctrl+E resolves and A opens the assignee search', async ({ page }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.addInitScript(() => Object.defineProperty(navigator, 'platform', { get: () => 'Linux x86_64' }));
  const { statuses, assignments } = await openInbox(page);
  await page.getByRole('button', { name: 'Resolve', exact: true }).hover();
  await expect(page.getByRole('tooltip')).toContainText('Ctrl+E');
  await page.locator('button[aria-keyshortcuts="A"]').hover();
  await expect(page.getByRole('tooltip', { name: /Assign.*A/ })).toBeVisible();

  await leaveTextFields(page);
  await page.keyboard.press('e');
  await page.keyboard.press('a');
  const search = page.getByPlaceholder('Search members...');
  await expect(search).toBeFocused();
  await page.keyboard.type('bob');
  await expect(page.getByRole('option', { name: /Bob Agent/ })).toBeVisible();
  await expect(page.getByRole('option', { name: /Alice Agent/ })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(search).toHaveCount(0);
  expect(statuses).toEqual([]);
  expect(assignments).toEqual([]);

  await leaveTextFields(page);
  await page.keyboard.press('Control+e');
  await expect.poll(() => statuses).toEqual(['resolved']);
});

test('the shortcut list names Command keys on Apple devices', async ({ page }) => {
  test.setTimeout(90_000);
  await page.addInitScript(() => Object.defineProperty(navigator, 'platform', { get: () => 'MacIntel' }));
  await openInbox(page);
  await page.getByRole('button', { name: 'Resolve', exact: true }).hover();
  await expect(page.getByRole('tooltip')).toContainText('⌘E');
  await leaveTextFields(page);
  await page.keyboard.press('?');
  const dialog = page.getByRole('dialog', { name: 'Keyboard shortcuts' });
  await expect(dialog.getByText('⌘E', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Assign', { exact: true })).toBeVisible();
});

test('the account menu opens a searchable list across modules without enabling inbox actions', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { statuses } = await openInbox(page);
  await page.getByRole('button', { name: 'Account menu' }).click();
  const item = page.getByRole('menuitem', { name: /Keyboard shortcuts/ });
  await expect(item).toContainText('?');
  await item.click();
  const dialog = page.getByRole('dialog', { name: 'Keyboard shortcuts' });
  await expect(dialog.getByRole('button', { name: 'Support' })).toHaveAttribute('aria-pressed', 'true');
  await expect(dialog.getByText('Open waiting options')).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'CRM' })).toHaveCount(0);
  const search = dialog.getByRole('searchbox');
  await search.fill('range of tasks');
  await expect(dialog.getByText('Select a range of tasks')).toBeVisible();
  await search.fill('w');
  await expect(dialog.getByText('Open waiting options')).toBeVisible();
  await expect(page.getByRole('option', { name: 'Waiting on team' })).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Workspace' }).click();
  await expect(dialog.getByText('Search your workspace')).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(dialog.getByRole('combobox', { name: 'Shortcut module' })).toBeVisible();
  expect(await dialog.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(statuses).toEqual([]);
});

test('W opens waiting without changing status and is ignored when typing', async ({ page }) => {
  const { statuses } = await openInbox(page);
  const wait = page.getByRole('button', { name: 'Mark as waiting' });
  await wait.hover();
  await expect(page.getByRole('tooltip', { name: /Mark as waiting.*W/ })).toBeVisible();
  await leaveTextFields(page);
  await page.keyboard.press('w');
  const customer = page.getByRole('option', { name: 'Waiting on customer' });
  await expect(customer).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(customer).toHaveCount(0);
  await page.locator('[data-support-reply-composer]:visible [contenteditable="true"]').first().click();
  await page.keyboard.type('wz?');
  await expect(page.getByRole('dialog', { name: 'Keyboard shortcuts' })).toHaveCount(0);
  await expect(customer).toHaveCount(0);
  expect(statuses).toEqual([]);
});
