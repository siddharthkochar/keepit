// The private screen: whether it is open, and marking items and tags as private.
import { ApiError, del, get, post, request, whenLocked } from './api';
import { allEditors, forgetEditor, openEditor } from './editor.svelte';
import { list, place, privateList } from './list.svelte';
import { toasts } from './toast.svelte';
import { menu, selection, tagBox } from './ui.svelte';
import type { Item } from './types';

interface State {
  pinSet: boolean;
  unlocked: boolean;
  tags: string[];
}

/** The server locks after the same time without use. */
const LIFE = 15 * 60_000;
const CHECK = 60_000;

class Privacy {
  loaded = $state(false);
  pinSet = $state(false);
  unlocked = $state(false);
  tags = $state.raw<string[]>([]);
  #user = '';
  #used = 0;
  #since = 0;
  #timer: ReturnType<typeof setInterval> | undefined;

  constructor() {
    whenLocked(() => this.unlocked && void this.refresh());
    const used = () => {
      // Coming back after a long time is not use: first what is private goes away.
      if (this.unlocked && Date.now() - this.#used > LIFE) this.#expired();
      else this.#used = Date.now();
    };
    for (const name of ['pointerdown', 'keydown', 'wheel', 'touchmove']) addEventListener(name, used, { passive: true, capture: true });
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible' && this.unlocked && Date.now() - this.#used > LIFE) this.#expired();
    });
  }

  start(user: string) {
    this.#user = user;
    void this.refresh();
  }

  reset() {
    this.#user = '';
    this.loaded = this.pinSet = false;
    this.#close();
  }

  async refresh() {
    const user = this.#user;
    if (!user) return;
    try {
      const state = await get<State>('/private');
      if (user === this.#user) this.#take(state);
    } catch {
      // keep what is known; the timer closes it in the end
    }
  }

  #take(state: State) {
    this.loaded = true;
    this.pinSet = state.pinSet;
    this.tags = state.tags;
    if (state.unlocked === this.unlocked) return;
    if (!state.unlocked) return this.#close();
    this.unlocked = true;
    this.#used = this.#since = Date.now();
    clearInterval(this.#timer);
    this.#timer = setInterval(() => void this.#check(), CHECK);
    void privateList.open(this.#user);
  }

  /** Use goes on: tell the server. No use: ask it, because another tab may still be in use. */
  async #check() {
    const playing = [...document.querySelectorAll('video')].some((v) => !v.paused);
    if (playing) this.#used = Date.now();
    if (this.#used <= this.#since) {
      if (Date.now() - this.#used > LIFE) return this.#expired();
      return this.refresh();
    }
    this.#since = Date.now();
    try {
      this.#take(await post<State>('/private/keep'));
    } catch {
      // tried again in a minute
    }
  }

  #expired() {
    this.#close();
    void this.refresh();
  }

  /** Takes everything private off the screen and out of memory. */
  #close() {
    clearInterval(this.#timer);
    const was = this.unlocked;
    this.unlocked = false;
    this.tags = [];
    privateList.reset();
    if (!was) return;
    menu.close();
    tagBox.target = null;
    selection.stop();
    for (const e of allEditors()) {
      if (!e.item?.hidden) continue;
      if (location.hash === `#/item/${encodeURIComponent(e.id)}`) location.hash = '#/';
      forgetEditor(e.id);
    }
  }

  async setPin(pin: string, password: string) {
    this.#take(await post<State>('/private/pin', { pin, password }));
  }

  async unlock(pin: string) {
    this.#take(await post<State>('/private/unlock', { pin }));
  }

  async lock() {
    // Unsaved typing goes first; afterwards the server refuses it.
    await Promise.all(allEditors().filter((e) => e.item?.hidden && e.dirty).map((e) => e.save()));
    try {
      await post('/private/lock');
    } catch (e) {
      toasts.show(`Could not lock. ${(e as Error).message}`);
      return;
    }
    this.#close();
    location.hash = '#/';
  }

  #needsPin() {
    if (this.pinSet) return false;
    location.hash = '#/private';
    toasts.show('Choose a PIN first.');
    return true;
  }

  /** Marks items as private, or shows them again. Answers with the ids that could not be changed. */
  async mark(items: Pick<Item, 'id'>[], on: boolean): Promise<string[]> {
    if (on && this.#needsPin()) return items.map((i) => i.id);
    const failed: string[] = [];
    let kept: Item | null = null;
    let problem = '';
    for (const { id } of items) {
      const path = `/items/${encodeURIComponent(id)}/private`;
      const call = () => request<Item>(on ? 'PUT' : 'DELETE', path);
      try {
        const editor = openEditor(id);
        const item = await (editor?.item ? editor.after(call) : call());
        if (!on && item.hidden) kept = item;
        // While locked the answer holds nothing but the id.
        if (on && !this.unlocked) {
          list.remove(id);
          forgetEditor(id);
        } else {
          openEditor(id)?.receive(item);
          place(item);
        }
      } catch (e) {
        failed.push(id);
        problem = (e as Error).message;
      }
    }
    const done = items.length - failed.length;
    if (failed.length) toasts.show(`${failed.length} of ${items.length} could not be changed. ${problem}`);
    else if (kept) {
      const names = kept.tags.filter((t) => this.tags.includes(t)).map((t) => `#${t}`);
      toasts.show(`Still private because of ${names.join(', ')}. Remove that tag, or make the tag visible.`);
    } else toasts.show(`${done === 1 ? 'Item' : `${done} items`} ${on ? 'moved to Private' : 'visible again'}`);
    return failed;
  }

  async markTag(tag: string, on: boolean) {
    if (on && this.#needsPin()) return;
    if (!on && !confirm(`Show items tagged #${tag} on the main screen again?`)) return;
    try {
      const path = `/private/tags/${encodeURIComponent(tag)}`;
      this.#take(await (on ? request<State>('PUT', path) : del<State>(path)));
      if (on && list.tag === tag) list.setFilter(list.kind, '');
      toasts.show(on ? `Items tagged #${tag} are now private` : `#${tag} is visible again`);
    } catch (e) {
      toasts.show(e instanceof ApiError ? e.message : String(e));
    }
  }
}

export const privacy = new Privacy();
