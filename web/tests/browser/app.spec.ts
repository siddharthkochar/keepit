import { card, expect, open, REAL, settings, signIn, test, toast, unique } from './fixtures';
import type { Page } from '@playwright/test';

test('can be installed, and keeps only its own files for offline use', async ({ page, context, api, allow }) => {
  const manifest = await (await page.request.get('/manifest.webmanifest')).json();
  expect(manifest.name).toBe('KeepIt');
  expect(manifest.share_target).toMatchObject({ action: '/api/v1/share', method: 'POST', params: { title: 'title', text: 'text', url: 'url' } });
  for (const icon of manifest.icons) expect((await page.request.get(icon.src)).ok(), icon.src).toBeTruthy();

  const title = `Offline ${unique()}`;
  const item = await api.note(title);
  await signIn(page);
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => null));
  await open(page, title);
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(title);
  const kept = () =>
    page.evaluate(async () => {
      const out: string[] = [];
      for (const name of await caches.keys()) for (const r of await (await caches.open(name)).keys()) out.push(new URL(r.url).pathname);
      return out;
    });
  await expect.poll(async () => (await kept()).includes('/')).toBe(true);
  const files = await kept();
  expect(files.filter((f) => !/^\/($|assets\/|icons\/|theme\.js$|manifest\.webmanifest$)/.test(f))).toEqual([]);
  expect(files.join()).not.toContain(item.id);

  // Without the server: the app still opens and shows the last list.
  allow.push(/ERR_|Failed to load|fetch/i);
  await page.getByRole('button', { name: 'Back' }).click();
  await page.waitForTimeout(700);
  await context.setOffline(true);
  await page.reload();
  await expect(card(page, title)).toBeVisible();
  await expect(page.getByText('Cannot reach KeepIt. You see the last saved list.')).toBeVisible();
  await context.setOffline(false);
  await expect(page.getByText('You see the last saved list.')).toHaveCount(0);
});

test('a link shared from the phone opens its item', async ({ page, mock }) => {
  test.skip(!mock, 'a real server checks where the share comes from');
  await signIn(page);
  await page.evaluate(() => {
    const form = Object.assign(document.createElement('form'), { method: 'POST', action: '/api/v1/share' });
    form.append(Object.assign(document.createElement('input'), { name: 'text', value: 'look at https://example.com/shared' }));
    document.body.append(form);
    form.submit();
  });
  await expect(page).toHaveURL(/#\/item\//);
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(/shared|Sample page/);
});

async function fits(page: Page, where: string) {
  const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(over, `${where} is wider than the screen`).toBeLessThanOrEqual(0);
}

test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  test('every screen fits 390 px and buttons are big enough to touch', async ({ page, api }) => {
    const title = `Phone ${unique()} with a long title and https://example.com/a/very/long/address/that/does/not/break/anywhere`;
    await api.note(title, { tags: ['a-very-long-tag-name-that-goes-on-and-on', 'x', 'y', 'z'], text: 'x'.repeat(300) });
    await signIn(page);
    await fits(page, 'grid');
    await expect(page.locator('.column')).toHaveCount(2);
    const bar = page.getByRole('navigation', { name: 'Main' });
    for (const [role, name] of [['button', 'Add'], ['link', 'Settings']] as const) {
      const box = (await bar.getByRole(role, { name }).boundingBox())!;
      expect(Math.min(box.width, box.height), name).toBeGreaterThanOrEqual(44);
    }
    await bar.getByRole('link', { name: 'Tags' }).click();
    await expect(page.locator('#tags li').first()).toBeVisible();
    await fits(page, 'tags');
    await page.getByRole('button', { name: /^Change #/ }).first().click();
    await page.getByRole('menuitem', { name: 'Rename or merge' }).click();
    await fits(page, 'tag editing');
    await bar.getByRole('link', { name: 'Items' }).click();
    await open(page, 'Phone');
    await expect(page.getByRole('textbox', { name: 'Title' })).toBeVisible();
    await fits(page, 'item');
    await page.getByRole('button', { name: 'Back' }).click();
    await settings(page);
    await expect(page.locator('.row', { hasText: 'Automatic tags' })).toBeVisible();
    for (const [row, button] of [['bookmark', 'Show'], ['Apps', 'Manage'], ['Automatic tags', 'Change'], ['People', 'Manage']]) {
      const found = page.locator('.row', { hasText: row === 'bookmark' ? 'Save to KeepIt button' : row });
      if (await found.count()) await found.getByRole('button', { name: button }).click();
    }
    await fits(page, 'settings');
    const overflow = await page.locator('#settings').evaluate((d) => d.scrollWidth - d.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
  });
});

test('dark theme follows the device, and the choice is remembered', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await signIn(page);
  const background = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  await expect.poll(background).toBe('rgb(21, 21, 21)');
  await settings(page);
  await page.getByRole('button', { name: 'Light' }).click();
  await expect.poll(background).toBe('rgb(245, 245, 245)');
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible();
  expect(await background()).toBe('rgb(245, 245, 245)');
  await page.getByRole('button', { name: 'System' }).click();
  await expect.poll(background).toBe('rgb(21, 21, 21)');
});

test('keyboard: search, open a card, go back', async ({ page, api }) => {
  const title = `Keys ${unique()}`;
  await api.note(title);
  await signIn(page);
  await page.locator('body').press('/');
  await expect(page.locator('#q')).toBeFocused();
  await expect(page.locator('#q')).toHaveValue('');
  await card(page, title).locator('.open').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(title);
  await page.getByRole('button', { name: 'Back' }).focus();
  await page.keyboard.press('Escape');
  await expect(card(page, title)).toBeVisible();
});

test('the administrator settings save', async ({ page, api, mock }) => {
  test.skip(!!REAL && !mock, 'changes settings of the server');
  await signIn(page);
  await settings(page);
  await page.locator('.row', { hasText: 'Automatic tags' }).getByRole('button', { name: 'Change' }).click();
  await expect(page.getByText('the text of each new item and one of its pictures are sent')).toBeVisible();
  await page.getByLabel('Service').selectOption({ label: 'Gemini' });
  await page.getByLabel('Model').fill('a-model');
  await page.getByLabel('Key', { exact: true }).fill('secret-key');
  await page.locator('#settings form').getByRole('button', { name: 'Save' }).click();
  await expect(page.locator('.row', { hasText: 'Automatic tags' })).toContainText('On, using Gemini');
  expect((await api.call('GET', '/settings')).tagger).toMatchObject({ provider: 'gemini', model: 'a-model', keySet: true });
  await expect(page.getByLabel('Key', { exact: true })).toHaveValue('');

  await page.locator('.row', { hasText: 'Video quality' }).getByRole('button', { name: 'Change' }).click();
  await page.getByLabel('Highest quality').selectOption('1080');
  await page.locator('#settings form', { has: page.getByLabel('Highest quality') }).getByRole('button', { name: 'Save' }).click();
  await expect(page.locator('.row', { hasText: 'Video quality' })).toContainText('Up to 1080p');

  await page.locator('.row', { hasText: 'Downloaders' }).getByRole('button', { name: 'Show' }).click();
  await expect(page.getByText('yt-dlp')).toBeVisible();
  await page.getByRole('button', { name: 'Update now' }).click();
  await expect(toast(page)).toContainText('Checked for new versions');
  await page.locator('.row', { hasText: 'Rescan' }).getByRole('button', { name: 'Rescan' }).click();
  await expect(toast(page)).toContainText('Rescan done');

  await page.locator('.row', { hasText: 'Apps' }).getByRole('button', { name: 'Manage' }).click();
  await page.getByLabel('Name of the app').fill('My phone');
  await page.getByRole('button', { name: 'Make a key' }).click();
  await expect(page.locator('#settings .secret')).toHaveText(/\w{20,}/);
  await expect(page.locator('#settings li', { hasText: 'My phone' })).toBeVisible();
  page.once('dialog', (d) => d.accept());
  await page.locator('#settings li', { hasText: 'My phone' }).getByRole('button', { name: 'Remove' }).click();
  await expect(page.locator('#settings li', { hasText: 'My phone' })).toHaveCount(0);
});
