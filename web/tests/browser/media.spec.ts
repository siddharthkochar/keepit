import { card, expect, MP4, PNG, signIn, test, toast, unique } from './fixtures';
import type { Page } from '@playwright/test';

const thumbs = (page: Page) => page.locator('.strip .th');
const names = async (api: { item(id: string): Promise<any> }, id: string) => (await api.item(id)).media.map((m: any) => m.name);

async function openNote(page: Page, api: any, files: [string, Buffer][] = []) {
  const title = `Media ${unique()}`;
  const item = await api.note(title);
  for (const [name, data] of files) await api.attach(item.id, name, data);
  await signIn(page);
  await card(page, title).click();
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(title);
  return { item, title };
}

/** Makes a file inside the page and hands it over by dropping or pasting. */
async function give(page: Page, how: 'drop' | 'paste', name: string) {
  await page.evaluate(
    ([how, name, data]) => {
      const bytes = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
      const transfer = new DataTransfer();
      transfer.items.add(new File([bytes], name, { type: 'image/png' }));
      const target = document.querySelector('.item')!;
      if (how === 'paste') target.dispatchEvent(new ClipboardEvent('paste', { clipboardData: transfer, bubbles: true, cancelable: true }));
      else for (const type of ['dragover', 'drop']) target.dispatchEvent(new DragEvent(type, { dataTransfer: transfer, bubbles: true, cancelable: true }));
    },
    [how, name, PNG.toString('base64')],
  );
}

test('add by button, drop and paste', async ({ page, api }) => {
  const { item } = await openNote(page, api);
  const chooser = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: /Add image, video or file/ }).click();
  await (await chooser).setFiles([
    { name: 'one.png', mimeType: 'image/png', buffer: PNG },
    { name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('plain words') },
  ]);
  await expect(toast(page)).toContainText('2 files added');
  await expect(thumbs(page)).toHaveCount(2);
  await give(page, 'drop', 'dropped.png');
  await expect(thumbs(page)).toHaveCount(3);
  await give(page, 'paste', 'pasted.png');
  await expect(thumbs(page)).toHaveCount(4);
  await expect.poll(async () => (await names(api, item.id)).sort()).toEqual(['dropped.png', 'notes.txt', 'one.png', 'pasted.png']);
  await page.getByRole('button', { name: /Show \d: notes.txt/ }).click();
  await expect(page.locator('.stage')).toContainText('notes.txt');
});

test('an upload goes on after the connection drops', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/ERR_|Failed to load|409/);
  const { item } = await openNote(page, api);
  await mock!('config', { chunkSize: 1000, failUploads: 3 });
  const data = Buffer.from(Array.from({ length: 5500 }, (_, i) => i % 251));
  await page.locator('input[type=file]').setInputFiles({ name: 'big.bin', mimeType: 'application/octet-stream', buffer: data });
  await expect(page.locator('.up progress')).toBeVisible();
  await expect(toast(page)).toContainText('1 file added', { timeout: 15000 });
  const media = (await api.item(item.id)).media[0];
  expect(Buffer.from(await (await api.http.get(media.url)).body()).equals(data)).toBe(true);
});

test('a refused upload says why and can be tried again', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/413/);
  await openNote(page, api);
  await mock!('config', { fail: [{ match: 'POST /uploads', status: 413, times: 1, message: 'This file is bigger than your space allows.' }] });
  await page.locator('input[type=file]').setInputFiles({ name: 'huge.png', mimeType: 'image/png', buffer: PNG });
  const failed = page.locator('.up.bad');
  await expect(failed).toContainText('This file is bigger than your space allows.');
  await failed.getByRole('button', { name: 'Try again' }).click();
  await expect(thumbs(page)).toHaveCount(1);
});

test('remove with Undo, and change the order by keyboard and by dragging', async ({ page, api }) => {
  const { item } = await openNote(page, api, [
    ['a.png', PNG],
    ['b.png', PNG],
    ['c.png', PNG],
  ]);
  await expect(thumbs(page)).toHaveCount(3);
  await page.getByRole('button', { name: 'Remove 2: b.png' }).click();
  await expect(thumbs(page)).toHaveCount(2);
  await expect.poll(() => names(api, item.id)).toEqual(['a.png', 'c.png']);
  await toast(page).getByRole('button', { name: 'Undo' }).click();
  await expect(thumbs(page)).toHaveCount(3);
  await expect.poll(() => names(api, item.id)).toEqual(['a.png', 'b.png', 'c.png']);

  const first = page.getByRole('button', { name: /Show \d: a.png/ });
  await first.focus();
  await page.keyboard.press('Shift+ArrowRight');
  await expect.poll(() => names(api, item.id)).toEqual(['b.png', 'a.png', 'c.png']);
  await expect(first).toBeFocused();

  await page.getByRole('button', { name: /Show \d: c.png/ }).dragTo(page.getByRole('button', { name: /Show \d: b.png/ }));
  await expect.poll(() => names(api, item.id)).toEqual(['c.png', 'b.png', 'a.png']);
  await expect(page.locator('.strip .th img').first()).toBeVisible();
});

test('full screen with next and previous, and download', async ({ page, api }) => {
  await openNote(page, api, [
    ['a.png', PNG],
    ['movie.mp4', MP4],
    ['b.png', PNG],
  ]);
  await page.getByRole('button', { name: 'Open full screen' }).click();
  const view = page.getByRole('dialog', { name: 'Picture, full screen' });
  await expect(view.getByRole('img')).toHaveAttribute('alt', 'a.png');
  await view.getByRole('button', { name: 'Next' }).click();
  await expect(view.getByRole('img')).toHaveAttribute('alt', 'b.png');
  await page.keyboard.press('ArrowRight');
  await expect(view.getByRole('img')).toHaveAttribute('alt', 'a.png');
  await view.getByRole('button', { name: 'Previous' }).click();
  await expect(view.getByRole('img')).toHaveAttribute('alt', 'b.png');
  await page.keyboard.press('Escape');
  await expect(view).toHaveCount(0);
  const download = page.waitForEvent('download');
  await page.getByRole('link', { name: 'Download', exact: true }).click();
  expect((await download).suggestedFilename()).toBe('a.png');
});

test('delete with Undo, then restore from Trash and delete for ever', async ({ page, api }) => {
  const title = `Bin ${unique()}`;
  const item = await api.note(title);
  await signIn(page);
  await card(page, title).click();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(toast(page)).toContainText('Moved to Trash');
  await expect(card(page, title)).toHaveCount(0);
  await toast(page).getByRole('button', { name: 'Undo' }).click();
  await expect(card(page, title)).toBeVisible();

  await card(page, title).click();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(card(page, title)).toHaveCount(0);
  await page.getByRole('button', { name: 'Settings' }).click();
  await page.locator('.row', { hasText: 'Kept for 30 days' }).getByRole('button', { name: 'Open' }).click();
  await expect(page.getByRole('heading', { name: 'Trash' })).toBeVisible();
  await card(page, title).getByRole('button', { name: 'Restore' }).click();
  await expect(card(page, title)).toHaveCount(0);
  expect((await api.item(item.id)).trashedAt).toBeNull();

  await api.call('DELETE', `/items/${item.id}`);
  await expect(card(page, title)).toBeVisible();
  page.once('dialog', (d) => d.accept());
  await card(page, title).getByRole('button', { name: 'Delete for ever' }).click();
  await expect(card(page, title)).toHaveCount(0);
  expect((await api.http.get(`/api/v1/items/${item.id}`)).status()).toBe(404);
});

test('Empty Trash', async ({ page, api, mock }) => {
  test.skip(!mock, 'empties the whole Trash, so only on the stand-in server');
  for (const title of ['Gone one', 'Gone two']) await api.call('DELETE', `/items/${(await api.note(title)).id}`);
  await signIn(page, '/#/trash');
  await expect(page.locator('.card')).toHaveCount(2);
  page.once('dialog', (d) => d.accept());
  await page.getByRole('button', { name: 'Empty Trash' }).click();
  await expect(page.getByText('Trash is empty.')).toBeVisible();
});
