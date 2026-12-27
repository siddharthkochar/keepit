import { createServer, type Server } from 'node:http';
import { bookmarklet } from '../../src/lib/bookmarklet';
import { card, expect, signIn, test, unique } from './fixtures';

// Another site, on its own origin. /strict cuts the link to windows it opens (Cross-Origin-Opener-Policy).
let site: Server;
let other = '';
let link = '';

test.beforeAll(async () => {
  site = createServer((req, res) => {
    const headers: Record<string, string> = { 'Content-Type': 'text/html; charset=utf-8' };
    if (req.url!.startsWith('/strict')) headers['Cross-Origin-Opener-Policy'] = 'same-origin';
    res.writeHead(200, headers);
    const name = req.url!.split('?')[1] ?? '';
    res.end(
      `<!doctype html><link rel="icon" href="data:,"><title>Article ${name}</title><p>Words only the reader can see.</p><a id="bm" href="${link.replace(/&/g, '&amp;').replace(/"/g, '&quot;')}">Save to KeepIt</a>`,
    );
  });
  await new Promise<void>((done) => site.listen(0, '127.0.0.1', done));
  // Another host name, so it is a different origin and a different site.
  other = `http://localhost:${(site.address() as { port: number }).port}`;
});
test.afterAll(() => new Promise<unknown>((done) => site.close(done)));

test.beforeEach(async ({ api, server, origins }) => {
  link = bookmarklet(server, (await api.call('GET', '/me')).saveKey);
  origins.push(other);
});

test('the bookmark saves the page as the user sees it and closes its window', async ({ page, context }) => {
  await signIn(page);
  const name = unique();
  const reader = await context.newPage();
  await reader.goto(`${other}/page?${name}`);
  const opened = context.waitForEvent('page');
  await reader.locator('#bm').click();
  const clip = await opened;
  await expect(clip.getByRole('status')).toContainText('Saved.');
  await clip.waitForEvent('close');
  await expect(card(page, `Article ${name}`)).toBeVisible();
});

test('a site that cuts the link to the window: the address alone can still be saved', async ({ page, context }) => {
  await signIn(page);
  const name = unique();
  const reader = await context.newPage();
  await reader.goto(`${other}/strict?${name}`);
  const opened = context.waitForEvent('page');
  await reader.locator('#bm').click();
  const clip = await opened;
  await expect(clip.getByRole('status')).toHaveText('This site does not let KeepIt read the page.');
  await expect(clip.locator('#more')).toContainText(`${other}/strict?${name}`);
  await clip.getByRole('button', { name: 'Save just the link' }).click();
  await expect(clip.getByRole('status')).toContainText('Saved.');
  await expect.poll(() => page.locator('.card[data-id]', { hasText: name }).count()).toBeGreaterThan(0);
});

test('a blocked pop-up is explained', async ({ context }) => {
  const reader = await context.newPage();
  await reader.goto(`${other}/page?blocked`);
  await reader.evaluate(() => (window.open = () => null));
  const dialog = reader.waitForEvent('dialog');
  void reader.locator('#bm').click();
  const shown = await dialog;
  expect(shown.message()).toContain('Allow pop-ups');
  await shown.accept();
});

test('a replaced key makes the old button stop working', async ({ page, context, api, allow }) => {
  allow.push(/401/);
  await signIn(page);
  await api.call('POST', '/me/savekey');
  const reader = await context.newPage();
  await reader.goto(`${other}/page?old`);
  const opened = context.waitForEvent('page');
  await reader.locator('#bm').click();
  const clip = await opened;
  await expect(clip.getByRole('status')).toHaveText('Not saved.');
  await expect(clip.locator('#more')).toContainText('Add the button again from KeepIt Settings.');
});

test('the clip window opened by hand explains itself', async ({ page }) => {
  await page.goto('/clip');
  await expect(page.getByRole('status')).toHaveText('Open this window with your Save to KeepIt bookmark.');
});

test('Settings has the button to drag, instructions and Replace key', async ({ page, server }) => {
  await signIn(page);
  await page.getByRole('button', { name: 'Settings' }).click();
  await page.locator('.row', { hasText: 'Save to KeepIt button' }).getByRole('button', { name: 'Show' }).click();
  const button = page.getByRole('link', { name: 'Save to KeepIt' });
  const before = (await button.getAttribute('href'))!;
  expect(before).toMatch(/^javascript:/);
  expect(decodeURIComponent(before)).toContain(server);
  await button.click();
  await expect(page.locator('.toast')).toContainText('Drag this button to your bookmarks bar.');
  page.once('dialog', (d) => d.accept());
  await page.getByRole('button', { name: 'Replace key' }).click();
  await expect.poll(() => button.getAttribute('href')).not.toBe(before);
});
