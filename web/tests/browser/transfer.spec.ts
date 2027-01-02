import { expect, settings, signIn, test } from './fixtures';
import type { Page } from '@playwright/test';

const csv = 'url,title,note\nhttps://example.com/one,First import,A remark\nnot-an-address,Bad row,\n';

const group = (page: Page) => page.locator('#import-export');
const choose = (page: Page, name: string, content: string) =>
  page.getByLabel('File to import').setInputFiles({ name, mimeType: 'text/csv', buffer: Buffer.from(content) });

test('a file is imported with progress and counts, and again adds nothing', async ({ page, api, mock }) => {
  test.skip(!mock, 'counts of the stand-in server');
  await signIn(page);
  await settings(page);
  await group(page).getByLabel(/Also download videos/).check();
  await choose(page, 'raindrop.csv', csv);
  await expect(group(page)).toContainText('Importing 0 of 2');
  await expect(group(page)).toContainText('Added 1, already there 0, skipped 0, failed 1.');
  await expect(group(page)).toContainText('Bad row');
  await expect(group(page)).toContainText('Only web addresses');
  expect(await mock!('log')).toContain('POST /import?video=1');
  await choose(page, 'raindrop.csv', csv);
  await expect(group(page)).toContainText('Added 0, already there 1, skipped 0, failed 1.');
  // the result is there after a reload too
  await page.reload();
  await expect(group(page)).toContainText('already there 1');
});

test('an unknown file gives a clear message', async ({ page, api, allow }) => {
  allow.push(/400/);
  await signIn(page);
  await settings(page);
  await choose(page, 'list.csv', 'just words\n');
  await expect(group(page).getByRole('alert')).toHaveText('This is not a Google Keep .zip or a Raindrop .csv file.');
});

test('export downloads a zip and says what happens to private items', async ({ page, api, mock }) => {
  test.skip(!mock, 'needs a server without a PIN');
  await signIn(page);
  await settings(page);
  await expect(group(page)).not.toContainText('Private items');
  const download = page.waitForEvent('download');
  await group(page).getByRole('link', { name: 'Download' }).click();
  expect((await download).suggestedFilename()).toMatch(/^keepit-export-.*\.zip$/);

  await api.call('POST', '/private/pin', { pin: '2468' });
  await page.reload();
  await expect(group(page)).toContainText('Private items are left out.');
});
