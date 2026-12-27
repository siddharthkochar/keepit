<script lang="ts">
  import { onMount } from 'svelte';
  import { del, get, post } from '../lib/api';
  import { date } from '../lib/format';
  import { list } from '../lib/list.svelte';
  import { onLive } from '../lib/live';
  import { go } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { shortUrl } from '../lib/url';
  import type { Item, Page } from '../lib/types';

  let items = $state.raw<Item[]>([]);
  let next = $state<string | null>(null);
  let loading = $state(true);
  let error = $state('');

  async function load(cursor: string | null = null) {
    loading = true;
    error = '';
    try {
      const page = await get<Page>(`/items?trash=1&limit=60${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`);
      const have = new Set(cursor ? items.map((i) => i.id) : []);
      items = cursor ? items.concat(page.items.filter((i) => !have.has(i.id))) : page.items;
      next = page.next;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  const thumb = (item: Item) => item.media.find((m) => m.thumb)?.thumb;
  const drop = (id: string) => (items = items.filter((i) => i.id !== id));

  onMount(() => {
    void load();
    return onLive((e) => {
      if (e.type === 'removed') drop(e.id);
      else if (e.type === 'item' && !e.item.trashedAt) drop(e.item.id);
      else if (e.type === 'item' && !items.some((i) => i.id === e.item.id)) items = [e.item, ...items];
      else if (e.type === 'reconnected') void load();
    });
  });

  async function restore(item: Item) {
    try {
      await post(`/items/${encodeURIComponent(item.id)}/restore`);
      drop(item.id);
      list.put({ ...item, trashedAt: null });
      list.tagsChanged();
      toasts.show('Restored');
    } catch (e) {
      toasts.show((e as Error).message);
    }
  }

  async function forever(item: Item) {
    if (!confirm('Delete this for ever? It cannot be brought back.')) return;
    try {
      await del(`/items/${encodeURIComponent(item.id)}?forever=1`);
      drop(item.id);
    } catch (e) {
      toasts.show((e as Error).message);
    }
  }

  async function empty() {
    if (!confirm('Delete everything in Trash for ever? It cannot be brought back.')) return;
    try {
      await del('/trash');
      items = [];
      next = null;
      toasts.show('Trash is empty');
    } catch (e) {
      toasts.show((e as Error).message);
    }
  }
</script>

<div class="trash-head">
  <button class="btn" onclick={() => go('#/')}>Back</button>
  <span class="sp"></span>
  {#if items.length}<button class="btn bad" onclick={empty}>Empty Trash</button>{/if}
</div>
<h1>Trash</h1>
<p class="fine">Items stay here for 30 days.</p>

{#if error}
  <div class="empty">{error} <button class="btn" onclick={() => load()}>Try again</button></div>
{:else if !items.length && !loading}
  <div class="empty">Trash is empty.</div>
{:else}
  <div class="grid">
    {#each items as item (item.id)}
      <article class="card">
        {#if thumb(item)}<span class="pic"><img src={thumb(item)} alt="" loading="lazy" /></span>{/if}
        <span class="in">
          <b>{item.title || (item.url ? shortUrl(item.url) : 'Untitled note')}</b>
          <span class="meta">{item.site || 'Note'}{item.trashedAt ? ` · deleted ${date(item.trashedAt)}` : ''}</span>
          <span class="acts">
            <button class="btn" onclick={() => restore(item)}>Restore</button>
            <button class="btn bad" onclick={() => forever(item)}>Delete for ever</button>
          </span>
        </span>
      </article>
    {/each}
  </div>
{/if}
{#if loading}<p class="loading">Loading...</p>{:else if next}<p class="loading"><button class="btn" onclick={() => load(next)}>Show more</button></p>{/if}
