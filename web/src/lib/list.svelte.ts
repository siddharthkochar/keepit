// The grid: filters, search, paging, saving links and live changes.
import { ApiError, get, post } from './api';
import { readSnapshot, writeSnapshot } from './cache';
import { readJson, writeJson } from './store';
import { toasts } from './toast.svelte';
import { shortUrl, siteOf } from './url';
import type { Card, Item, Job, Kind, Page, TagCount } from './types';

export type KindFilter = 'all' | Kind;
const LIMIT = 60;

export function busy(item: Item): boolean {
  return item.jobs.some((j) => j.state === 'waiting' || j.state === 'running');
}

const toCard = (item: Item, key = item.id): Card => ({ ...item, text: item.text.slice(0, 300), key });

export class List {
  kind = $state<KindFilter>('all');
  tag = $state('');
  q = $state('');
  cards = $state.raw<Card[]>([]);
  tags = $state.raw<TagCount[]>([]);
  total = $state(0);
  loading = $state(false);
  error = $state('');
  loaded = $state(false);
  /** The search the shown cards belong to. */
  shownQ = $state('');
  /** Rises when the columns must be worked out again. */
  generation = $state(0);
  next: string | null = null;
  userId = '';
  /** Where the grid was scrolled when an item was opened. */
  scroll = 0;

  #abort: AbortController | null = null;
  #searchTimer: ReturnType<typeof setTimeout> | undefined;
  #tagTimer: ReturnType<typeof setTimeout> | undefined;
  #pendingCount = 0;
  #rearrange = false;
  #watch = new Set<string>(); // saved in this visit and still downloading
  onOpen: (id: string) => void = () => {};

  /** With `onlyPrivate` it holds the private items, and nothing of it is kept in the browser. */
  constructor(readonly onlyPrivate = false) {}

  get #home() {
    return this.kind === 'all' && !this.tag && !this.q;
  }

  async start(userId: string) {
    this.reset();
    this.userId = userId;
    const snap = await readSnapshot(userId);
    if (snap && !this.loaded && this.userId === userId) {
      this.cards = snap.items.map((i) => toCard(i));
      this.tags = snap.tags;
      this.total = snap.total;
      this.loaded = true;
    }
    this.#restorePending();
    await Promise.all([this.reload(), this.loadTags()]);
  }

  /** Starts the private list, once it is unlocked. */
  async open(userId: string) {
    this.reset();
    this.userId = userId;
    await Promise.all([this.reload(), this.loadTags()]);
  }

  reset() {
    this.#abort?.abort();
    clearTimeout(this.#searchTimer);
    this.kind = 'all';
    this.tag = '';
    this.q = this.shownQ = '';
    this.cards = [];
    this.tags = [];
    this.total = 0;
    this.next = null;
    this.loaded = this.loading = false;
    this.error = '';
    this.userId = '';
    this.#watch.clear();
    this.generation++;
  }

  #query(cursor: string | null) {
    const p = new URLSearchParams();
    if (this.kind !== 'all') p.set('kind', this.kind);
    if (this.tag) p.set('tag', this.tag);
    if (this.q) p.set('q', this.q);
    if (cursor) p.set('cursor', cursor);
    if (this.onlyPrivate) p.set('private', '1');
    p.set('limit', String(LIMIT));
    return `/items?${p}`;
  }

  /** Loads the current view from the start. With `keep` it loads as many as are shown now. */
  async reload(keep = false) {
    this.#abort?.abort();
    const abort = (this.#abort = new AbortController());
    const wanted = keep ? this.cards.length : 0;
    const q = this.q;
    this.loading = true;
    try {
      let page = await get<Page>(this.#query(null), abort.signal);
      let items = page.items;
      while (page.next && items.length < wanted) {
        page = await get<Page>(this.#query(page.next), abort.signal);
        items = items.concat(page.items);
      }
      if (abort.signal.aborted) return;
      const keyOf = new Map(this.cards.map((c) => [c.id, c.key]));
      const fresh = items.map((i) => toCard(i, keyOf.get(i.id) ?? i.id));
      const waiting = this.cards.filter((c) => c.pending && !fresh.some((f) => f.url === c.pending!.url));
      this.cards = [...waiting, ...fresh];
      // The answer to a new search or filter is laid out from the start, so the best match comes first.
      if (this.#rearrange) this.generation++;
      this.#rearrange = false;
      this.next = page.next;
      this.total = page.total;
      this.shownQ = q;
      this.error = '';
      this.loaded = true;
      this.#remember();
    } catch (e) {
      if (abort.signal.aborted) return;
      this.error = (e as Error).message;
    } finally {
      if (this.#abort === abort) this.loading = false;
    }
  }

  async more() {
    if (!this.next || this.loading || this.error) return;
    const abort = (this.#abort = new AbortController());
    this.loading = true;
    try {
      const page = await get<Page>(this.#query(this.next), abort.signal);
      if (abort.signal.aborted) return;
      const have = new Set(this.cards.map((c) => c.id));
      this.cards = this.cards.concat(page.items.filter((i) => !have.has(i.id)).map((i) => toCard(i)));
      this.next = page.next;
      this.total = page.total;
    } catch (e) {
      if (!abort.signal.aborted) this.error = (e as Error).message;
    } finally {
      if (this.#abort === abort) this.loading = false;
    }
  }

  setFilter(kind: KindFilter, tag: string) {
    if (kind === this.kind && tag === this.tag) return;
    this.kind = kind;
    this.tag = tag;
    this.#changeView();
    // Show what is already here at once; the server's answer replaces it.
    this.cards = this.cards.filter((c) => c.pending || this.#matches(c));
    this.next = null;
    void this.reload();
  }

  search(q: string) {
    if (q === this.q) return;
    this.q = q;
    clearTimeout(this.#searchTimer);
    this.#abort?.abort();
    this.next = null;
    this.loading = true;
    this.#searchTimer = setTimeout(
      () => {
        this.#changeView();
        void this.reload();
      },
      q ? 180 : 0,
    );
  }

  showAll() {
    clearTimeout(this.#searchTimer);
    this.kind = 'all';
    this.tag = '';
    this.q = '';
    this.#changeView();
    void this.reload();
  }

  #changeView() {
    this.generation++;
    this.scroll = 0;
    this.#rearrange = true;
  }

  #matches(item: Item) {
    return !item.trashedAt && !!item.hidden === this.onlyPrivate && (this.kind === 'all' || item.kind === this.kind) && (!this.tag || item.tags.includes(this.tag));
  }

  #remember() {
    if (this.onlyPrivate || !this.#home || this.shownQ || !this.userId) return;
    writeSnapshot(() => ({
      userId: this.userId,
      items: this.cards.filter((c) => !c.pending).slice(0, 120).map(({ key, pending, match, ...item }) => item),
      tags: $state.snapshot(this.tags) as TagCount[],
      total: this.total,
    }));
  }

  async loadTags() {
    const userId = this.userId;
    if (!userId) return;
    try {
      const tags = await get<TagCount[]>(this.onlyPrivate ? '/tags?private=1' : '/tags');
      if (userId !== this.userId) return;
      this.tags = tags;
      this.#remember();
    } catch {
      // keep the last known tags
    }
  }

  tagsChanged() {
    clearTimeout(this.#tagTimer);
    this.#tagTimer = setTimeout(() => void this.loadTags(), 250);
  }

  // ----- live changes -----

  apply(item: Item) {
    if (!this.userId) return;
    const i = this.cards.findIndex((c) => c.id === item.id);
    // A late message must not undo something newer, for example bring back an old delete after Undo.
    if (i >= 0 && item.version < this.cards[i].version) return;
    if (item.trashedAt || !!item.hidden !== this.onlyPrivate) {
      if (i >= 0) this.remove(item.id);
      return;
    }
    if (i >= 0) {
      const old = this.cards[i];
      this.cards = this.cards.with(i, { ...toCard(item, old.key), match: old.match });
    } else {
      const waiting = this.cards.find((c) => c.pending && c.pending.url === item.url);
      if (waiting) this.#adopt(waiting.key, item);
      else this.#insert(item);
    }
    this.#announce(item);
    this.#remember();
  }

  #insert(item: Item) {
    if (this.q || !this.loaded || !this.#matches(item)) return;
    let at = this.cards.findIndex((c) => !c.pending && c.created < item.created);
    if (at < 0) {
      if (this.next) return; // it belongs to a part not loaded yet
      at = this.cards.length;
    }
    this.cards = this.cards.toSpliced(at, 0, toCard(item));
    this.total++;
  }

  remove(id: string) {
    const before = this.cards.length;
    this.cards = this.cards.filter((c) => c.id !== id);
    if (this.cards.length < before) this.total--;
    this.#remember();
  }

  /** Brings back a card after Undo. */
  put(item: Item) {
    if (this.cards.some((c) => c.id === item.id)) return this.apply(item);
    if (!this.userId || !!item.hidden !== this.onlyPrivate) return;
    if (this.q) return void this.reload();
    this.#insert(item);
    this.#remember();
  }

  #announce(item: Item) {
    if (!this.#watch.has(item.id) || busy(item)) return;
    this.#watch.delete(item.id);
    if (item.jobs.some((j) => j.state === 'failed') || item.needsBrowser) toasts.show('Only partly saved.', 'Open it', () => this.onOpen(item.id));
    else toasts.show('Saved. It now works offline.');
  }

  // ----- saving links -----

  /** Shows the card at once, then tells the server. */
  async save(url: string) {
    url = url.trim();
    const already = this.cards.find((c) => c.pending?.url === url);
    if (already) return this.#send(already.key, url);
    if (!this.#home) this.showAll();
    const key = `new-${Date.now().toString(36)}-${++this.#pendingCount}`;
    const job = (part: Job['part']): Job => ({ part, state: 'waiting', message: '', progress: 0 });
    const card: Card = {
      key,
      id: '',
      pending: { url, error: '' },
      version: 0,
      kind: 'article',
      url,
      site: siteOf(url),
      title: shortUrl(url),
      text: '',
      tags: [],
      created: new Date().toISOString(),
      updated: '',
      trashedAt: null,
      complete: false,
      media: [],
      jobs: [job('text'), job('images'), job('video'), job('tags')],
      needsBrowser: false,
    };
    this.cards = [card, ...this.cards];
    this.#storePending(url, true);
    window.scrollTo(0, 0);
    await this.#send(key, url);
  }

  async #send(key: string, url: string) {
    const userId = this.userId;
    this.#setPendingError(key, '');
    try {
      const item = await post<Item>('/items', { url });
      if (userId !== this.userId) return;
      this.#storePending(url, false);
      if (item.existing) {
        this.cards = this.cards.filter((c) => c.key !== key);
        if (item.hidden) {
          toasts.show('You already saved this link. It is private.', 'Open Private', () => (location.hash = '#/private'));
          return;
        }
        this.apply(item);
        toasts.show('You already saved this link', 'Open it', () => this.onOpen('again:' + item.id));
        return;
      }
      this.#watch.add(item.id);
      this.#adopt(key, item);
      this.#announce(this.cards.find((c) => c.id === item.id) ?? item);
      this.#remember();
    } catch (e) {
      if (userId !== this.userId) return;
      // A refusal will not change; a lost connection is retried later.
      if (e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 401) this.#storePending(url, false);
      this.#setPendingError(key, (e as Error).message);
    }
  }

  /** Gives the card that was shown at once its real item. There is never more than one card for it. */
  #adopt(key: string, item: Item) {
    const mine = this.cards.find((c) => c.key === key);
    if (!mine) return this.apply(item);
    const known = this.cards.find((c) => c.id === item.id && c.key !== key);
    let newest = item;
    for (const c of [mine, known]) if (c && c.id === item.id && c.version > newest.version) newest = c;
    this.cards = this.cards.filter((c) => c.key === key || c.id !== item.id).map((c) => (c.key === key ? toCard(newest, key) : c));
    if (mine.pending && !known) this.total++;
    this.tagsChanged();
  }

  #setPendingError(key: string, error: string) {
    this.cards = this.cards.map((c) => (c.key === key && c.pending ? { ...c, pending: { ...c.pending, error } } : c));
  }

  retryPending(key: string) {
    const card = this.cards.find((c) => c.key === key);
    if (card?.pending) void this.#send(key, card.pending.url);
  }

  dropPending(key: string) {
    const card = this.cards.find((c) => c.key === key);
    if (card?.pending) this.#storePending(card.pending.url, false);
    this.cards = this.cards.filter((c) => c.key !== key);
  }

  /** Sends links again that could not be sent before. */
  resend() {
    for (const c of this.cards) if (c.pending?.error) this.retryPending(c.key);
  }

  #storePending(url: string, add: boolean) {
    const name = `keepit.pending.${this.userId}`;
    const rest = (readJson<string[]>(name) ?? []).filter((u) => u !== url);
    if (add) rest.push(url);
    writeJson(name, rest.length ? rest : null);
  }

  #restorePending() {
    for (const url of readJson<string[]>(`keepit.pending.${this.userId}`) ?? []) void this.save(url);
  }
}

export const list = new List();
export const privateList = new List(true);

/** Puts a changed item where it belongs, and takes it out of the other list. */
export function place(item: Item) {
  list.apply(item);
  privateList.apply(item);
}
