import { test as base, expect, request, type APIRequestContext, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { start } from '../../dev/mock-server.mjs';

export { expect };
export const REAL = process.env.KEEPIT_URL;
export const USER = { name: process.env.KEEPIT_USER ?? 'tester', password: process.env.KEEPIT_PASSWORD ?? 'keepit-test-pass' };
export const PNG = readFileSync(new URL('../../public/icons/icon-192.png', import.meta.url));
const mockup = readFileSync(new URL('../../../mock/keepit-mock.html', import.meta.url), 'utf8');
export const MP4 = Buffer.from(/const VIDEO="data:video\/mp4;base64,([^"]+)"/.exec(mockup)![1], 'base64');
export const unique = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 6);

/** Controls that only the stand-in server has. */
export type Mock = (path: 'reset' | 'seed' | 'config' | 'drop-events' | 'log' | 'demo' | 'item' | 'expire', body?: object) => Promise<any>;

export class Api {
  constructor(readonly http: APIRequestContext) {}

  async call(method: string, path: string, data?: unknown) {
    const res = await this.http.fetch(`/api/v1${path}`, { method, data: data as any });
    expect(res.ok(), `${method} ${path} -> ${res.status()}`).toBeTruthy();
    return res.json().catch(() => null);
  }
  note(title: string, extra: object = {}) {
    return this.call('POST', '/items', { title, text: '', tags: [], ...extra });
  }
  item(id: string) {
    return this.call('GET', `/items/${id}`);
  }
  async change(id: string, fields: object) {
    const { version } = await this.item(id);
    return this.call('PATCH', `/items/${id}`, { version, ...fields });
  }
  async attach(itemId: string, name: string, data: Buffer) {
    const up = await this.call('POST', '/uploads', { itemId, name, size: data.length });
    const res = await this.http.put(`/api/v1/uploads/${up.id}?offset=0`, { data, headers: { 'Content-Type': 'application/octet-stream' } });
    expect(res.ok()).toBeTruthy();
  }
}

interface Fixtures {
  mock: Mock | null;
  api: Api;
  /** Console errors a test expects, for example a failed request it causes on purpose. */
  allow: RegExp[];
  /** Other origins the page may talk to. */
  origins: string[];
}

export const test = base.extend<Fixtures, { server: string }>({
  server: [
    async ({}, use) => {
      if (REAL) return use(REAL.replace(/\/$/, ''));
      const running = await start({ port: 0 });
      await use(running.url);
      await running.close();
    },
    { scope: 'worker' },
  ],
  baseURL: async ({ server }, use) => use(server),
  mock: [
    async ({ server }, use) => {
      if (REAL) return use(null);
      const http = await request.newContext({ baseURL: server });
      const mock: Mock = async (path, body = {}) => (await http.post(`/__test/${path}`, { data: body })).json();
      await mock('reset', { user: USER, stepMs: 80 });
      await use(mock);
      await http.dispose();
    },
    { auto: true },
  ],
  allow: async ({}, use) => use([]),
  origins: async ({}, use) => use([]),
  api: async ({ server, mock }, use) => {
    const http = await request.newContext({ baseURL: server, extraHTTPHeaders: { 'X-KeepIt': '1' } });
    const status = await (await http.get('/api/v1/status')).json();
    const res = await http.post(`/api/v1/${status.setupNeeded ? 'setup' : 'login'}`, { data: USER });
    expect(res.ok(), 'sign in for the test (KEEPIT_USER / KEEPIT_PASSWORD)').toBeTruthy();
    await use(new Api(http));
    await http.dispose();
  },
  // Every test fails on a console error, a script error or a request to another site.
  context: async ({ context, server, allow, origins }, use) => {
    const problems: string[] = [];
    context.on('console', (m) => {
      if (m.type() === 'error') problems.push(`${m.text()} ${m.location().url}`);
    });
    context.on('weberror', (e) => problems.push(String(e.error())));
    context.on('request', (r) => {
      const url = new URL(r.url());
      if (url.protocol.startsWith('http') && url.origin !== new URL(server).origin && !origins.includes(url.origin)) problems.push(`request to ${r.url()}`);
    });
    await use(context);
    expect(problems.filter((p) => !allow.some((a) => a.test(p))), 'console errors').toEqual([]);
  },
});

export async function signIn(page: Page, path = '/') {
  const res = await page.request.post('/api/v1/login', { data: USER, headers: { 'X-KeepIt': '1' } });
  expect(res.ok()).toBeTruthy();
  await page.goto(path);
  if (path === '/') await expect(page.locator('#q')).toBeVisible();
}

export async function paste(page: Page, text: string) {
  await page.evaluate((t) => navigator.clipboard.writeText(t), text);
  await page.locator('#q').focus();
  await page.keyboard.press('ControlOrMeta+V');
}

export const card = (page: Page, text: string) => page.locator('.card', { hasText: text });
export const toast = (page: Page) => page.locator('.toast');
/** Opens a card near its top left corner, where no tag or other button lies. */
export const open = (page: Page, text: string) => card(page, text).locator('.open').click({ position: { x: 20, y: 20 } });
export const settings = (page: Page) => page.getByRole('link', { name: 'Settings' }).click();
/** Chooses an entry of the "More" menu on the item page. */
export async function fromMore(page: Page, name: string) {
  await page.getByRole('button', { name: 'More', exact: true }).click();
  await page.getByRole('menuitem', { name }).click();
}
/** The tags without the type tag, which the real server adds to every note and the stand-in does not. */
export const ownTags = (item: { tags: string[] }) => item.tags.filter((t) => t !== 'note');
