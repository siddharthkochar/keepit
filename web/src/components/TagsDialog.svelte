<script lang="ts">
  import { onMount } from 'svelte';
  import { del, patch } from '../lib/api';
  import { list } from '../lib/list.svelte';
  import { normaliseTag } from '../lib/merge';
  import { go } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';

  let { onclose }: { onclose: () => void } = $props();

  let dialog: HTMLDialogElement;
  let find = $state('');
  let changing = $state(false);
  let chosen = $state('');
  let name = $state('');
  let asking = $state(false);
  let working = $state(false);

  const shown = $derived(list.tags.filter((t) => t.name.toLowerCase().includes(find.trim().replace(/^#/, '').toLowerCase())));
  const target = $derived(normaliseTag(name));
  const merges = $derived(target !== chosen && list.tags.some((t) => t.name === target));

  onMount(() => {
    dialog.showModal();
    dialog.querySelector('input')?.focus();
    void list.loadTags();
  });

  function pick(tag: string) {
    if (changing) {
      chosen = tag;
      name = tag;
      asking = false;
      return;
    }
    dialog.close();
    go('#/');
    list.setFilter(list.kind, list.tag === tag ? '' : tag);
  }

  async function change(call: () => Promise<unknown>, newName: string, done: string) {
    working = true;
    try {
      await call();
      const filtered = list.tag === chosen;
      chosen = '';
      await list.loadTags();
      if (filtered) list.setFilter(list.kind, newName);
      else void list.reload(true);
      toasts.show(done);
    } catch (e) {
      toasts.show((e as Error).message);
    } finally {
      working = false;
    }
  }

  function rename(e: SubmitEvent) {
    e.preventDefault();
    if (!target || target === chosen) return;
    void change(() => patch(`/tags/${encodeURIComponent(chosen)}`, { name: target }), target, merges ? 'Tags merged' : 'Tag renamed');
  }

  function remove() {
    void change(() => del(`/tags/${encodeURIComponent(chosen)}`), '', 'Tag deleted');
  }
</script>

<dialog id="tags" bind:this={dialog} {onclose} aria-labelledby="tags-title">
  <h2 id="tags-title">All tags</h2>
  <input
    class="search"
    type="search"
    placeholder="Find a tag"
    aria-label="Find a tag"
    bind:value={find}
    onkeydown={(e) => {
      if (e.key !== 'Enter') return;
      e.preventDefault();
      if (shown[0]) pick(shown[0].name);
    }} />
  {#if changing}<p class="fine">Choose a tag to rename, merge or delete it.</p>{/if}
  <div id="taglist">
    {#each shown as t (t.name)}
      <button class="chip" aria-pressed={list.tag === t.name} aria-current={changing && chosen === t.name} onclick={() => pick(t.name)}>#{t.name}<small>{t.count}</small></button>
    {:else}
      {list.tags.length ? 'No tag with that name' : 'No tags yet'}
    {/each}
  </div>
  {#if changing && chosen}
    <div class="edit-tag">
      <form class="form" onsubmit={rename}>
        <label>New name for #{chosen} <input bind:value={name} autocapitalize="none" /></label>
        {#if merges}<p class="fine">A tag #{target} already exists. The two will become one.</p>{/if}
        <div class="buttons">
          <button class="btn main" disabled={working || !target || target === chosen}>{merges ? `Merge into #${target}` : 'Rename'}</button>
          {#if asking}
            <span>Remove #{chosen} from all items?</span>
            <button type="button" class="btn bad" disabled={working} onclick={remove}>Yes, delete</button>
            <button type="button" class="btn" onclick={() => (asking = false)}>No</button>
          {:else}
            <button type="button" class="btn bad" onclick={() => (asking = true)}>Delete tag</button>
          {/if}
        </div>
      </form>
    </div>
  {/if}
  <div class="buttons">
    <button class="btn" onclick={() => dialog.close()}>Close</button>
    <button
      class="btn"
      aria-pressed={changing}
      onclick={() => {
        changing = !changing;
        chosen = '';
      }}>{changing ? 'Done changing' : 'Change tags'}</button>
  </div>
</dialog>
