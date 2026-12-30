import { card, expect, open, ownTags, REAL, signIn, test, toast, unique } from './fixtures';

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
  await expect(page.getByRole('button', { name: 'All items' })).toHaveAttribute('aria-pressed', 'true');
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

test('tags by use in the sidebar, the chosen one, and the Tags page with find', async ({ page, api, mock }) => {
  test.skip(!mock, 'counts need an empty account');
  for (let i = 0; i < 9; i++) for (let n = 0; n <= 9 - i; n++) await api.note(`n${i}-${n}`, { tags: [`tag${i}`] });
  await signIn(page);
  const side = page.getByRole('group', { name: 'Tags' });
  await expect(side.locator('.name')).toHaveText(Array.from({ length: 9 }, (_, i) => `#tag${i}`));
  await page.getByRole('link', { name: 'All tags' }).click();
  const tags = page.locator('#tags');
  await expect(tags.locator('.heading .count')).toHaveText('9');
  await expect(tags.getByRole('searchbox', { name: 'Find a tag' })).toBeFocused();
  await expect(tags.getByRole('button', { name: /^#tag8/ })).toContainText('2');
  await tags.getByRole('searchbox').fill('g8');
  await page.keyboard.press('Enter');
  await expect(tags).toHaveCount(0);
  await expect(page.locator('.card')).toHaveCount(2);
  await expect(side.getByRole('button', { name: /^#tag8/ })).toHaveAttribute('aria-pressed', 'true');
  const all = page.getByRole('button', { name: 'All items' });
  await expect(all).toHaveAttribute('aria-pressed', 'false');
  await all.click();
  await expect(all).toHaveAttribute('aria-pressed', 'true');
  await expect(side.getByRole('button', { name: /^#tag8/ })).toHaveAttribute('aria-pressed', 'false');
  await side.getByRole('button', { name: /^#tag8/ }).click();
});

test('rename, merge and delete a tag', async ({ page, api }) => {
  const id = unique();
  const [a, b, c] = [`a-${id}`, `b-${id}`, `c-${id}`];
  const one = await api.note(`One ${id}`, { tags: [a] });
  const two = await api.note(`Two ${id}`, { tags: [b] });
  await signIn(page);
  await page.getByRole('link', { name: 'All tags' }).click();
  const tags = page.locator('#tags');
  const row = (name: string) => tags.getByRole('button', { name: new RegExp(`^#${name}`) });
  const choose = async (name: string, entry: string) => {
    await tags.getByRole('button', { name: `Change #${name}` }).click();
    await page.getByRole('menuitem', { name: entry }).click();
  };
  await choose(a, 'Rename or merge');
  await tags.getByLabel(`New name for #${a}`).fill(c);
  await tags.getByRole('button', { name: 'Rename', exact: true }).click();
  await expect(row(c)).toBeVisible();
  await expect.poll(async () => ownTags(await api.item(one.id))).toEqual([c]);

  await choose(c, 'Rename or merge');
  await tags.getByLabel(`New name for #${c}`).fill(b);
  await expect(tags.getByText(`A tag #${b} already exists.`)).toBeVisible();
  await tags.getByRole('button', { name: `Merge into #${b}` }).click();
  await expect(toast(page)).toContainText('Tags merged');
  await expect(row(c)).toHaveCount(0);
  await expect(row(b)).toContainText('2');

  page.once('dialog', (d) => d.accept());
  await choose(b, 'Delete');
  await expect(row(b)).toHaveCount(0);
  await page.getByRole('button', { name: 'All items' }).click();
  await expect(card(page, `Two ${id}`)).not.toContainText(`#${b}`);
  expect(ownTags(await api.item(two.id))).toEqual([]);
});

test('cards show three tags and how many more', async ({ page, api }) => {
  const title = `Many tags ${unique()}`;
  await api.note(title, { tags: ['q1', 'q2', 'q3', 'q4', 'q5'] });
  await signIn(page);
  await expect(card(page, title).locator('.ctags > *')).toHaveText(['#q1', '#q2', '#q3', REAL ? '+3' : '+2']);
  await open(page, title);
  await expect(page.locator('.tag')).toHaveCount(REAL ? 6 : 5);
});
