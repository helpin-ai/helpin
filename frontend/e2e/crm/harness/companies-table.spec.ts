import { expect, test } from '@playwright/test';

test('Company stays visible through the last field, including below 290 usable pixels', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await page.goto('/e2e/crm/harness/companies-table.html');
  const table = page.getByRole('region', { name: 'Companies table' });
  await expect(table.getByRole('button', { name: 'Example 0', exact: true })).toBeVisible();

  // Reserve space even when the OS uses overlay scrollbars.
  await table.evaluate(node => { node.style.width = '285px'; });
  await table.focus();
  await page.keyboard.press('End');
  await expect.poll(() => table.evaluate(node => {
    const left = node.getBoundingClientRect().left;
    const names = Array.from(node.querySelectorAll<HTMLElement>('[data-column="name"]'));
    const created = node.querySelector<HTMLElement>('.shared-table-header [data-column="createdAt"]')!;
    const last = node.querySelector<HTMLElement>('.shared-table-header [data-column="actions"]')!;
    const first = names[0].getBoundingClientRect();
    return {
      moved: node.scrollLeft > 100,
      pinned: names.length > 2 && names.every(cell => Math.abs(cell.getBoundingClientRect().left - left) < 1),
      aligned: names.every(cell => cell.offsetWidth === names[0].offsetWidth),
      fits: first.width <= node.clientWidth * 0.4 + 1,
      dateVisible: created.getBoundingClientRect().left >= first.right - 1,
      actionsVisible: last.getBoundingClientRect().right <= left + node.clientWidth + 1,
    };
  })).toEqual({ moved: true, pinned: true, aligned: true, fits: true, dateVisible: true, actionsVisible: true });

  const date = table.locator('time').first();
  await expect(date).toBeInViewport();
  expect(await date.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true);
  await table.getByRole('button', { name: 'Example 0', exact: true }).click();
  await expect(page.locator('output')).toHaveText('0');
});
