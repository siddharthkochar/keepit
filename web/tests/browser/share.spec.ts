import { card, expect, fromMore, open, PNG, signIn, test, unique, USER, type Api } from './fixtures';
import type { Browser, BrowserContextOptions, Page } from '@playwright/test';

const PIN = '2468';
const GONE = 'This is no longer shared with you.';

/** A second person, made through an invitation, signed in in a window of their own. */
async function another(api: Api, browser: Browser, server: string, options: BrowserContextOptions = {}) {
  const { code } = await api.call('POST', '/invites');
  const name = `p${unique()}`;
  const context = await browser.newContext({ ...options, baseURL: server });
  const headers = { 'X-KeepIt': '1' };
  const made = await context.request.post(`/api/v1/invites/${code}`, { data: { name, password: USER.password }, headers });
  expect(made.ok(), 'the second person').toBeTruthy();
  const signed = await context.request.post('/api/v1/login', { data: { name, password: USER.password }, headers });
  expect(signed.ok()).toBeTruthy();
  const { id } = ((await api.call('GET', '/people')) as { id: string; name: string }[]).find((p) => p.name === name)!;
  const page = await context.newPage();
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  return { id, name, context, page, problems };
}

/** Puts the tag on the item through a merge, so it was not the owner's own choice and the item waits. */
async function waitingNote(api: Api, title: string, tag: string) {
  const from = `from${unique()}`;
  const made = await api.note(title, { tags: [from] });
  await api.call('PATCH', `/tags/${from}`, { name: tag });
  return made as { id: string };
}

async function fromCard(page: Page, text: string, name: string) {
  await card(page, text).hover();
  await card(page, text).getByRole('button', { name: /^More for/ }).click();
  await page.getByRole('menuitem', { name, exact: true }).click();
}

const dialog = (page: Page) => page.getByRole('dialog', { name: 'Share with...' });
const question = (name: string) => `Share this with ${name}?`;
const narrow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth);

test('a shared post can be looked at, and nothing else', async ({ page, api, browser, server }) => {
  const u = unique();
  const made = await api.note(`Trip ${u}`, { text: 'Where we went.', tags: [`mine${u}`] });
  await api.attach(made.id, 'view.png', PNG);
  const them = await another(api, browser, server);
  await signIn(page);
  await fromCard(page, `Trip ${u}`, 'Share with...');
  await dialog(page).getByRole('checkbox', { name: them.name }).check();
  await expect(card(page, `Trip ${u}`).getByRole('img', { name: `Shared with ${them.name}` })).toBeVisible();
  await dialog(page).getByRole('button', { name: 'Done' }).click();

  const other = them.page;
  await other.goto('/#/shared');
  await expect(card(other, `Trip ${u}`)).toContainText(`From ${USER.name}`);
  await card(other, `Trip ${u}`).hover();
  await card(other, `Trip ${u}`).getByRole('button', { name: /^More for/ }).click();
  await expect(other.getByRole('menuitem')).toHaveText(['Download']);
  await other.keyboard.press('Escape');
  await open(other, `Trip ${u}`);
  await expect(other.getByRole('heading', { name: `Trip ${u}` })).toBeVisible();
  await expect(other.getByText(`From ${USER.name}`)).toBeVisible();
  await expect(other.getByText('Where we went.')).toBeVisible();
  await expect(other.locator('textarea')).toHaveCount(0);
  for (const name of ['Edit', 'More', 'Delete']) await expect(other.getByRole('button', { name, exact: true })).toHaveCount(0);
  await expect(other.getByRole('link', { name: 'Download' })).toHaveAttribute('href', /^\/shared\/media\/.+download=1$/);
  await other.getByRole('button', { name: 'Open full screen' }).click();
  await expect(other.getByRole('dialog', { name: 'Picture, full screen' })).toBeVisible();
  await other.keyboard.press('Escape');

  // The other person gets only what is listed, and only through the shared addresses.
  const seen = await (await them.context.request.get(`/api/v1/shared/items/${made.id}`)).json();
  expect(seen.tags).toEqual([]);
  for (const key of ['jobs', 'version', 'ask', 'sharedWith', 'private', 'hidden']) expect(seen).not.toHaveProperty(key);
  expect((await them.context.request.get(seen.media[0].url)).ok()).toBeTruthy();
  for (const path of [`/api/v1/items/${made.id}`, `/media/${made.id}/${seen.media[0].id}`]) {
    expect((await them.context.request.get(path)).status()).toBe(404);
  }
  // Nothing of it is kept in the browser.
  const kept = await other.evaluate(async () => {
    const all: string[] = [];
    for (const name of await caches.keys()) for (const r of await (await caches.open(name)).keys()) all.push(r.url);
    return all;
  });
  expect(kept.filter((url) => url.includes('/shared/'))).toEqual([]);
  await other.goto('/#/');
  await expect(other.getByText('Nothing saved yet')).toBeVisible();
  expect(them.problems).toEqual([]);
  await them.context.close();
});

test('a tag shows what will be shared and what waits, and "Share these too"', async ({ page, api, browser, server }) => {
  const u = unique();
  const tag = `t${u}`;
  await api.note(`Own ${u}`, { tags: [tag] });
  await waitingNote(api, `Waits ${u}`, tag);
  const them = await another(api, browser, server);
  await signIn(page, '/#/tags');
  await page.getByRole('button', { name: `Change #${tag}` }).click();
  await page.getByRole('menuitem', { name: 'Share with...' }).click();
  const box = dialog(page);
  await expect(box.getByRole('heading', { name: '1 post will be shared' })).toBeVisible();
  await expect(box.getByRole('heading', { name: /^1 post waits, because KeepIt added the tag/ })).toBeVisible();
  await expect(box.getByRole('list', { name: 'Shared posts' })).toContainText(`Own ${u}`);
  await expect(box.getByRole('button', { name: 'Share these too' })).toBeDisabled();
  await box.getByRole('checkbox', { name: them.name }).check();
  await expect(box.getByRole('heading', { name: '1 post is shared now' })).toBeVisible();

  await them.page.goto('/#/shared');
  await expect(card(them.page, `Own ${u}`)).toContainText(`#${tag}`);
  await expect(card(them.page, `Waits ${u}`)).toHaveCount(0);

  await expect(box.getByRole('checkbox', { name: `Waits ${u}` })).toBeChecked();
  await box.getByRole('button', { name: 'Share these too' }).click();
  await expect(box.getByRole('heading', { name: '2 posts are shared now' })).toBeVisible();
  await expect(box.getByRole('list', { name: 'Waiting posts' })).toHaveCount(0);
  await expect(card(them.page, `Waits ${u}`)).toBeVisible();
  expect(them.problems).toEqual([]);
  await them.context.close();
});

test('Yes and No on a waiting post', async ({ page, api, browser, server }) => {
  const u = unique();
  const tag = `t${u}`;
  await api.note(`Own ${u}`, { tags: [tag] });
  const yes = await waitingNote(api, `Wanted ${u}`, tag);
  await waitingNote(api, `Kept ${u}`, tag);
  const them = await another(api, browser, server);
  await api.call('PUT', `/tag-shares/${them.id}/${tag}`);
  await signIn(page);
  const asked = (title: string) => card(page, title).getByRole('group', { name: question(them.name) });
  await expect(asked(`Own ${u}`)).toHaveCount(0);
  await asked(`Wanted ${u}`).getByRole('button', { name: 'Yes' }).click();
  await expect(asked(`Wanted ${u}`)).toHaveCount(0);
  await expect(card(page, `Wanted ${u}`).getByRole('img', { name: `Shared with ${them.name}` })).toBeVisible();

  await open(page, `Kept ${u}`);
  const group = page.getByRole('group', { name: question(them.name) });
  await group.getByRole('button', { name: 'No' }).click();
  await expect(group).toHaveCount(0);
  await page.reload();
  await expect(page.locator('#title')).toHaveValue(`Kept ${u}`);
  await expect(group).toHaveCount(0);
  await expect(page.getByText(`Shared with ${them.name}`)).toHaveCount(0);

  await them.page.goto('/#/shared');
  await expect(card(them.page, `Wanted ${u}`)).toBeVisible();
  await expect(card(them.page, `Kept ${u}`)).toHaveCount(0);
  expect((await them.context.request.get(`/api/v1/shared/items/${yes.id}`)).ok()).toBeTruthy();

  await page.goto('/#/tags');
  await page.getByRole('button', { name: `Change #${tag}` }).click();
  await page.getByRole('menuitem', { name: 'Share with...' }).click();
  await expect(dialog(page).getByRole('checkbox', { name: `Kept ${u}` })).not.toBeChecked();
  await expect(dialog(page)).toContainText('you said No');
  await expect(dialog(page).getByRole('button', { name: 'Share these too' })).toBeDisabled();
  expect(them.problems).toEqual([]);
  await them.context.close();
});

test('waiting posts are answered on the "By me" page', async ({ page, api, browser, server }) => {
  const u = unique();
  const tag = `t${u}`;
  await api.note(`Own ${u}`, { tags: [tag] });
  await waitingNote(api, `First ${u}`, tag);
  await waitingNote(api, `Second ${u}`, tag);
  const them = await another(api, browser, server);
  await api.call('PUT', `/tag-shares/${them.id}/${tag}`);
  await signIn(page, '/#/shared');
  await page.getByRole('tab', { name: 'By me' }).click();
  const waiting = page.getByRole('region', { name: /^Waiting for your answer/ });
  await expect(waiting.getByRole('listitem').filter({ hasText: u })).toHaveCount(2);
  page.once('dialog', (d) => d.accept());
  await waiting.getByRole('button', { name: 'Yes to all' }).click();
  await expect(waiting.getByRole('listitem').filter({ hasText: u })).toHaveCount(0);
  await them.page.goto('/#/shared');
  for (const title of ['Own', 'First', 'Second']) await expect(card(them.page, `${title} ${u}`)).toBeVisible();
  expect(them.problems).toEqual([]);
  await them.context.close();
});

test('sharing can be stopped, for a tag and for a post', async ({ page, api, browser, server }) => {
  const u = unique();
  const tag = `t${u}`;
  await api.note(`By tag ${u}`, { tags: [tag] });
  const single = await api.note(`Alone ${u}`);
  const them = await another(api, browser, server);
  await api.call('PUT', `/tag-shares/${them.id}/${tag}`);
  await api.call('PUT', `/items/${single.id}/shares/${them.id}`);
  await them.page.goto('/#/shared');
  await expect(card(them.page, `By tag ${u}`)).toBeVisible();
  await expect(card(them.page, `Alone ${u}`)).toBeVisible();

  await signIn(page, '/#/shared');
  await page.getByRole('tab', { name: 'By me' }).click();
  await page.getByRole('button', { name: `Stop sharing #${tag} with ${them.name}` }).click();
  await expect(page.getByRole('button', { name: `Stop sharing #${tag} with ${them.name}` })).toHaveCount(0);
  await expect(card(them.page, `By tag ${u}`)).toHaveCount(0);
  await expect(card(them.page, `Alone ${u}`)).toBeVisible();
  await page.getByRole('button', { name: `Stop sharing Alone ${u} with ${them.name}` }).click();
  await expect(card(them.page, `Alone ${u}`)).toHaveCount(0);
  await expect(them.page.getByText('Nothing is shared with you.')).toBeVisible();
  expect(them.problems).toEqual([]);
  await them.context.close();
});

test('an open shared post closes when the sharing ends', async ({ api, browser, server }) => {
  const u = unique();
  const made = await api.note(`Open ${u}`, { text: 'Still here.' });
  const them = await another(api, browser, server);
  await api.call('PUT', `/items/${made.id}/shares/${them.id}`);
  const other = them.page;
  await other.goto(`/#/shared/${made.id}`);
  await expect(other.getByText('Still here.')).toBeVisible();
  // A change of the owner arrives while it is open.
  await api.change(made.id, { text: 'Changed text.' });
  await expect(other.getByText('Changed text.')).toBeVisible();
  await api.call('DELETE', `/items/${made.id}/shares/${them.id}`);
  await expect(other.locator('.toast')).toContainText(GONE);
  await expect(other).toHaveURL(/#\/shared$/);
  await expect(other.getByText('Changed text.')).toHaveCount(0);
  // Its old address does the same.
  await other.goto(`/#/shared/${made.id}`);
  await expect(other).toHaveURL(/#\/shared$/);
  expect(them.problems.filter((p) => !p.includes('404'))).toEqual([]);
  await them.context.close();
});

test('private items do not offer sharing', async ({ page, api, browser, server }) => {
  const { pinSet } = await api.call('GET', '/private');
  if (!pinSet) await api.call('POST', '/private/pin', { pin: PIN });
  const u = unique();
  const made = await api.note(`Secret ${u}`);
  const them = await another(api, browser, server);
  await api.call('PUT', `/items/${made.id}/shares/${them.id}`);
  await api.call('PUT', `/items/${made.id}/private`);
  // Making it private ended the sharing, and it cannot be shared again.
  expect((await them.context.request.get(`/api/v1/shared/items/${made.id}`)).status()).toBe(404);
  await api.call('POST', '/private/unlock', { pin: PIN });
  expect((await api.http.put(`/api/v1/items/${made.id}/shares/${them.id}`)).status()).toBe(409);

  await signIn(page, '/#/private');
  await page.getByLabel('PIN').fill(PIN);
  await page.getByRole('button', { name: 'Open', exact: true }).click();
  await card(page, `Secret ${u}`).hover();
  await card(page, `Secret ${u}`).getByRole('button', { name: /^More for/ }).click();
  await expect(page.getByRole('menuitem', { name: 'Make visible' })).toBeVisible();
  await expect(page.getByRole('menuitem', { name: 'Share with...' })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await open(page, `Secret ${u}`);
  await page.getByRole('button', { name: 'More', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: 'Make visible' })).toBeVisible();
  await expect(page.getByRole('menuitem', { name: 'Share with...' })).toHaveCount(0);
  await them.context.close();
});

test('on a phone: share from the item page, Shared is reached from Settings', async ({ page, api, browser, server }) => {
  const phone = { width: 390, height: 844 };
  const u = unique();
  await api.note(`Small ${u}`, { text: 'On a small screen.' });
  const them = await another(api, browser, server, { viewport: phone });
  await page.setViewportSize(phone);
  await signIn(page);
  await open(page, `Small ${u}`);
  await fromMore(page, 'Share with...');
  await dialog(page).getByRole('checkbox', { name: them.name }).focus();
  await page.keyboard.press('Space');
  await expect(dialog(page).getByRole('checkbox', { name: them.name })).toBeChecked();
  await dialog(page).getByRole('button', { name: 'Done' }).click();
  await expect(page.getByText(`Shared with ${them.name}`)).toBeVisible();

  const other = them.page;
  await other.goto('/#/');
  await other.getByRole('link', { name: 'Settings' }).click();
  await other.locator('.row', { hasText: 'With me and by me' }).getByRole('link', { name: 'Open' }).click();
  await expect(card(other, `Small ${u}`)).toBeVisible();
  expect(await narrow(other)).toBeTruthy();
  await other.getByRole('tab', { name: 'With me' }).press('ArrowRight');
  await expect(other.getByRole('tab', { name: 'By me' })).toHaveAttribute('aria-selected', 'true');
  await expect(other.getByText('You share nothing yet')).toBeVisible();
  await other.getByRole('tab', { name: 'By me' }).press('ArrowLeft');
  await open(other, `Small ${u}`);
  await expect(other.getByText('On a small screen.')).toBeVisible();
  await expect(other.getByRole('navigation', { name: 'Main' })).toHaveCount(0);
  expect(await narrow(other)).toBeTruthy();
  await other.getByRole('button', { name: 'Back' }).click();
  await expect(card(other, `Small ${u}`)).toBeVisible();
  expect(them.problems).toEqual([]);
  await them.context.close();
});

test('with no other account, the dialog says so', async ({ page, api, mock }) => {
  test.skip(!mock, 'needs a server with one account');
  await api.note('Only mine');
  await signIn(page);
  await fromCard(page, 'Only mine', 'Share with...');
  await expect(dialog(page)).toContainText('Nobody else has an account');
  await dialog(page).getByRole('link', { name: 'Invite someone in Settings' }).click();
  await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible();
  await expect(dialog(page)).toHaveCount(0);
});
