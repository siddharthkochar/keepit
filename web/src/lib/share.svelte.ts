// The phone's share sheet. It only exists on https, and a file must be handed over soon after the tap,
// so the file is fetched as soon as Share is on screen.
import { get } from './api';
import { toasts } from './toast.svelte';
import type { Item, Media } from './types';

const MAX_FILE = 50e6;

export class Sharing {
  /** False where this cannot be shared here: offer Download instead. */
  possible = $state(false);
  data = $state.raw<ShareData | null>(null);
  #abort = new AbortController();

  constructor(item: Item, media: Media | undefined, cut = false) {
    if (typeof navigator.share !== 'function' || typeof navigator.canShare !== 'function') return;
    const title = item.title || undefined;
    if (media) {
      if (media.size > MAX_FILE || !navigator.canShare({ files: [new File([''], media.name, { type: media.mime })] })) return;
      this.possible = true;
      void this.#file(media, title);
    } else if (item.url) {
      this.possible = true;
      this.data = { title, url: item.url };
    } else if (cut) {
      // A list holds only the start of a long note.
      this.possible = true;
      void this.#note(item.id);
    } else {
      this.possible = true;
      this.data = { title, text: item.text || item.title || 'Untitled note' };
    }
  }

  async #file(media: Media, title: string | undefined) {
    try {
      const res = await fetch(media.url, { signal: this.#abort.signal, credentials: 'same-origin' });
      if (!res.ok) throw new Error(String(res.status));
      this.data = { title, files: [new File([await res.blob()], media.name, { type: media.mime })] };
    } catch {
      if (!this.#abort.signal.aborted) this.possible = false;
    }
  }

  async #note(id: string) {
    try {
      const item = await get<Item>(`/items/${encodeURIComponent(id)}`, this.#abort.signal);
      this.data = { title: item.title || undefined, text: item.text || item.title };
    } catch {
      if (!this.#abort.signal.aborted) this.possible = false;
    }
  }

  /** Must run straight from the tap. */
  send() {
    if (!this.data) return;
    navigator.share(this.data).catch((e: Error) => {
      if (e.name !== 'AbortError') toasts.show('It could not be shared.');
    });
  }

  stop() {
    this.#abort.abort();
  }
}
