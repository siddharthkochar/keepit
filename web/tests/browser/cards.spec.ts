// Adding, and what can be done to cards without opening them.
import { card, expect, open, ownTags, signIn, test, toast, unique } from './fixtures';
import type { Api } from './fixtures';
import type { Page } from '@playwright/test';

const titles = async (api: Api) => (await api.call('GET', '/items?limit=200')).items.map((i: any) => i.title);

async function choose(page: Page, ...names: string[]) {
  await page.getByRole('button', { name: 'Select', exact: true }).click();
  for (const name of names) await open(page, name);
  await expect(page.getByRole('toolbar', { name: 'Chosen items' })).toContainText(`${names.length} selected`);
}

test('the Add dialog creates nothing until Save, and keeps the text when closed', async ({ page, api }) => {
  await signIn(page);
  const before = await titles(api);
  const add = page.getByRole('button', { name: 'Add', exact: true });
  const box = page.getByRole('textbox', { name: 'Paste a link or write a note' });
  await add.click();
  await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
  const title = `Later ${unique()}`;
  await box.fill(`${title}\n\nfirst line\nsecond line`);
  await page.keyboard.press('Escape');
  await expect(box).toHaveCount(0);
  expect(await titles(api)).toEqual(before);
  await page.locator('body').press('n');
  await expect(box).toHaveValue(`${title}\n\nfirst line\nsecond line`);
  expect(await titles(api)).toEqual(before);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(card(page, title)).toBeVisible();
  const made = (await api.call('GET', '/items?limit=200')).items.find((i: any) => i.title === title);
  expect((await api.item(made.id)).text).toBe('first line\nsecond line');
  await add.click();
  await expect(box).toHaveValue('');
});

test('delete from the card menu, then Undo', async ({ page, api }) => {
  const title = `Menu ${unique()}`;
  const item = await api.note(title);
  await signIn(page);
  await card(page, title).hover();
  const more = card(page, title).getByRole('button', { name: `More for ${title}` });
  await more.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu', { name: title });
  await expect(menu.getByRole('menuitem', { name: 'Edit tags' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);
  await expect(more).toBeFocused();
  await more.click();
  await menu.getByRole('menuitem', { name: 'Delete' }).click();
  await expect(card(page, title)).toHaveCount(0);
  await expect.poll(async () => (await api.item(item.id)).trashedAt).not.toBeNull();
  await toast(page).getByRole('button', { name: 'Undo' }).click();
  await expect(card(page, title)).toBeVisible();
  expect((await api.item(item.id)).trashedAt).toBeNull();
});

test('delete several cards at once, and one Undo brings all of them back', async ({ page, api }) => {
  const id = unique();
  const names = [`One ${id}`, `Two ${id}`, `Three ${id}`];
  const items = [];
  for (const name of names) items.push(await api.note(name));
  const kept = `Kept ${id}`;
  await api.note(kept);
  await signIn(page);
  await choose(page, ...names);
  await page.getByRole('toolbar').getByRole('button', { name: 'Delete' }).click();
  await expect(toast(page)).toContainText('3 items moved to Trash');
  for (const name of names) await expect(card(page, name)).toHaveCount(0);
  await expect(card(page, kept)).toBeVisible();
  await toast(page).getByRole('button', { name: 'Undo' }).click();
  for (const name of names) await expect(card(page, name)).toBeVisible();
  for (const item of items) expect((await api.item(item.id)).trashedAt).toBeNull();
});

test('a tag for several cards reaches one that was changed somewhere else', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/409|503|ERR_|Failed to load/);
  const id = unique();
  const names = [`One ${id}`, `Two ${id}`, `Three ${id}`];
  const items = [];
  for (const name of names) items.push(await api.note(name, { tags: ['old'] }));
  await signIn(page);
  for (const name of names) await expect(card(page, name)).toBeVisible();
  // No live updates, so the page does not learn of the change.
  await mock!('config', { fail: [{ match: 'GET /events', status: 503, times: 1000 }] });
  await mock!('drop-events');
  await api.change(items[1].id, { title: `${names[1]} renamed`, tags: ['old', 'elsewhere'] });
  await choose(page, ...names);
  await page.getByRole('toolbar').getByRole('button', { name: 'Add tag' }).click();
  await page.getByRole('combobox', { name: 'Tag to add' }).fill('#Fresh');
  const sent = (await mock!('log')).filter((l: string) => l.startsWith('PATCH /items')).length;
  await page.getByRole('dialog').getByRole('button', { name: 'Add tag' }).click();
  await expect(toast(page)).toContainText('#fresh added to 3 items');
  // One for each item, and one more for the refused one.
  expect((await mock!('log')).filter((l: string) => l.startsWith('PATCH /items')).length - sent).toBe(4);
  expect(ownTags(await api.item(items[0].id))).toEqual(['old', 'fresh']);
  expect(ownTags(await api.item(items[1].id))).toEqual(['old', 'elsewhere', 'fresh']);
  expect((await api.item(items[1].id)).title).toBe(`${names[1]} renamed`);
  expect(ownTags(await api.item(items[2].id))).toEqual(['old', 'fresh']);
});
