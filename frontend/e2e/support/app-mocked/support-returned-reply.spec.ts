import { expect, test } from '@playwright/test';
import {
  buildConversation,
  CONVERSATION_ID,
  installSupportAppMocks,
  SUPPORT_MESSAGES,
  WORKSPACE_SLUG,
} from '../fixtures/supportE2E';

test('a returned reply keeps its CC actions inside the staff disclosure', async ({ page }) => {
  await installSupportAppMocks(page);
  const extra = 'second@example.test';
  const conversation = { ...buildConversation(), email_cc: [extra, 'reviewer@example.test'] };
  const path = '/api/support/inbox/conversations/' + CONVERSATION_ID;
  await page.route(
    (url) => url.pathname === path,
    (route) => route.fulfill({ json: conversation }),
  );
  await page.route(
    (url) => url.pathname === path + '/email-recipients',
    async (route) => {
      expect(route.request().postDataJSON()).toEqual({ remove_cc_email: extra });
      conversation.email_cc = ['reviewer@example.test'];
      await route.fulfill({ json: conversation });
    },
  );
  const reply = {
    ...SUPPORT_MESSAGES[0],
    id: 'authored',
    sender_type: 'user',
    content: 'Original reply',
    email_cc: [...conversation.email_cc],
    returned_emails: [
      {
        received_at: '2026-03-27T18:00:00Z',
        from: 'support@example.test',
        to: 'buyer@example.test',
        recipient: 'forwarding@example.test',
        message_id: '<authored@example.test>',
      },
    ],
  };
  await page.route(
    (url) => url.pathname === path + '/message-pages',
    (route) => route.fulfill({ json: { data: [reply], has_more: false } }),
  );
  await page.goto(`/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}`);
  const summary = page.getByText('This inbox received a copy of this reply.', { exact: true });
  await expect(summary).toBeVisible({ timeout: 60_000 });
  await expect(page.getByText('<authored@example.test>', { exact: true })).toBeHidden();
  await expect(page.locator('[data-support-conversation-scroll]')).not.toContainText(
    'This inbox received a copy',
  );
  await summary.click();
  await page.getByText('Review CC recipients', { exact: true }).click();
  const add = page.getByRole('link', { name: 'Add ' + extra + ' as an inbox alias' });
  await expect(add).toHaveAttribute('href', /tab=aliases.*alias_email=second%40example.test/);
  await page.getByRole('button', { name: 'Remove ' + extra + ' from this conversation’s CC' }).click();
  await expect(add).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Add reviewer@example.test as an inbox alias' })).toHaveCount(
    0,
  );
});

test('inbox aliases overflow, sticky actions, and the shared alias editor', async ({ page }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 900 });
  await installSupportAppMocks(page);
  const emails = ['alpha', 'bravo', 'charlie', 'delta'].map((name) => name + '@example.test');
  const aliases = emails.map((email, index) => ({ id: String(index), mailbox_id: null, email }));
  await page.route(
    (url) => url.pathname.endsWith('/inbox/email-aliases'),
    async (route) => {
      if (route.request().method() === 'POST') {
        const body = route.request().postDataJSON();
        expect(body.mailbox_id).toBeNull();
        const alias = { id: 'new', ...body };
        aliases.push(alias);
        await route.fulfill({ json: alias, status: 201 });
      } else await route.fulfill({ json: aliases });
    },
  );
  await page.route(
    (url) => url.pathname.endsWith('/inbox/email-aliases/new'),
    async (route) => {
      if (route.request().method() === 'PUT') {
        const stored = aliases.find((alias) => alias.id === 'new')!;
        Object.assign(stored, route.request().postDataJSON());
        return route.fulfill({ json: stored });
      }
      expect(route.request().method()).toBe('DELETE');
      aliases.splice(
        aliases.findIndex((alias) => alias.id === 'new'),
        1,
      );
      await route.fulfill({ status: 204 });
    },
  );
  await page.route(
    (url) =>
      [
        '/api/support/inbox/mailboxes',
        '/api/support/inbox/email-routes',
        '/api/support/inbox/email-senders',
        '/api/support/inbox/triage-rules',
      ].includes(url.pathname),
    (route) => route.fulfill({ json: [] }),
  );
  await page.goto(`/w/${WORKSPACE_SLUG}/settings/inboxes-routing`);
  const overflow = page.getByRole('button', { name: 'Show 2 more aliases' });
  await expect(overflow).toBeVisible({ timeout: 60_000 });
  await expect(page.getByText(emails[0], { exact: true })).toBeVisible();
  await expect(page.getByText(emails[1], { exact: true })).toBeVisible();
  await overflow.scrollIntoViewIfNeeded();
  await overflow.hover();
  await expect(page.getByRole('tooltip')).toContainText(emails[2]);
  await expect(page.getByRole('tooltip')).toContainText(emails[3]);
  const actions = page.getByRole('button', { name: 'Actions for Shared inbox' });
  const scroller = overflow.locator('xpath=ancestor::div[contains(@class,"overflow-x-auto")][1]');
  expect(await scroller.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
  await scroller.evaluate((el) => {
    el.scrollLeft = 0;
  });
  const start = await actions.boundingBox();
  await scroller.evaluate((el) => {
    el.scrollLeft = el.scrollWidth;
  });
  expect(Math.abs((await actions.boundingBox())!.x - start!.x)).toBeLessThan(2);
  await page.setViewportSize({ width: 390, height: 844 });
  await overflow.scrollIntoViewIfNeeded();
  await page.keyboard.press('Escape');
  await overflow.click();
  await expect(page.getByRole('tooltip')).toContainText(emails[2]);
  expect(await scroller.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  await page.getByRole('tab', { name: 'Inbox aliases' }).click();
  await page.getByRole('button', { name: 'Add alias', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Email address').fill('other@example.test');
  await dialog.getByRole('button', { name: 'Add alias' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('other@example.test', { exact: true })).toBeVisible();
  const table = page.getByRole('table', { name: 'Inbox aliases' });
  await expect(table.getByRole('columnheader')).toHaveText(['Aliases', 'Inbox', 'Actions']);
  const sheet = page.getByRole('region', { name: 'Inbox aliases', exact: true });
  const aliasHeader = table.getByRole('columnheader', { name: 'Aliases' });
  const actionsHeader = table.getByRole('columnheader', { name: 'Actions' });
  await page.setViewportSize({ width: 320, height: 800 });
  await expect.poll(() => sheet.evaluate(el => el.scrollWidth > el.clientWidth)).toBe(true);
  const nameX = (await aliasHeader.boundingBox())!.x;
  await sheet.evaluate(el => { el.scrollLeft = el.scrollWidth; });
  expect(Math.abs((await aliasHeader.boundingBox())!.x - nameX)).toBeLessThan(1);
  const menuWidth = (await actionsHeader.boundingBox())!.width;
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect.poll(() => sheet.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await expect.poll(async () => Math.abs((await actionsHeader.boundingBox())!.width - menuWidth)).toBeLessThan(1);
  await page.setViewportSize({ width: 390, height: 844 });
  await table.getByRole('button', { name: 'More options for other@example.test' }).click();
  await page.getByRole('menuitem', { name: 'Edit alias' }).click();
  await dialog.getByLabel('Email address').fill('updated@example.test');
  await dialog.getByRole('button', { name: 'Save changes' }).click();
  await table.getByRole('button', { name: 'More options for updated@example.test' }).click();
  await page.getByRole('menuitem', { name: 'Remove alias' }).click();
  await expect(page.getByText('updated@example.test', { exact: true })).toHaveCount(0);
});
