import { expect, test } from '@playwright/test';
import { installSupportAppMocks, WORKSPACE_ID, WORKSPACE_SLUG } from '../fixtures/supportE2E';

for (const [view, width, height] of [['desktop', 1440, 900], ['mobile', 390, 844]] as const) {
  test(`archived inbox forwarding on ${view}`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width, height });
    await installSupportAppMocks(page);
    const at = (hours: number) => new Date(Date.now() - hours * 3600000).toISOString();
    const box = {
      id: 'admin', workspace_id: WORKSPACE_ID, name: 'Admin', handle: 'admin', icon: 'inbox',
      active: true, member_count: 2, assignment_mode: 'manual', triage_eligible: false,
    };
    const forwarding = {
      inbound_address: 'admin@northstar.on.helpin.email', source_address: 'admin@example.com',
    };
    let paused = false;
    const boxes = () => [
      { ...box, id: 'billing', name: 'Billing', handle: 'billing', active: true, routing_prompt: 'Handle incoming questions', triage_eligible: true, member_count: 4 },
      { ...box, id: 'sales', name: 'Sales', handle: 'sales', active: true, routing_prompt: 'Handle incoming questions', triage_eligible: true, member_count: 3 },
      { ...box, archived_forwarding: paused
        ? { ...forwarding, since: at(150), count: 34, last_received_at: at(2) } : undefined },
    ];
    await page.route(url => url.pathname.endsWith('/inbox/mailboxes'), route => route.fulfill({ json: boxes() }));
    await page.route(url => url.pathname.endsWith('/inbox/mailboxes/admin/archive'), route => {
      expect(route.request().method()).toBe('POST');
      paused = true;
      box.active = false;
      return route.fulfill({ json: box });
    });
    await page.route(url => url.pathname.endsWith('/inbox/mailboxes/admin'), route => {
      expect(route.request().postDataJSON()).toEqual({ active: true });
      box.active = true;
      return route.fulfill({ json: box });
    });
    await page.route(url => url.pathname.endsWith('/inbox/email-routes'), route => route.fulfill({ json: [
      ...(!paused ? [{ ...forwarding, id: 'route', mailbox_id: box.id, active: true, forwarding_verified_at: at(240) }] : []),
      ...['billing', 'sales'].map(id => ({
        id, mailbox_id: id, active: true, forwarding_verified_at: at(240), inbound_address: id + '@northstar.on.helpin.email',
      })),
    ] }));
    await page.route(url => /\/inbox\/(email-senders|triage-rules|email-aliases)$/.test(url.pathname),
      route => route.fulfill({ json: [] }));
    const preview = async (name: string) => {
      if (!process.env.ARCHIVE_PREVIEWS) return;
      await page.evaluate(() => document.fonts.ready);
      await page.mouse.move(1, 1);
      await page.screenshot({ path: `${process.env.ARCHIVE_PREVIEWS}/${view}-${name}.png`, animations: 'disabled' });
    };

    await page.goto(`/w/${WORKSPACE_SLUG}/settings/inboxes-routing`);
    const actions = page.getByRole('button', { name: 'Actions for Admin' });
    await expect(actions).toBeVisible({ timeout: 60_000 });
    await actions.click();
    await page.getByRole('menuitem', { name: 'Archive inbox' }).click();
    const dialog = page.getByRole('dialog', { name: 'Archive Admin?' });
    await expect(dialog).toContainText(forwarding.source_address);
    await preview('archive');
    await dialog.getByRole('button', { name: 'How to stop forwarding' }).click();
    await expect(page.getByRole('dialog', { name: 'How to stop forwarding' })).toContainText(forwarding.inbound_address);
    await page.keyboard.press('Escape');
    await expect(dialog).toBeVisible();
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    expect(paused).toBe(false);
    await actions.click();
    await page.getByRole('menuitem', { name: 'Archive inbox' }).click();
    await dialog.getByRole('button', { name: 'Archive inbox' }).click();

    const alert = page.getByRole('region', { name: 'Archived inbox forwarding' });
    await expect(alert).toContainText('Email forwarding is still active for an archived inbox');
    await expect(alert).toContainText('34 emails since');
    await expect(alert).toContainText('Last received');
    await page.reload();
    await expect(alert).toBeVisible({ timeout: 60_000 });
    await expect(actions).toBeAttached();
    await preview('warning');
    if (view === 'desktop') {
      await page.emulateMedia({ colorScheme: 'dark' });
      await expect(page.locator('html')).toHaveClass(/dark/);
      await preview('warning-dark');
      await page.emulateMedia({ colorScheme: 'light' });
    }
    await alert.getByRole('button', { name: 'How to stop forwarding' }).click();
    const guide = page.getByRole('dialog', { name: 'How to stop forwarding' });
    await expect(guide).toContainText('Disable forwarding');
    await preview('guide');
    await guide.getByRole('tab', { name: 'Outlook' }).click();
    await expect(guide).toContainText('Mail → Rules');
    await guide.getByRole('tab', { name: 'Other' }).click();
    await expect(guide).toContainText('original mailbox');
    await page.keyboard.press('Escape');
    await page.getByRole('button', { name: 'Paused in Helpin. How to stop forwarding' }).click();
    await expect(guide).toBeVisible();
    await page.keyboard.press('Escape');
    await alert.getByRole('button', { name: 'Restore inbox' }).click();
    await expect(alert).toHaveCount(0);
    expect(paused).toBe(true);
    expect(box.active).toBe(true);
    await expect(page.getByText('Forwarding paused', { exact: true })).toBeVisible();
    await page.getByRole('link', { name: 'Set up forwarding' }).click();
    await expect(page.getByText('Forwarding paused', { exact: true })).toBeVisible({ timeout: 60_000 });
    await expect(page.getByRole('button', { name: 'Set up forwarding' }).first()).toBeVisible();
  });
}

test('idle archived addresses keep the guide without a warning and unconnected inboxes can be archived', async ({ page }) => {
  await installSupportAppMocks(page);
  const old = new Date(Date.now() - 10 * 86400000).toISOString();
  const box = {
    workspace_id: WORKSPACE_ID, icon: 'inbox', member_count: 2, assignment_mode: 'manual', triage_eligible: false,
  };
  await page.route(url => url.pathname.endsWith('/inbox/mailboxes'), route => route.fulfill({ json: [
    { ...box, id: 'sales', name: 'Sales', handle: 'sales', active: true },
    ...['Admin', 'Billing'].map((name, i) => ({
      ...box, id: name.toLowerCase(), handle: name.toLowerCase(), name, active: false,
      archived_forwarding: {
        inbound_address: name.toLowerCase() + '@northstar.on.helpin.email',
        since: old, count: i, last_received_at: i ? old : undefined,
      },
    })),
  ] }));
  await page.route(url => /\/inbox\/(email-routes|email-senders|triage-rules|email-aliases)$/.test(url.pathname),
    route => route.fulfill({ json: [] }));
  await page.goto(`/w/${WORKSPACE_SLUG}/settings/inboxes-routing`);
  await expect(page.getByText('Paused in Helpin', { exact: true })).toHaveCount(2);
  await expect(page.getByRole('region', { name: 'Archived inbox forwarding' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Actions for Sales' }).click();
  await page.getByRole('menuitem', { name: 'Archive inbox' }).click();
  const dialog = page.getByRole('dialog', { name: 'Archive Sales?' });
  await expect(dialog.getByRole('button', { name: 'Archive inbox' })).toBeEnabled();
  await expect(dialog).not.toContainText('How to stop forwarding');
});
