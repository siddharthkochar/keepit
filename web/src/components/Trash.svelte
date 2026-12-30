<script lang="ts">
  import { onMount } from 'svelte';
  import { del, get, post } from '../lib/api';
  import { date } from '../lib/format';
  import { list, privateList } from '../lib/list.svelte';
  import { onLive } from '../lib/live';
  import { toasts } from '../lib/toast.svelte';
  import CardView from './Card.svelte';
  import Columns from './Columns.svelte';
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

  const cards = $derived(items.map((i) => ({ ...i, key: i.id })));
  const drop = (id: string) => (items = items.filter((i) => i.id !== id));

  onMount(() => {
    window.scrollTo(0, 0);
    void load();
    return onLive((e) => {
      if (e.type === 'removed') drop(e.id);
      else if (e.type === 'item' && !e.item.trashedAt) drop(e.item.id);
      else if (e.type === 'item' && !items.some((i) => i.id === e.item.id)) items = [e.item, ...items];
      else if (e.type === 'reconnected' || e.type === 'private') void load();
    });
  });

  async function restore(item: Item) {
    try {
      await post(`/items/${encodeURIComponent(item.id)}/restore`);
      drop(item.id);
      const { key, ...rest } = item as Item & { key?: string };
      list.put({ ...rest, trashedAt: null });
      privateList.put({ ...rest, trashedAt: null });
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

<div class="heading">
  <h1>Trash</h1>
  <span class="sp"></span>
  {#if items.length}<button class="btn danger" onclick={empty}>Empty Trash</button>{/if}
</div>
<p class="fine intro">Items stay here for 30 days.</p>

{#if error}
  <div class="empty"><p>{error}</p><button class="btn" onclick={() => load()}>Try again</button></div>
{:else if !items.length && !loading}
  <div class="empty"><p>Trash is empty.</p></div>
{:else}
  <Columns name="trash" {cards}>
    {#snippet card(one, width)}
      <CardView card={one} {width}>
        {#snippet actions()}
          <button class="btn" onclick={() => restore(one)}>Restore</button>
          <button class="btn danger" onclick={() => forever(one)}>Delete for ever</button>
        {/snippet}
      </CardView>
    {/snippet}
  </Columns>
{/if}
{#if loading}<p class="loading">Loading...</p>{:else if next}<p class="loading"><button class="btn" onclick={() => load(next)}>Show more</button></p>{/if}
