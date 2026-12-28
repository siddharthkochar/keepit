import { card, expect, ownTags, REAL, signIn, test, toast, unique } from './fixtures';

test('search as you type, with the words marked, and filters', async ({ page, api }) => {
  const word = `zebra${unique()}`;
  await api.note(`About ${word}`);
  await api.note('Shopping', { text: `milk\nfeed the ${word} at noon\neggs` });
  await api.note(`Other ${unique()}`);
  await signIn(page);
  await page.locator('#q').pressSequentially(word.slice(0, 9), { delay: 40 });
  await page.locator('#q').pressSequentially(word.slice(9), { delay: 10 });
  await expect(page.locator('.card')).toHaveCount(2);
  await expect(page.locator('.card').first()).toContainText(`About ${word}`);
  await expect(card(page, 'Shopping').locator('.sn')).toHaveText(`feed the ${word} at noon`);
  await expect(card(page, 'Shopping').locator('mark')).toHaveText(word);
  await page.getByRole('button', { name: 'Videos' }).click();
  await expect(page.getByText(`Nothing found for "${word}".`)).toBeVisible();
  await page.getByRole('button', { name: 'Show everything' }).click();
  await expect(page.locator('#q')).toHaveValue('');
  await expect(card(page, 'Other')).toBeVisible();
  await expect(page.getByRole('button', { name: 'All', exact: true })).toHaveAttribute('aria-pressed', 'true');
});

test('an older, slower search does not replace a newer one', async ({ page, api, mock }) => {
  test.skip(!mock, 'needs the stand-in server');
  await api.note('alpha');
  await api.note('beta');
  await signIn(page);
  await mock!('config', { delays: { 'GET /items': 700 } });
  await page.locator('#q').fill('alpha');
  await page.waitForRequest((r) => r.url().includes('q=alpha'));
  await mock!('config', { delays: {} });
  await page.locator('#q').fill('beta');
  await expect(card(page, 'beta')).toBeVisible();
  // Long enough for the slow answer to have arrived, if it had not been cancelled.
  await page.waitForTimeout(900);
  await expect(page.locator('.card')).toHaveText([/beta/]);
});

test('six most used tags, the chosen one, and All tags with find', async ({ page, api, mock }) => {
  test.skip(!mock, 'counts need an empty account');
  for (let i = 0; i < 9; i++) for (let n = 0; n <= 9 - i; n++) await api.note(`n${i}-${n}`, { tags: [`tag${i}`] });
  await signIn(page);
  const row = page.getByRole('group', { name: 'Filters' });
  await expect(row.getByRole('button', { name: /^#/ })).toHaveText(['#tag0', '#tag1', '#tag2', '#tag3', '#tag4', '#tag5']);
  await page.getByRole('button', { name: 'All tags (9)' }).click();
  const dialog = page.getByRole('dialog', { name: 'All tags' });
  await expect(dialog.getByRole('searchbox')).toBeFocused();
  await expect(dialog.getByRole('button', { name: '#tag8' })).toContainText('2');
  await dialog.getByRole('searchbox').fill('g8');
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page.locator('.card')).toHaveCount(2);
  await expect(row.getByRole('button', { name: /^#/ }).first()).toHaveText('#tag8');
});

test('rename, merge and delete a tag', async ({ page, api }) => {
  const id = unique();
  const [a, b, c] = [`a-${id}`, `b-${id}`, `c-${id}`];
  const one = await api.note(`One ${id}`, { tags: [a] });
  const two = await api.note(`Two ${id}`, { tags: [b] });
  await signIn(page);
  await page.getByRole('button', { name: /All tags/ }).click();
  const dialog = page.getByRole('dialog', { name: 'All tags' });
  await dialog.getByRole('button', { name: 'Change tags' }).click();
  await dialog.getByRole('button', { name: `#${a}` }).click();
  await dialog.getByLabel(`New name for #${a}`).fill(c);
  await dialog.getByRole('button', { name: 'Rename' }).click();
  await expect(dialog.getByRole('button', { name: `#${c}` })).toBeVisible();
  await expect.poll(async () => ownTags(await api.item(one.id))).toEqual([c]);

  await dialog.getByRole('button', { name: `#${c}` }).click();
  await dialog.getByLabel(`New name for #${c}`).fill(b);
  await expect(dialog.getByText(`A tag #${b} already exists.`)).toBeVisible();
  await dialog.getByRole('button', { name: `Merge into #${b}` }).click();
  await expect(toast(page)).toContainText('Tags merged');
  await expect(dialog.getByRole('button', { name: `#${c}` })).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: `#${b}` })).toContainText('2');

  await dialog.getByRole('button', { name: `#${b}` }).click();
  await dialog.getByRole('button', { name: 'Delete tag' }).click();
  await dialog.getByRole('button', { name: 'Yes, delete' }).click();
  await expect(dialog.getByRole('button', { name: `#${b}` })).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect(card(page, `Two ${id}`)).not.toContainText(`#${b}`);
  expect(ownTags(await api.item(two.id))).toEqual([]);
});

test('cards show three tags and how many more', async ({ page, api }) => {
  const title = `Many tags ${unique()}`;
  await api.note(title, { tags: ['q1', 'q2', 'q3', 'q4', 'q5'] });
  await signIn(page);
  await expect(card(page, title).locator('.meta i')).toHaveText(['#q1', '#q2', '#q3', REAL ? '+3' : '+2']);
  await card(page, title).click();
  await expect(page.locator('.tag')).toHaveCount(REAL ? 6 : 5);
});
