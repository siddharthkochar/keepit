import { card, expect, open, ownTags, signIn, test, unique } from './fixtures';
import type { Page } from '@playwright/test';

const textView = (page: Page) => page.getByRole('group', { name: /^Text\./ });
const status = (page: Page) => page.locator('.saved').first();
const done = (page: Page) => page.getByRole('button', { name: 'Done' }).click();

async function openNote(page: Page, title: string) {
  await signIn(page);
  await open(page, title);
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(title);
}

test('title and text save by themselves; text is shown formatted and safely', async ({ page, api }) => {
  const title = `Edit ${unique()}`;
  const item = await api.note(title);
  await openNote(page, title);
  // Nothing to say about saving before anything is changed.
  await expect(page.locator('.info')).toContainText('Note');
  await expect(status(page)).toHaveText('');
  await page.getByRole('textbox', { name: 'Title' }).fill(`${title} changed`);
  await page.getByRole('textbox', { name: 'Title' }).press('Enter');
  const box = page.getByRole('textbox', { name: 'Text' });
  await expect(box).toBeFocused();
  const source = '# Heading\n\n- one\n- **two**\n\n<img src=x onerror="window.bad=1">\n\n[good](https://example.com) [bad](javascript:window.bad=2) ![far](https://example.org/a.png)';
  await box.fill(source);
  await expect(status(page)).toHaveText('Saved');
  await expect.poll(async () => (await api.item(item.id)).text).toBe(source);
  await done(page);
  const view = textView(page);
  await expect(view.getByRole('heading', { name: 'Heading' })).toBeVisible();
  await expect(view.locator('li')).toHaveCount(2);
  await expect(view).toContainText('<img src=x onerror="window.bad=1">');
  await expect(view.locator('img, script')).toHaveCount(0);
  await expect(view.getByRole('link')).toHaveText(['good', 'far']);
  expect(await page.evaluate(() => (window as any).bad)).toBeUndefined();
  await page.reload();
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(`${title} changed`);
  // Keyboard: Enter on the shown text starts editing it.
  await textView(page).focus();
  await page.keyboard.press('Enter');
  await expect(box).toHaveValue(source);
});

test('a live update does not replace the field being edited', async ({ page, api }) => {
  const title = `Live ${unique()}`;
  const item = await api.note(title, { text: 'Start' });
  await openNote(page, title);
  await textView(page).click();
  const box = page.getByRole('textbox', { name: 'Text' });
  await box.press('End');
  await box.pressSequentially(' and my words');
  await api.change(item.id, { title: `${title} from the phone`, tags: ['phone'] });
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(`${title} from the phone`);
  await expect(page.locator('.tag', { hasText: '#phone' })).toBeVisible();
  await expect(box).toHaveValue('Start and my words');
  await expect(box).toBeFocused();
  await expect(status(page)).toHaveText('Saved');
  await expect(page.locator('.clash')).toHaveCount(0);
  await expect.poll(async () => (await api.item(item.id)).text).toBe('Start and my words');
});

for (const [choice, result] of [
  ['Keep mine', 'Mine'],
  ['Use the other one', 'Theirs'],
] as const) {
  test(`two changes to the same text: both are shown and "${choice}" works`, async ({ page, api, allow }) => {
    allow.push(/409/);
    const title = `Clash ${unique()}`;
    const item = await api.note(title, { text: 'Start' });
    await openNote(page, title);
    await textView(page).click();
    const box = page.getByRole('textbox', { name: 'Text' });
    await box.fill('Mine');
    await api.change(item.id, { text: 'Theirs' });
    const clash = page.getByRole('group', { name: 'Two versions of the text' });
    await expect(clash).toContainText('Mine');
    await expect(clash).toContainText('Theirs');
    await expect(status(page)).toContainText('Not saved');
    expect((await api.item(item.id)).text).toBe('Theirs');
    await clash.getByRole('button', { name: choice }).click();
    await expect(clash).toHaveCount(0);
    await expect.poll(async () => (await api.item(item.id)).text).toBe(result);
    await done(page);
    await expect(textView(page)).toHaveText(result);
  });
}

test('a refused save (409) with no live update shows both versions', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/409|ERR_|Failed to load/);
  const item = await api.note('Quiet', { text: 'Start' });
  await openNote(page, 'Quiet');
  await mock!('config', { fail: [{ match: 'GET /events', status: 503, times: 1000 }] });
  await mock!('drop-events');
  await api.change(item.id, { title: 'Theirs' });
  await page.getByRole('textbox', { name: 'Title' }).fill('Mine');
  await expect(page.getByRole('group', { name: 'Two versions of the title' })).toContainText('Theirs');
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Mine');
});

test('unsaved text stays through a failed request, leaving the page and reloading', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/500/);
  const item = await api.note('Fragile');
  await openNote(page, 'Fragile');
  await mock!('config', { fail: [{ match: 'PATCH /items', status: 500, times: 1000 }] });
  await page.getByRole('textbox', { name: 'Title' }).fill('Do not lose me');
  await expect(status(page)).toContainText('Not saved. Something went wrong on the server.');
  await page.getByRole('button', { name: 'Back' }).click();
  await open(page, 'Fragile');
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Do not lose me');
  await page.reload();
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Do not lose me');
  await mock!('config', { fail: [] });
  // It is sent again by itself; the button is there for who does not want to wait.
  await page.getByRole('button', { name: 'Try again' }).click({ timeout: 3000 }).catch(() => {});
  await expect(status(page)).toHaveText('Saved', { timeout: 20000 });
  expect((await api.item(item.id)).title).toBe('Do not lose me');
});

test('tags: add with a suggestion, remove, and never lose one added elsewhere', async ({ page, api }) => {
  const word = `t${unique()}`;
  await api.note(`Has ${word}`, { tags: [word] });
  const title = `Tags ${unique()}`;
  const item = await api.note(title);
  await openNote(page, title);
  await expect(page.locator(`datalist option[value="${word}"]`)).toHaveCount(1);
  const input = page.getByLabel('Add tag');
  await input.fill(`#${word.toUpperCase()}`);
  await input.press('Enter');
  await expect(page.locator('.tag', { hasText: word })).toBeVisible();
  await input.fill('second, third');
  await input.press('Enter');
  await expect.poll(async () => ownTags(await api.item(item.id))).toEqual([word, 'second', 'third']);
  await page.getByRole('button', { name: 'Remove tag second' }).click();
  await expect.poll(async () => ownTags(await api.item(item.id))).toEqual([word, 'third']);
});

test('a new note: the cursor is ready, and it is saved and listed', async ({ page, api }) => {
  await signIn(page);
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Paste a link or write a note' })).toBeFocused();
  const title = `Fresh ${unique()}`;
  await page.keyboard.type(title);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(card(page, title)).toBeVisible();
  await open(page, title);
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue(title);
});
