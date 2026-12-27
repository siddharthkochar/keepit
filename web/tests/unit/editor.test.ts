import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '../../src/lib/api';
import { Editor, type EditorApi } from '../../src/lib/editor.svelte';
import type { Item } from '../../src/lib/types';

const storage = new Map<string, string>();
vi.stubGlobal('localStorage', {
  getItem: (k: string) => storage.get(k) ?? null,
  setItem: (k: string, v: string) => storage.set(k, v),
  removeItem: (k: string) => storage.delete(k),
});
beforeEach(() => storage.clear());

/** A server with one item, following the version rules of the contract. */
function server() {
  let item: Item = { id: 'i1', version: 1, title: 'Old', text: 'Body', tags: ['a'], media: [], jobs: [] } as unknown as Item;
  const patches: any[] = [];
  let failure: ApiError | null = null;
  let gate: Promise<void> | null = null;
  const api: EditorApi = {
    get: async () => structuredClone(item),
    patch: async (_id, body: any) => {
      patches.push(structuredClone(body));
      if (gate) await gate;
      if (failure) throw failure;
      if (body.version !== item.version) throw new ApiError(409, 'stale_version', 'changed', { current: structuredClone(item) });
      const { version: _, mediaOrder: __, ...change } = body;
      item = { ...item, ...change, version: item.version + 1 };
      return structuredClone(item);
    },
    delete: async () => null,
    post: async () => null,
  };
  return {
    api,
    patches,
    get item() {
      return item;
    },
    elsewhere(change: Partial<Item>) {
      item = { ...item, ...change, version: item.version + 1 };
      return structuredClone(item);
    },
    fail(e: ApiError | null) {
      failure = e;
    },
    hold() {
      let go = () => {};
      gate = new Promise((r) => (go = r));
      return () => {
        gate = null;
        go();
      };
    },
  };
}

async function open(s = server()) {
  const editor = new Editor('i1', 'u1', s.api, () => {}, 100000);
  await editor.load();
  return { s, editor };
}

describe('the open item', () => {
  it('saves typing with the version it has', async () => {
    const { s, editor } = await open();
    editor.focus('title');
    editor.type('title', 'New');
    expect(editor.status).toBe('saving');
    expect(storage.size).toBe(1);
    await editor.save();
    expect(s.item.title).toBe('New');
    expect(editor.status).toBe('saved');
    expect(storage.size).toBe(0);
  });

  it('keeps a focused field when a live update arrives', async () => {
    const { s, editor } = await open();
    editor.focus('text');
    editor.type('text', 'Body and my words');
    editor.receive(s.elsewhere({ title: 'From elsewhere' }));
    expect(editor.value('text')).toBe('Body and my words');
    expect(editor.value('title')).toBe('From elsewhere');
    expect(editor.conflicts).toEqual([]);
    await editor.save();
    expect(s.item.text).toBe('Body and my words');
    expect(s.item.title).toBe('From elsewhere');
  });

  it('tries again by itself when only another field changed (409)', async () => {
    const { s, editor } = await open();
    editor.focus('title');
    editor.type('title', 'Mine');
    s.elsewhere({ tags: ['a', 'job'] });
    await editor.save();
    expect(s.patches.map((p) => p.version)).toEqual([1, 2]);
    expect(s.item).toMatchObject({ title: 'Mine', tags: ['a', 'job'] });
    expect(editor.conflicts).toEqual([]);
  });

  it('shows both versions when the same field changed, and saves the chosen one', async () => {
    for (const choice of ['keepMine', 'useTheirs'] as const) {
      const { s, editor } = await open();
      editor.focus('title');
      editor.type('title', 'Mine');
      s.elsewhere({ title: 'Theirs' });
      await editor.save();
      expect(editor.conflicts).toEqual(['title']);
      expect(editor.value('title')).toBe('Mine');
      expect(s.item.title).toBe('Theirs');
      editor[choice]('title');
      await editor.save();
      expect(s.item.title).toBe(choice === 'keepMine' ? 'Mine' : 'Theirs');
      expect(editor.value('title')).toBe(s.item.title);
      expect(editor.conflicts).toEqual([]);
    }
  });

  it('notices a change made while the box was focused but not yet typed in', async () => {
    const { s, editor } = await open();
    editor.focus('title');
    editor.receive(s.elsewhere({ title: 'Theirs' }));
    expect(editor.value('title')).toBe('Old');
    editor.type('title', 'Old plus mine');
    await editor.save();
    expect(editor.conflicts).toEqual(['title']);
    expect(s.item.title).toBe('Theirs');
  });

  it('does not take the echo of its own save for a change by somebody else', async () => {
    const { s, editor } = await open();
    editor.focus('title');
    editor.type('title', 'First');
    const release = s.hold();
    const saving = editor.save();
    await Promise.resolve();
    await Promise.resolve();
    editor.type('title', 'First and second');
    editor.receive({ ...s.item, title: 'First', version: 2 });
    expect(editor.conflicts).toEqual([]);
    release();
    await saving;
    expect(editor.conflicts).toEqual([]);
    expect(s.item.title).toBe('First and second');
  });

  it('keeps unsaved text after a failed request and after leaving the page', async () => {
    const { s, editor } = await open();
    s.fail(new ApiError(0, 'offline', 'Cannot reach KeepIt.'));
    editor.focus('text');
    editor.type('text', 'Not lost');
    await editor.save();
    expect(editor.status).toBe('failed');
    expect(editor.value('text')).toBe('Not lost');
    // A new visit: the typing is read back and sent.
    s.fail(null);
    const again = new Editor('i1', 'u1', s.api, () => {}, 100000);
    expect(again.value('text')).toBe('Not lost');
    await again.load();
    expect(s.item.text).toBe('Not lost');
    expect(storage.size).toBe(0);
  });

  it('ignores an older copy', async () => {
    const { s, editor } = await open();
    const old = structuredClone(s.item);
    editor.receive(s.elsewhere({ title: 'Newer' }));
    editor.receive(old);
    expect(editor.value('title')).toBe('Newer');
  });

  it('puts a tag change on top of a newer copy', async () => {
    const { s, editor } = await open();
    s.elsewhere({ tags: ['a', 'other'] });
    await editor.changeTags({ add: 'mine' });
    expect(s.item.tags).toEqual(['a', 'other', 'mine']);
    expect(editor.tags).toEqual(['a', 'other', 'mine']);
  });
});
