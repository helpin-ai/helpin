import { expect, test } from '@playwright/test';
import { CONVERSATION_ID, installSupportAppMocks, SUPPORT_MESSAGES, WORKSPACE_SLUG } from '../fixtures/supportE2E';

for (const width of [390, 1440]) {
  test(`received email keeps its signature readable and its images inline (${width}px)`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width, height: 760 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await installSupportAppMocks(page);
    const attachments = ['screen.png', 'logo.png'].map(file_name => ({
      id: file_name, file_name, file_type: 'image/png', file_size: 2048, url: `https://storage.test/${file_name}`,
    }));
    await page.route('https://storage.test/**', route => route.fulfill({ path: 'public/icon-192.png' }));
    const html = `<p>See screenshot below.</p>
      <img src="${attachments[0].url}" style="width: 320px; height: 380px">
      <div id="Signature"><table style="margin: 0px; width: 0px"><tr>
        <td style="width: 100px"><img src="${attachments[1].url}" style="width: 96px"></td>
        <td style="width: 240px"><p><b>Alex Example</b></p><p>Customer support</p></td>
      </tr></table></div>
      <div data-helpin-quote="true">Earlier reply</div>`;
    const message = { ...SUPPORT_MESSAGES[0], via_channel: 'email', html_body: html, attachments };
    await page.route(`**/api/support/inbox/conversations/${CONVERSATION_ID}/message-pages?**`, route =>
      route.fulfill({ json: { data: [message], has_more: false } }));
    // The stored log has no browser URLs for inline Content-ID images.
    await page.route(`**/api/support/inbox/messages/${message.id}/email?**`, route => route.fulfill({ json: {
      direction: 'inbound', subject: 'Screenshots', from_email: 'alex@example.com', to_email: 'support@example.com',
      created_at: message.created_at, html_body: html.replace(/ src="[^"]+"/g, ''),
    } }));

    await page.goto(`/w/${WORKSPACE_SLUG}/support/${CONVERSATION_ID}`);
    const row = page.locator(`[data-support-message-id="${message.id}"]:visible`);
    await expect(row).toBeVisible({ timeout: 90_000 });
    const thread = row.locator('iframe').contentFrame();
    await expect(thread.getByText('Earlier reply')).toBeHidden();
    expect(await thread.getByText('Alex Example').evaluate(el => el.getClientRects().length)).toBe(1);

    await row.getByRole('button', { name: 'Received via email' }).click();
    const dialog = page.getByRole('dialog', { name: 'Screenshots' });
    const detail = dialog.locator('iframe').contentFrame();
    await expect(detail.getByText('Earlier reply')).toBeVisible();
    expect(await detail.getByText('Alex Example').evaluate(el => el.getClientRects().length)).toBe(1);
    await expect.poll(() => detail.locator('img').evaluateAll(images =>
      images.filter(image => (image as HTMLImageElement).naturalWidth > 0).map(image => image.getAttribute('src')),
    )).toEqual(attachments.map(file => file.url));
    const body = await dialog.getByTestId('email-body-scroll').boundingBox();
    const gallery = await dialog.getByText('2 attachments').boundingBox();
    expect(body!.y + body!.height).toBeLessThanOrEqual(gallery!.y);
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
  });
}
