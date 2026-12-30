// One open item: its unsaved typing, and one queue for everything that changes it.
import { ApiError, del, get, patch, post } from './api';
import { afterSave, applyOrder, applyTags, evaluate, FIELDS, type Draft, type Field, type TagChange } from './merge';
import { keys, readJson, writeJson } from './store';
import { toasts } from './toast.svelte';
import type { Item, Media } from './types';

export type SaveState = 'idle' | 'saving' | 'saved' | 'failed';

export interface EditorApi {
  get(id: string): Promise<Item>;
  patch(id: string, body: object): Promise<Item>;
  delete(path: string): Promise<unknown>;
  post(path: string, body?: object): Promise<unknown>;
}

export const httpEditorApi: EditorApi = {
  get: (id) => get(`/items/${encodeURIComponent(id)}`),
  patch: (id, body) => patch(`/items/${encodeURIComponent(id)}`, body),
  delete: (path) => del(path),
  post: (path, body) => post(path, body),
};

const SAVE_DELAY = 600;

export class Editor {
  item = $state.raw<Item | null>(null);
  draft = $state.raw<Draft>({});
  conflicts = $state.raw<Field[]>([]);
  status = $state<SaveState>('idle');
  error = $state('');
  loadError = $state('');
  gone = $state(false);
  focused = $state<Field | null>(null);
  local = $state('');
  hidden = $state.raw<string[]>([]);
  pendingTags = $state.raw<TagChange[]>([]);
  order = $state.raw<string[] | null>(null);

  /** The server value that what is on screen started from. */
  #seen: Record<Field, string> = { title: '', text: '' };
  #queue: Promise<unknown> = Promise.resolve();
  #writing = 0;
  #timer: ReturnType<typeof setTimeout> | undefined;
  #failures = 0;
  #key: string;

  constructor(
    readonly id: string,
    userId: string,
    private api: EditorApi = httpEditorApi,
    private changed: (item: Item) => void = () => {},
    private delay = SAVE_DELAY,
  ) {
    this.#key = `keepit.draft.${userId}.${id}`;
    this.draft = readJson<Draft>(this.#key) ?? {};
  }

  get dirty() {
    return FIELDS.some((f) => this.draft[f]);
  }

  value(field: Field): string {
    if (this.focused === field) return this.local;
    return this.draft[field]?.value ?? this.item?.[field] ?? '';
  }

  get tags(): string[] {
    return this.pendingTags.reduce(applyTags, this.item?.tags ?? []);
  }

  get media(): Media[] {
    const all = (this.item?.media ?? []).filter((m) => !this.hidden.includes(m.id));
    if (!this.order) return all;
    const byId = new Map(all.map((m) => [m.id, m]));
    return applyOrder([...byId.keys()], this.order).map((id) => byId.get(id)!);
  }

  async load() {
    this.loadError = '';
    try {
      this.take(await this.api.get(this.id));
      this.gone = false;
      if (this.dirty) await this.save();
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        this.gone = true;
        this.draft = {};
        this.#persist();
      } else this.loadError = (e as Error).message;
    }
  }

  /** Accepts a newer copy from the server (an answer or a live update). Typed text is never touched. */
  take(item: Item) {
    if (this.item && item.version < this.item.version) return;
    this.item = item;
    for (const f of FIELDS) if (this.focused !== f && !this.draft[f]) this.#seen[f] = item[f];
    this.changed(item);
  }

  receive(item: Item) {
    this.take(item);
    // While a save is on its way its own echo must not look like somebody else's change.
    if (!this.#writing && this.dirty && this.item) this.conflicts = evaluate(this.draft, this.item).conflicts;
  }

  focus(field: Field) {
    this.local = this.value(field);
    this.#seen[field] = this.draft[field]?.base ?? this.item?.[field] ?? '';
    this.focused = field;
  }

  blur(field: Field) {
    if (this.focused !== field) return;
    this.focused = null;
    if (!this.draft[field] && this.item) this.#seen[field] = this.item[field];
    if (this.draft[field]) void this.save();
  }

  type(field: Field, value: string) {
    if (!this.item) return;
    if (this.focused === field) this.local = value;
    const base = this.draft[field]?.base ?? this.#seen[field];
    this.draft = { ...this.draft, [field]: { base, value } };
    this.#persist();
    if (!this.conflicts.includes(field)) this.status = 'saving';
    this.#schedule(this.delay);
  }

  #schedule(ms: number) {
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => void this.save(), ms);
  }

  #persist() {
    writeJson(this.#key, this.dirty ? this.draft : null);
  }

  #enqueue<T>(work: () => Promise<T>): Promise<T> {
    const next = this.#queue.then(async () => {
      this.#writing++;
      try {
        return await work();
      } finally {
        this.#writing--;
      }
    });
    this.#queue = next.catch(() => {});
    return next;
  }

  /** Sends a change. If somebody else changed the item first, it is worked out again on the new copy. */
  async #write(body: (item: Item) => object | null): Promise<Item | null> {
    for (let tries = 0; ; tries++) {
      const change = this.item && body(this.item);
      if (!change) return null;
      try {
        const saved = await this.api.patch(this.id, { version: this.item!.version, ...change });
        this.take(saved);
        return saved;
      } catch (e) {
        const current = e instanceof ApiError && e.status === 409 ? (e.data?.current ?? e.data?.error?.current) : null;
        if (!current || tries >= 5) throw e;
        this.take(current);
      }
    }
  }

  save(): Promise<void> {
    clearTimeout(this.#timer);
    return this.#enqueue(async () => {
      for (;;) {
        if (!this.item) return;
        let sent: Partial<Record<Field, string>> = {};
        let saved: Item | null;
        try {
          saved = await this.#write((item) => {
            const e = evaluate(this.draft, item);
            this.draft = e.draft;
            this.conflicts = e.conflicts;
            this.#persist();
            sent = e.save;
            return Object.keys(e.save).length ? e.save : null;
          });
        } catch (e) {
          this.status = 'failed';
          this.error = (e as Error).message;
          const status = e instanceof ApiError ? e.status : 0;
          if (status === 0 || status >= 500) this.#schedule(Math.min(30000, 2000 * 2 ** this.#failures++));
          return;
        }
        if (!saved) {
          if (this.conflicts.length) {
            this.status = 'failed';
            this.error = 'Changed somewhere else.';
          } else if (this.status !== 'idle') this.status = 'saved';
          return;
        }
        this.#failures = 0;
        this.error = '';
        this.draft = afterSave(this.draft, sent, saved);
        for (const f of FIELDS) if (sent[f] !== undefined) this.#seen[f] = saved[f];
        this.#persist();
        if (!this.dirty) {
          this.status = 'saved';
          return;
        }
      }
    });
  }

  keepMine(field: Field) {
    const edit = this.draft[field];
    if (!edit || !this.item) return;
    this.#seen[field] = this.item[field];
    this.draft = { ...this.draft, [field]: { base: this.item[field], value: edit.value } };
    this.conflicts = this.conflicts.filter((f) => f !== field);
    this.#persist();
    this.status = 'saving';
    void this.save();
  }

  useTheirs(field: Field) {
    if (!this.item) return;
    const { [field]: _, ...rest } = this.draft;
    this.draft = rest;
    this.#seen[field] = this.item[field];
    if (this.focused === field) this.local = this.item[field];
    this.conflicts = this.conflicts.filter((f) => f !== field);
    this.#persist();
    this.error = '';
    this.status = 'saved';
    void this.save();
  }

  changeTags(change: TagChange): Promise<void> {
    this.pendingTags = [...this.pendingTags, change];
    this.status = 'saving';
    return this.#enqueue(async () => {
      try {
        await this.#write((item) => ({ tags: applyTags(item.tags, change) }));
        if (!this.dirty) this.status = 'saved';
      } catch (e) {
        this.status = 'failed';
        this.error = (e as Error).message;
        toasts.show('The tag was not saved.', 'Try again', () => void this.changeTags(change));
      } finally {
        this.pendingTags = this.pendingTags.filter((c) => c !== change);
      }
    });
  }

  /** Tags added to many items at once: the caller reports a failure. */
  addTags(names: string[]): Promise<void> {
    return this.#enqueue(async () => {
      await this.#write((item) => {
        const tags = names.reduce((all, add) => applyTags(all, { add }), item.tags);
        return tags === item.tags ? null : { tags };
      });
    });
  }

  reorder(ids: string[]): Promise<void> {
    this.order = ids;
    return this.#enqueue(async () => {
      try {
        await this.#write((item) => ({ mediaOrder: applyOrder(item.media.map((m) => m.id), ids) }));
      } catch (e) {
        toasts.show(`The new order was not saved. ${(e as Error).message}`);
      } finally {
        if (this.order === ids) this.order = null;
      }
    });
  }

  /** Runs a call that does not answer with the item for certain, then reads the item again. */
  async #act(call: () => Promise<unknown>) {
    const answer = (await call()) as Item | null;
    this.take(answer && answer.id === this.id && answer.media ? answer : await this.api.get(this.id));
  }

  removeMedia(mediaId: string): Promise<void> {
    this.hidden = [...this.hidden, mediaId];
    const path = `/items/${encodeURIComponent(this.id)}/media/${encodeURIComponent(mediaId)}`;
    const done = this.#enqueue(async () => {
      try {
        await this.#act(() => this.api.delete(path));
        return true;
      } catch (e) {
        toasts.show(`Not removed. ${(e as Error).message}`);
        return false;
      } finally {
        this.hidden = this.hidden.filter((m) => m !== mediaId);
      }
    });
    toasts.show('Removed', 'Undo', () => {
      this.hidden = this.hidden.filter((m) => m !== mediaId);
      void this.#enqueue(async () => {
        if (!(await done)) return;
        try {
          await this.#act(() => this.api.post(`${path}/restore`));
        } catch (e) {
          toasts.show(`Could not bring it back. ${(e as Error).message}`);
        }
      });
    });
    return done.then(() => {});
  }

  fetchAgain(parts?: string[]): Promise<void> {
    return this.#enqueue(async () => {
      try {
        await this.#act(() => this.api.post(`/items/${encodeURIComponent(this.id)}/fetch`, parts ? { parts } : {}));
      } catch (e) {
        toasts.show((e as Error).message);
      }
    });
  }

  /** Waits for unsaved typing and changes, then runs `work`. */
  after<T>(work: () => Promise<T>): Promise<T> {
    if (this.dirty) void this.save();
    return this.#enqueue(work);
  }
}

const editors = new Map<string, Editor>();

export function editorFor(id: string, userId: string, changed: (item: Item) => void): Editor {
  let e = editors.get(id);
  if (!e) editors.set(id, (e = new Editor(id, userId, httpEditorApi, changed)));
  return e;
}

export const openEditor = (id: string) => editors.get(id);
export const allEditors = () => [...editors.values()];
export const forgetEditor = (id: string) => editors.delete(id);
export const forgetEditors = () => editors.clear();

const prefix = (userId: string) => `keepit.draft.${userId}.`;

export function unsavedIds(userId: string): string[] {
  return keys(prefix(userId)).map((k) => k.slice(prefix(userId).length));
}

export function forgetDrafts(userId: string) {
  for (const k of keys(prefix(userId))) writeJson(k, null);
}
