import { card, expect, REAL, signIn, test, toast, unique, USER } from './fixtures';

test('first visit: make the first account, sign out, sign in', async ({ page, mock, allow }) => {
  test.skip(!!REAL, 'needs a server without accounts');
  allow.push(/401|400/);
  await mock!('reset', {});
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Welcome to KeepIt' })).toBeVisible();
  await page.getByLabel('Name').fill(USER.name);
  await page.getByLabel('Password').fill('short');
  await page.getByRole('button', { name: 'Make account' }).click();
  await expect(page.getByRole('alert')).toContainText('at least 8');
  await page.getByLabel('Password').fill(USER.password);
  await page.getByRole('button', { name: 'Make account' }).click();
  await expect(page.getByText('Nothing saved yet.')).toBeVisible();

  await page.getByRole('button', { name: 'Settings' }).click();
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page.getByRole('heading', { name: 'Sign in to KeepIt' })).toBeVisible();
  await page.getByLabel('Name').fill(USER.name);
  await page.getByLabel('Password').fill('wrong-password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('alert')).toContainText('not right');
  await page.getByLabel('Password').fill(USER.password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('button', { name: /All tags/ })).toBeVisible();
});

test('an invited person gets an empty account of their own', async ({ page, api, browser, baseURL }) => {
  const title = `Only mine ${unique()}`;
  await api.note(title);
  await signIn(page);
  await page.getByRole('button', { name: 'Settings' }).click();
  await page.locator('.row', { hasText: 'People' }).getByRole('button', { name: 'Manage' }).click();
  await page.getByRole('button', { name: 'Invite someone' }).click();
  const link = (await page.locator('#settings .secret').textContent())!.trim();
  expect(link).toContain('/#/invite/');

  const other = await browser.newContext({ baseURL });
  const guest = await other.newPage();
  await guest.goto(link);
  await expect(guest.getByRole('heading', { name: 'You are invited to KeepIt' })).toBeVisible();
  await guest.getByLabel('Name').fill(`guest-${unique()}`);
  await guest.getByLabel('Password').fill('guest-password');
  await guest.getByRole('button', { name: 'Make account' }).click();
  await expect(guest.getByRole('button', { name: /All tags/ })).toBeVisible();
  await expect(card(guest, title)).toHaveCount(0);
  await guest.getByRole('button', { name: 'Settings' }).click();
  await expect(guest.getByText('Automatic tags')).toHaveCount(0);
  await other.close();
});

test('a lost sign-in keeps unsaved typing', async ({ page, api, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/401/);
  const item = await api.note('Before');
  await signIn(page);
  await card(page, 'Before').click();
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Before');
  await mock!('expire');
  await page.getByRole('textbox', { name: 'Title' }).fill('Typed after the sign-in ended');
  await expect(page.getByRole('heading', { name: 'Sign in to KeepIt' })).toBeVisible();
  await expect(page.getByText('Please sign in again.')).toBeVisible();
  await page.getByLabel('Name').fill(USER.name);
  await page.getByLabel('Password').fill(USER.password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Typed after the sign-in ended');
  // The mock server forgot every session, so the checking client signs in again.
  await api.call('POST', '/login', USER);
  await expect.poll(async () => (await api.item(item.id)).title).toBe('Typed after the sign-in ended');
});

test('the last list shows at once and is forgotten on sign-out', async ({ page, api, mock }) => {
  test.skip(!mock, 'needs the stand-in server');
  await api.note('Kept in this browser');
  await signIn(page);
  await expect(card(page, 'Kept in this browser')).toBeVisible();
  const stored = () =>
    page.evaluate(
      () =>
        new Promise<number>((done) => {
          const open = indexedDB.open('keepit', 1);
          open.onupgradeneeded = () => open.result.createObjectStore('kv');
          open.onsuccess = () => {
            const get = open.result.transaction('kv').objectStore('kv').count();
            get.onsuccess = () => {
              open.result.close();
              done(get.result);
            };
          };
        }),
    );
  await expect.poll(stored).toBe(1);
  await mock!('config', { delays: { 'GET /items': 4000, 'GET /status': 4000 } });
  await page.reload();
  await expect(card(page, 'Kept in this browser')).toBeVisible({ timeout: 2000 });
  await mock!('config', { delays: {} });
  await page.reload();
  await page.getByRole('button', { name: 'Settings' }).click();
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page.getByRole('heading', { name: 'Sign in to KeepIt' })).toBeVisible();
  await expect.poll(stored).toBe(0);
  await expect(toast(page)).toBeHidden();
});
