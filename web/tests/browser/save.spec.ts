import { card, expect, MP4, open, paste, REAL, signIn, test, toast, unique } from './fixtures';

const address = (word = 'page') => process.env.KEEPIT_SAVE_URL ?? `https://example.com/${word}-${unique()}`;

test('a pasted link shows as a card before the server answers, then fills in live', async ({ page, mock }) => {
  await signIn(page);
  await mock?.('config', { delays: { 'POST /items': 1200 }, stepMs: 200 });
  const url = address('paste');
  await paste(page, url);
  const shown = url.replace('https://', '');
  await expect(card(page, shown)).toBeVisible({ timeout: 600 });
  await expect(card(page, shown).locator('.steps')).toContainText('Title and text');
  await expect(page.locator('#q')).toHaveValue('');
  if (REAL) return;
  const saved = card(page, 'Sample page saved from example.com');
  await expect(saved.locator('.steps')).toContainText('saving...');
  await expect(saved.locator('.prog')).toBeVisible();
  await expect(toast(page)).toContainText('Saved. It now works offline.', { timeout: 10000 });
  await expect(saved).toContainText('#sample');
  await expect(saved.locator('.dur')).toHaveText('▶ 0:12');
  await expect(page.locator('.card')).toHaveCount(1);
});

test('the live update may arrive before the answer: still one card', async ({ page, mock }) => {
  test.skip(!mock, 'needs the stand-in server');
  await signIn(page);
  await mock!('config', { stepMs: 20 });
  await paste(page, address('race'));
  await expect(toast(page)).toContainText('Saved', { timeout: 10000 });
  await expect(page.locator('.card')).toHaveCount(1);
});

test('Enter saves a typed address; saving it again offers to open it', async ({ page }) => {
  await signIn(page);
  const url = address('typed');
  await page.locator('#q').fill(url);
  await expect(page.getByText('Press Enter to save this link.')).toBeVisible();
  const before = await page.locator('.card').count();
  await page.locator('#q').press('Enter');
  await expect(page.locator('.card[data-id]')).toHaveCount(before + 1);
  await page.locator('#q').fill(url);
  await page.locator('#q').press('Enter');
  await expect(toast(page)).toContainText('You already saved this link');
  await toast(page).getByRole('button', { name: 'Open it' }).click();
  await expect(page.getByText('You already saved this link.', { exact: true }).or(page.locator('.note'))).toBeVisible();
  await expect(page.getByRole('button', { name: 'Fetch again' })).toBeVisible();
});

test('an uploaded video plays from the server', async ({ page, api }) => {
  const title = `Clip ${unique()}`;
  const item = await api.note(title);
  await api.attach(item.id, 'clip.mp4', MP4);
  await signIn(page);
  await open(page, title);
  const video = page.locator('.stage video');
  await expect(video).toHaveAttribute('src', /\/media\//);
  await video.evaluate((v: HTMLVideoElement) => ((v.muted = true), v.play()));
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime)).toBeGreaterThan(0.3);
});

test('a failed part shows the reason and Try again', async ({ page, mock }) => {
  test.skip(!mock, 'needs the stand-in server');
  await signIn(page);
  await paste(page, address('fail'));
  const failed = card(page, 'Sample page saved from');
  await expect(failed.locator('.alert')).toHaveText('The video could not be downloaded.', { timeout: 10000 });
  await expect(toast(page)).toContainText('Only partly saved.');
  await open(page, 'Sample page saved from');
  await expect(page.locator('.alert')).toContainText('The video could not be downloaded.');
  await page.locator('.alert').getByRole('button', { name: 'Try again' }).click();
  await expect(page.locator('.stage video')).toBeVisible({ timeout: 10000 });
  await expect(page.locator('.alert')).toHaveCount(0);
});

test('a site that blocks servers explains the Save to KeepIt button', async ({ page, mock }) => {
  test.skip(!mock, 'needs the stand-in server');
  await signIn(page);
  await paste(page, address('blocked'));
  const blocked = card(page, 'blocked-');
  await expect(blocked.locator('.alert')).toContainText('blocks servers', { timeout: 10000 });
  await open(page, 'blocked-');
  await expect(page.locator('.alert', { hasText: 'bookmark' })).toContainText('click your Save to KeepIt bookmark');
});

test('a link that could not be sent stays and can be sent again', async ({ page, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/ERR_|Failed to load/);
  await signIn(page);
  await mock!('config', { fail: [{ match: 'POST /items', status: 0, times: 1000 }] });
  await paste(page, address('offline'));
  const waiting = card(page, 'offline-');
  await expect(waiting).toContainText('Not saved yet. Cannot reach KeepIt.');
  await mock!('config', { fail: [] });
  // It is still there after the page is opened again, and is sent then.
  await page.reload();
  await expect(card(page, 'Sample page saved from')).toBeVisible({ timeout: 10000 });
  await expect(page.locator('.card')).toHaveCount(1);
});

test('a refused link can be removed', async ({ page, mock, allow }) => {
  test.skip(!mock, 'needs the stand-in server');
  allow.push(/400/);
  await signIn(page);
  await paste(page, address('refuse'));
  await expect(page.locator('.card')).toContainText('This address cannot be saved.');
  await page.getByRole('button', { name: 'Remove', exact: true }).click();
  await expect(page.locator('.card')).toHaveCount(0);
});

test('cards stay where they are when one changes, and the place is kept on Back', async ({ page, api, mock }) => {
  test.skip(!mock, 'needs the stand-in server');
  await mock!('seed', { count: 40, prefix: 'Still' });
  await signIn(page);
  await expect(page.locator('.card')).toHaveCount(40);
  const places = () => page.locator('.card').evaluateAll((all) => all.map((c) => `${c.getAttribute('data-id')}:${[...c.closest('.columns')!.children].indexOf(c.parentElement!)}`));
  const before = await places();
  const id = (await page.locator('.column').nth(1).locator('.card').first().getAttribute('data-id'))!;
  await api.change(id, { title: 'Changed, and now much longer than it was before, over several lines of the card' });
  await expect(card(page, 'Changed, and now')).toBeVisible();
  expect(await places()).toEqual(before);
  await page.evaluate(() => window.scrollTo(0, 300));
  await page.locator('.card .open').nth(14).click({ position: { x: 20, y: 20 } });
  await expect(page.getByRole('button', { name: 'Back' })).toBeVisible();
  const y = await page.evaluate(() => window.scrollY);
  expect(y).toBe(0);
  await page.getByRole('button', { name: 'Back' }).click();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(100);
  expect(await places()).toEqual(before);
});

test('thousands of items load as you scroll', async ({ page, mock }) => {
  test.skip(!mock, 'needs the stand-in server');
  test.setTimeout(90000);
  await mock!('seed', { count: 2000, prefix: 'Many' });
  await signIn(page);
  await expect(page.locator('.card')).toHaveCount(60);
  for (let loaded = 60; loaded < 2000; ) {
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await expect.poll(() => page.locator('.card').count(), { intervals: [20, 50, 100] }).toBeGreaterThan(loaded);
    loaded = await page.locator('.card').count();
  }
  await expect(page.locator('.card')).toHaveCount(2000);
  // One change in a long list is shown quickly.
  const frames = await page.evaluate(async () => {
    const start = performance.now();
    for (let i = 0; i < 20; i++) {
      window.scrollBy(0, -400);
      await new Promise((r) => requestAnimationFrame(r));
    }
    return (performance.now() - start) / 20;
  });
  expect(frames).toBeLessThan(100);
});
