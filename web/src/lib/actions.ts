// What the card menu and the select bar do. The server has no call for many items: one request each, two at a time.
import { ApiError, del, get, patch, post } from './api';
import { openEditor } from './editor.svelte';
import { list, place, privateList } from './list.svelte';
import { applyTags } from './merge';
import { toasts } from './toast.svelte';
import { selection } from './ui.svelte';
import type { Card, Item } from './types';

const path = (id: string) => `/items/${encodeURIComponent(id)}`;

/** Runs `work` for all, two at a time, and answers with those that failed. */
export async function inPairs<T>(all: T[], work: (one: T) => Promise<unknown>): Promise<T[]> {
  const failed: T[] = [];
  let next = 0;
  const worker = async () => {
    while (next < all.length) {
      const one = all[next++];
      try {
        await work(one);
      } catch {
        failed.push(one);
      }
    }
  };
  await Promise.all([worker(), worker()]);
  return failed;
}

const many = (n: number) => `${n} ${n === 1 ? 'item' : 'items'}`;

export async function removeCards(cards: Card[]) {
  const gone: Card[] = [];
  const failed = await inPairs(cards, async (c) => {
    // An open editor first sends what is still unsaved.
    const editor = openEditor(c.id);
    await (editor?.item ? editor.after(() => del(path(c.id))) : del(path(c.id)));
    list.remove(c.id);
    privateList.remove(c.id);
    gone.push(c);
  });
  if (failed.length) selection.keep(failed.map((c) => c.id));
  else selection.stop();
  const bad = failed.length ? `${many(failed.length)} could not be deleted. ` : '';
  if (!gone.length) return toasts.show(bad.trim());
  list.tagsChanged();
  toasts.show(bad + (cards.length === 1 ? 'Moved to Trash' : `${many(gone.length)} moved to Trash`), 'Undo', () => void restore(gone));
}

async function restore(cards: Card[]) {
  const failed = await inPairs(cards, async (c) => {
    const item = await post<Item>(`${path(c.id)}/restore`);
    list.put(item);
    privateList.put(item);
    openEditor(c.id)?.receive(item);
  });
  list.tagsChanged();
  if (failed.length) toasts.show(`${many(failed.length)} could not be restored. Look in Trash.`);
}

/** Puts tags on one item on top of the newest copy, never on an older one. */
async function addTags(card: Card, names: string[]) {
  const editor = openEditor(card.id);
  if (editor?.item) return editor.addTags(names);
  let item: Pick<Item, 'version' | 'tags'> = card;
  for (let tries = 0; ; tries++) {
    const tags = names.reduce((all, add) => applyTags(all, { add }), item.tags);
    if (tags === item.tags) return;
    try {
      const saved = await patch<Item>(path(card.id), { version: item.version, tags });
      place(saved);
      openEditor(card.id)?.receive(saved);
      return;
    } catch (e) {
      const current = e instanceof ApiError && e.status === 409 ? (e.data?.current ?? e.data?.error?.current) : null;
      if (!current || tries >= 5) throw e;
      item = current;
    }
  }
}

export async function tagCards(cards: Card[], names: string[]) {
  const failed = await inPairs(cards, (c) => addTags(c, names));
  list.tagsChanged();
  if (failed.length) {
    selection.keep(failed.map((c) => c.id));
    toasts.show(`${many(failed.length)} of ${cards.length} could not be changed.`);
  } else {
    selection.stop();
    toasts.show(`${names.map((n) => `#${n}`).join(', ')} added to ${many(cards.length)}`);
  }
}

export async function fetchAgain(card: Card) {
  try {
    const failed = card.jobs.filter((j) => j.state === 'failed').map((j) => j.part);
    await post(`${path(card.id)}/fetch`, failed.length ? { parts: failed } : {});
    const item = await get<Item>(path(card.id));
    place(item);
    openEditor(card.id)?.receive(item);
  } catch (e) {
    toasts.show((e as Error).message);
  }
}
