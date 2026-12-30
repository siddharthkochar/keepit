// Uploads go on while the user moves around the app.
import { get, post, request } from './api';
import { editorFor } from './editor.svelte';
import { list, place } from './list.svelte';
import { readJson, writeJson } from './store';
import { privacy } from './private.svelte';
import { toasts } from './toast.svelte';
import { upload, type UploadApi } from './upload';

const httpUploadApi: UploadApi = {
  start: (itemId, name, size) => post('/uploads', { itemId, name, size }),
  offset: (id) => get(`/uploads/${encodeURIComponent(id)}`),
  put: (id, offset, piece, signal) => request('PUT', `/uploads/${encodeURIComponent(id)}?offset=${offset}`, { raw: piece, signal }),
};

export interface Upload {
  key: number;
  itemId: string;
  file: File;
  sent: number;
  error: string;
  abort: AbortController;
}

class Uploads {
  all = $state.raw<Upload[]>([]);
  #count = 0;
  #running = 0;
  #waiting: (() => void)[] = [];

  forItem(itemId: string) {
    return this.all.filter((u) => u.itemId === itemId);
  }

  add(itemId: string, files: File[]) {
    if (!files.length) return;
    let left = files.length;
    const done = () => {
      if (--left === 0) toasts.show(`${files.length} ${files.length > 1 ? 'files' : 'file'} added`);
    };
    for (const file of files) {
      const u: Upload = { key: ++this.#count, itemId, file, sent: 0, error: '', abort: new AbortController() };
      this.all = [...this.all, u];
      void this.#run(u.key, done);
    }
  }

  #update(key: number, change: Partial<Upload>) {
    this.all = this.all.map((u) => (u.key === key ? { ...u, ...change } : u));
  }

  async #slot() {
    if (this.#running >= 2) await new Promise<void>((r) => this.#waiting.push(r));
    else this.#running++;
  }

  #release() {
    const next = this.#waiting.shift();
    if (next) next();
    else this.#running--;
  }

  async #run(key: number, done: () => void) {
    await this.#slot();
    try {
      const u = this.all.find((x) => x.key === key);
      if (!u) return;
      const { file, itemId } = u;
      const memory = `keepit.upload.${list.userId}.${itemId}.${file.size}.${file.lastModified}.${file.name}`;
      const item = await upload({
        api: httpUploadApi,
        itemId,
        file,
        resumeId: readJson<string>(memory),
        signal: u.abort.signal,
        onStart: (id) => writeJson(memory, id),
        onProgress: (sent) => this.#update(key, { sent }),
      });
      writeJson(memory, null);
      if (item?.hidden && !privacy.unlocked) {
        // Locked meanwhile: the file is saved, but the answer shows nothing.
        this.all = this.all.filter((x) => x.key !== key);
        return;
      }
      const editor = editorFor(itemId, list.userId, (i) => place(i));
      if (item) editor.take(item);
      else await editor.load();
      this.all = this.all.filter((x) => x.key !== key);
      done();
    } catch (e) {
      if (this.all.find((x) => x.key === key)?.abort.signal.aborted === false) this.#update(key, { error: (e as Error).message });
    } finally {
      this.#release();
    }
  }

  retry(key: number) {
    const u = this.all.find((x) => x.key === key);
    if (!u) return;
    this.#update(key, { error: '' });
    void this.#run(key, () => toasts.show('1 file added'));
  }

  cancel(key: number) {
    this.all.find((x) => x.key === key)?.abort.abort();
    this.all = this.all.filter((x) => x.key !== key);
  }

  reset() {
    for (const u of this.all) u.abort.abort();
    this.all = [];
  }
}

export const uploads = new Uploads();
