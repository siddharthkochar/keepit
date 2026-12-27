// The small window the "Save to KeepIt" bookmark opens. Kept tiny: no framework.
import '../app.css';
import { ApiError, request } from '../lib/api';
import { CLIP_LIMIT } from '../lib/bookmarklet';
import { webLink } from '../lib/url';
import type { Item } from '../lib/types';

interface Page {
  key: string;
  url: string;
  title: string;
  html: string;
}

const hash = new URLSearchParams(location.hash.slice(1));
const address = webLink(hash.get('u') ?? '');
const $ = (id: string) => document.getElementById(id)!;

function show(say: string, more = '', buttons: [string, () => void, boolean?][] = []) {
  $('say').textContent = say;
  $('more').textContent = more;
  $('buttons').replaceChildren(
    ...buttons.map(([label, action, main]) => {
      const b = document.createElement('button');
      b.className = main ? 'btn main' : 'btn';
      b.textContent = label;
      b.onclick = action;
      return b;
    }),
  );
}

const close = (): [string, () => void] => ['Close', () => window.close()];

function saved(item: Item) {
  show(item.existing ? 'You already had this link.' : 'Saved.', item.existing ? 'KeepIt adds what was missing.' : item.title, [close()]);
  setTimeout(() => {
    window.close();
    $('more').textContent = 'You can close this window.';
  }, 1800);
}

function failed(e: unknown, again: () => void) {
  const status = e instanceof ApiError ? e.status : 0;
  if (status === 401 || status === 403) show('Not saved.', (e as Error).message + ' Add the button again from KeepIt Settings.', [close()]);
  else show('Not saved.', (e as Error).message, [['Try again', again, true], close()]);
}

/** Saves only the address, using the sign-in of this browser. */
async function saveLink() {
  show('Saving...');
  try {
    saved(await request<Item>('POST', '/items', { body: { url: address } }));
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) {
      show('Sign in to KeepIt first.', 'Open KeepIt, sign in, then try again.', [
        ['Open KeepIt', () => window.open('/', '_blank'), true],
        ['Try again', () => void saveLink()],
      ]);
    } else failed(e, () => void saveLink());
  }
}

function noPage(why: string) {
  if (address) show(why, `You can still save the address: ${address}`, [['Save just the link', () => void saveLink(), true], close()]);
  else show('Open this window with your Save to KeepIt bookmark.', 'You find the bookmark button in KeepIt under Settings.');
}

async function send(page: Page) {
  show('Saving...');
  const body = { key: page.key, url: page.url, title: page.title, html: page.html };
  if (new Blob([JSON.stringify(body)]).size > CLIP_LIMIT) return noPage('This page is too big to save.');
  try {
    let item: Item;
    try {
      item = await request<Item>('POST', '/clip', { body });
    } catch (e) {
      // Servers that keep /clip outside the API.
      if (!(e instanceof ApiError) || (e.status !== 404 && e.status !== 405)) throw e;
      item = await request<Item>('POST', '/clip', { body, base: '' });
    }
    saved(item);
  } catch (e) {
    failed(e, () => void send(page));
  }
}

const opener: Window | null = window.opener;
if (!opener) noPage('This site does not let KeepIt read the page.');
else {
  let got = false;
  addEventListener('message', (e) => {
    if (got || e.source !== opener || e.data?.keepit !== 1) return;
    got = true;
    void send(e.data);
  });
  show('Reading the page...');
  opener.postMessage({ keepit: 'ready' }, '*');
  setTimeout(() => {
    if (!got) noPage('The page did not answer.');
  }, 15000);
}
