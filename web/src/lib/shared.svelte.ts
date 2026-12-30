// Sharing with another person on the same server. What others share is kept only by the screens that show it:
// never in the browser's storage, and gone when the screen is left or the person signs out.
import { post } from './api';
import { openEditor } from './editor.svelte';
import { place } from './list.svelte';
import { toasts } from './toast.svelte';
import type { Card, Item, SharedItem } from './types';

/** The tab and the person chosen on the Shared page, remembered while an item of it is open. */
class View {
  tab = $state<'with' | 'by'>('with');
  from = $state('');

  reset() {
    this.tab = 'with';
    this.from = '';
  }
}

export const sharedView = new View();

export const names = (all: string[]) => (all.length < 2 ? all.join('') : `${all.slice(0, -1).join(', ')} and ${all[all.length - 1]}`);

/** A shared item in the shape the card columns measure. */
export const asCard = (item: SharedItem): Card => ({ ...item, key: item.id, version: 0, trashedAt: null, complete: true, jobs: [], needsBrowser: false });

/** Takes the owner's newer copy of an item everywhere it is shown. */
export function took(item: Item) {
  place(item);
  openEditor(item.id)?.receive(item);
}

/** "Share this with NAME?" Yes or No. */
export async function answer(id: string, tag: string, share: boolean) {
  const call = () => post<Item>(`/items/${encodeURIComponent(id)}/share-answer`, { tag, share });
  try {
    const editor = openEditor(id);
    took(await (editor?.item ? editor.after(call) : call()));
  } catch (e) {
    toasts.show((e as Error).message);
  }
}
