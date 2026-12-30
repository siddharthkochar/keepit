import { card, expect, fromMore, open, settings, signIn, test, toast, unique, USER } from './fixtures';
import type { Page } from '@playwright/test';

const PIN = '2468';

async function fromCard(page: Page, text: string, name: string) {
  await card(page, text).hover();
  await card(page, text).getByRole('button', { name: /^More for/ }).click();
  await page.getByRole('menuitem', { name }).click();
}

/** On a real server the PIN may be there from an earlier test. */
async function withPin(api: any) {
  const { pinSet } = await api.call('GET', '/private');
  if (!pinSet) await api.call('POST', '/private/pin', { pin: PIN });
}

async function openPrivate(page: Page, pin = PIN) {
  await settings(page);
  await page.getByRole('link', { name: 'Open', exact: true }).first().click();
  await page.getByLabel('PIN').fill(pin);
  await page.getByRole('button', { name: 'Open', exact: true }).click();
}

test('the first private item asks for a PIN, and stays hidden until it is typed', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'needs a server without a PIN');
  allow.push(/400/);
  await api.note('Secret plan');
  await api.note('Shopping');
  await signIn(page);
  await fromCard(page, 'Secret plan', 'Make private');
  await expect(toast(page)).toContainText('Choose a PIN first');
  await page.getByLabel('New PIN (4 to 12 digits)').fill(PIN);
  await page.getByLabel('New PIN again').fill('1111');
  await page.getByRole('button', { name: 'Save PIN' }).click();
  await expect(page.getByRole('alert')).toContainText('not the same');
  await page.getByLabel('New PIN again').fill(PIN);
  await page.getByRole('button', { name: 'Save PIN' }).click();
  await expect(page.getByLabel('PIN', { exact: true })).toBeVisible();

  await page.goto('/#/');
  await fromCard(page, 'Secret plan', 'Make private');
  await expect(card(page, 'Secret plan')).toHaveCount(0);
  await page.locator('#q').fill('Secret');
  await expect(page.getByText('Nothing found')).toBeVisible();
  await page.locator('#q').fill('');
  await expect(card(page, 'Shopping')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Private' })).toHaveCount(0);

  await openPrivate(page, '9999');
  await expect(page.getByRole('alert')).toContainText('wrong');
  await page.getByLabel('PIN').fill(PIN);
  await page.getByRole('button', { name: 'Open', exact: true }).click();
  await expect(card(page, 'Secret plan')).toBeVisible();
  await expect(card(page, 'Shopping')).toHaveCount(0);

  // An open private item closes when it is locked.
  await open(page, 'Secret plan');
  await expect(page.locator('#title')).toHaveValue('Secret plan');
  await page.getByRole('button', { name: 'Back' }).click();
  await page.getByRole('button', { name: 'Lock' }).click();
  await expect(card(page, 'Shopping')).toBeVisible();
  await expect(card(page, 'Secret plan')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Private' })).toHaveCount(0);
});

test('a private tag hides its items, also later ones, until it is made visible', async ({ page, api }) => {
  await withPin(api);
  const tag = `t${unique()}`;
  const [one, later] = [`One ${tag}`, `Later ${tag}`];
  await api.note(one, { tags: [tag] });
  await signIn(page);
  await expect(card(page, one)).toBeVisible();
  await page.goto('/#/tags');
  await page.getByRole('button', { name: `Change #${tag}` }).click();
  await page.getByRole('menuitem', { name: 'Make private' }).click();
  await expect(toast(page)).toContainText('now private');
  await expect(page.getByRole('button', { name: `Change #${tag}` })).toHaveCount(0);
  const made = await api.note(later, { tags: [] });
  await page.goto('/#/');
  await expect(card(page, later)).toBeVisible();
  await expect(card(page, one)).toHaveCount(0);
  // A live change from elsewhere takes it off the screen.
  await api.change(made.id, { tags: [tag] });
  await expect(card(page, later)).toHaveCount(0);

  await openPrivate(page);
  await expect(card(page, one)).toBeVisible();
  await expect(card(page, later)).toBeVisible();
  await fromCard(page, one, 'Make visible');
  await expect(toast(page)).toContainText(`Still private because of #${tag}`);
  page.once('dialog', (d) => d.accept());
  await page.getByRole('group', { name: 'Private tags' }).getByRole('button', { name: `#${tag}` }).click();
  await page.getByRole('menuitem', { name: 'Make tag visible' }).click();
  await expect(card(page, one)).toHaveCount(0);
  await page.goto('/#/');
  await expect(card(page, one)).toBeVisible();
  await expect(card(page, later)).toBeVisible();
});

test('several items at once, and from the item page', async ({ page, api }) => {
  await withPin(api);
  const u = unique();
  for (const n of ['A', 'B', 'C']) await api.note(`${n} ${u}`);
  await signIn(page);
  await page.getByRole('button', { name: 'Select' }).click();
  await open(page, `A ${u}`);
  await open(page, `B ${u}`);
  await page.getByRole('button', { name: 'Make private' }).click();
  await expect(card(page, `A ${u}`)).toHaveCount(0);
  await expect(card(page, `B ${u}`)).toHaveCount(0);
  await open(page, `C ${u}`);
  await fromMore(page, 'Make private');
  await expect(page.locator('#title')).toHaveCount(0);
  await expect(card(page, `C ${u}`)).toHaveCount(0);
  await openPrivate(page);
  for (const n of ['A', 'B', 'C']) await expect(card(page, `${n} ${u}`)).toBeVisible();
  await fromCard(page, `A ${u}`, 'Make visible');
  await expect(card(page, `A ${u}`)).toHaveCount(0);
  await page.goto('/#/');
  await expect(card(page, `A ${u}`)).toBeVisible();
  await expect(card(page, `B ${u}`)).toHaveCount(0);
});

test('it closes by itself after 15 minutes without use', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'the real server keeps its own time');
  allow.push(/403/);
  await withPin(api);
  const u = unique();
  const made = await api.note(`Idle ${u}`);
  await page.clock.install();
  await signIn(page);
  await fromCard(page, `Idle ${u}`, 'Make private');
  await openPrivate(page);
  await open(page, `Idle ${u}`);
  await expect(page.locator('#title')).toHaveValue(`Idle ${u}`);
  // Another device would lock it here; the stand-in never does by itself.
  await page.request.post('/api/v1/private/lock', { headers: { 'X-KeepIt': '1' } });
  await expect(page.locator('#title')).toHaveCount(0);
  await openPrivate(page);
  await expect(card(page, `Idle ${u}`)).toBeVisible();
  await page.route('**/api/v1/private', (r) => r.abort());
  allow.push(/ERR_FAILED/);
  await page.clock.runFor(17 * 60_000);
  await expect(card(page, `Idle ${u}`)).toHaveCount(0);
  await page.goto(`/#/item/${made.id}`);
  await page.reload();
});
