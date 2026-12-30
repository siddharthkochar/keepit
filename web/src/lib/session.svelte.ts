// Who is signed in, and which screen is shown.
import { get, post, whenSignedOut } from './api';
import { clearSnapshot } from './cache';
import { editorFor, forgetDrafts, forgetEditors, openEditor, unsavedIds } from './editor.svelte';
import { list, place, privateList, type KindFilter } from './list.svelte';
import { connect, disconnect, onLive } from './live';
import { sharedView } from './shared.svelte';
import { privacy } from './private.svelte';
import { readJson, writeJson } from './store';
import { toasts } from './toast.svelte';
import { addBox, menu, selection, shareBox, tagBox } from './ui.svelte';
import { uploads } from './uploads.svelte';
import type { Status, User } from './types';

export type Route = { name: 'grid' | 'private' | 'trash' | 'tags' | 'settings' | 'shared' } | { name: 'item' | 'shared-item'; id: string } | { name: 'invite'; code: string };

export function parseRoute(hash: string): Route {
  const [, a, b] = hash.split('/');
  if (a === 'item' && b) return { name: 'item', id: decodeURIComponent(b) };
  if (a === 'shared' && b) return { name: 'shared-item', id: decodeURIComponent(b) };
  if (a === 'private' || a === 'trash' || a === 'tags' || a === 'settings' || a === 'shared') return { name: a };
  if (a === 'invite' && b) return { name: 'invite', code: decodeURIComponent(b) };
  return { name: 'grid' };
}

export function go(path: string) {
  if (location.hash !== path) location.hash = path;
}

export const openItem = (id: string) => go(`#/item/${encodeURIComponent(id)}`);

/** Shows the list with one type and one tag, from the top. */
export function showFilter(kind: KindFilter, tag: string) {
  go('#/');
  list.setFilter(kind, tag);
  window.scrollTo(0, 0);
}

export function showHome() {
  go('#/');
  list.showAll();
  window.scrollTo(0, 0);
}

class Session {
  screen = $state<'wait' | 'setup' | 'login' | 'app'>('wait');
  user = $state.raw<User | null>(null);
  route = $state.raw<Route>({ name: 'grid' });
  notice = $state('');
  /** The item page offers "Fetch again" after saving a link twice. */
  again = $state('');
  offline = $state(false);

  async boot() {
    this.route = parseRoute(location.hash);
    addEventListener('hashchange', () => (this.route = parseRoute(location.hash)));
    addEventListener('online', () => {
      list.resend();
      void this.check();
    });
    whenSignedOut(() => this.#signedOut('Please sign in again.'));
    onLive((e) => {
      if (e.type === 'item') {
        place(e.item);
        openEditor(e.item.id)?.receive(e.item);
      } else if (e.type === 'removed') {
        list.remove(e.id);
        privateList.remove(e.id);
        const editor = openEditor(e.id);
        if (editor) editor.gone = true;
      } else if (e.type === 'tags') {
        list.tagsChanged();
        privateList.tagsChanged();
      } else if (e.type === 'private') {
        void list.reload(true);
        list.tagsChanged();
        if (privacy.unlocked) {
          void privateList.reload(true);
          privateList.tagsChanged();
        }
        void privacy.refresh();
      } else if (e.type === 'reconnected') {
        void list.reload(true);
        list.tagsChanged();
        if (privacy.unlocked) void privateList.reload(true);
        void privacy.refresh();
        list.resend();
        if (this.route.name === 'item') void openEditor(this.route.id)?.load();
      }
    });
    list.onOpen = (id) => {
      this.again = id.startsWith('again:') ? id.slice(6) : '';
      openItem(id.replace('again:', ''));
    };
    // The last known list is shown before the server answers.
    const known = readJson<User>('keepit.user');
    if (known && this.route.name !== 'invite') this.#enter(known);
    await this.check();
  }

  async check() {
    try {
      const status = await get<Status>('/status');
      this.offline = false;
      if (status.user) this.#enter(status.user);
      else if (status.setupNeeded) {
        this.#forget();
        this.screen = 'setup';
      } else this.#signedOut('');
    } catch (e) {
      this.offline = true;
      if (this.screen === 'wait') {
        this.screen = 'login';
        this.notice = (e as Error).message;
      }
    }
  }

  #enter(user: User) {
    const same = this.user?.id === user.id && this.screen === 'app';
    this.user = user;
    writeJson('keepit.user', user);
    if (same) return;
    this.screen = 'app';
    this.notice = '';
    void list.start(user.id).then(() => this.#sendDrafts(user.id));
    privacy.start(user.id);
    connect();
  }

  /** Typing that could not be saved on an earlier visit. */
  #sendDrafts(userId: string) {
    for (const id of unsavedIds(userId)) void editorFor(id, userId, place).load();
  }

  async signedIn(user: User) {
    const previous = readJson<User>('keepit.user');
    if (previous && previous.id !== user.id) await clearSnapshot();
    this.#enter(user);
  }

  #forget() {
    disconnect();
    privacy.reset();
    uploads.reset();
    sharedView.reset();
    shareBox.target = null;
    forgetEditors();
    list.reset();
    addBox.reset();
    tagBox.target = null;
    selection.stop();
    menu.close();
    this.user = null;
    writeJson('keepit.user', null);
    void clearSnapshot();
  }

  #signedOut(notice: string) {
    // Several requests may be refused at the same moment.
    if (this.screen === 'login' && !this.user) return;
    const was = this.screen === 'app';
    this.#forget();
    this.screen = 'login';
    this.notice = was ? notice : '';
  }

  async signOut() {
    const user = this.user;
    if (!user) return;
    if ((unsavedIds(user.id).length || uploads.all.length) && !confirm('Some changes are not saved yet. Sign out and lose them?')) return;
    try {
      await post('/logout');
    } catch (e) {
      toasts.show(`Could not sign out. ${(e as Error).message}`);
      return;
    }
    forgetDrafts(user.id);
    writeJson(`keepit.pending.${user.id}`, null);
    this.#signedOut('');
    go('#/');
  }
}

export const session = new Session();
