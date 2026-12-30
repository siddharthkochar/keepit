// What is open on top of the pages: the shared menu, the Add and tag dialogs, and the chosen cards.
import { SvelteSet } from 'svelte/reactivity';
import type { IconName } from '../components/Icon.svelte';

export interface Entry {
  label: string;
  icon: IconName;
  run?: () => void;
  href?: string;
  download?: string;
  /** Opens in a new tab. */
  external?: boolean;
  danger?: boolean;
  disabled?: boolean;
}

export interface OpenMenu {
  anchor: HTMLElement;
  label: string;
  /** A function, so that an entry can change while the menu is open. */
  entries: () => Entry[];
  onclose?: () => void;
}

class Menu {
  current = $state.raw<OpenMenu | null>(null);

  show(menu: OpenMenu) {
    this.current = menu;
  }

  close() {
    const closing = this.current;
    this.current = null;
    closing?.onclose?.();
  }
}

class AddBox {
  open = $state(false);
  /** Kept when the dialog is closed, for the rest of this visit. */
  text = $state('');

  reset() {
    this.open = false;
    this.text = '';
  }
}

/** Editing the tags of one item, or adding tags to the chosen ones. */
class TagBox {
  target = $state.raw<{ id: string } | 'chosen' | null>(null);
}

/** "Share with...": one item, or a tag. */
class ShareBox {
  target = $state.raw<{ id: string; title: string } | { tag: string } | null>(null);
}

class Selection {
  on = $state(false);
  ids = new SvelteSet<string>();

  start(id?: string) {
    this.on = true;
    if (id) this.ids.add(id);
  }

  toggle(id: string) {
    if (!this.ids.delete(id)) this.ids.add(id);
  }

  /** Keeps only these chosen. Does nothing if choosing has ended meanwhile. */
  keep(ids: string[]) {
    if (!this.on) return;
    this.ids.clear();
    for (const id of ids) this.ids.add(id);
  }

  stop() {
    this.on = false;
    this.ids.clear();
  }
}

export const menu = new Menu();
export const addBox = new AddBox();
export const tagBox = new TagBox();
export const shareBox = new ShareBox();
export const selection = new Selection();
