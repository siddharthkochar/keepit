<script lang="ts">
  import { onMount } from 'svelte';
  import { get } from '../lib/api';
  import { onLive } from '../lib/live';
  import { asCard, sharedView } from '../lib/shared.svelte';
  import Columns from './Columns.svelte';
  import SharedCard from './SharedCard.svelte';
  import type { Person, SharedItem, SharedPage } from '../lib/types';

  let items = $state.raw<SharedItem[]>([]);
  let people = $state.raw<Person[]>([]);
  let next = $state<string | null>(null);
  let loading = $state(true);
  let loaded = $state(false);
  let error = $state('');
  let generation = $state(0);
  let abort: AbortController | null = null;

  const cards = $derived(items.map(asCard));
  const byId = $derived(new Map(items.map((i) => [i.id, i])));

  const query = (cursor: string | null) => {
    const p = new URLSearchParams({ limit: '60' });
    if (sharedView.from) p.set('from', sharedView.from);
    if (cursor) p.set('cursor', cursor);
    return `/shared?${p}`;
  };

  /** Loads from the start, as many as are shown now. */
  async function load() {
    abort?.abort();
    const mine = (abort = new AbortController());
    const wanted = items.length;
    loading = true;
    try {
      let page = await get<SharedPage>(query(null), mine.signal);
      let all = page.items;
      while (page.next && all.length < wanted) {
        page = await get<SharedPage>(query(page.next), mine.signal);
        all = all.concat(page.items);
      }
      if (mine.signal.aborted) return;
      items = all;
      next = page.next;
      people = page.people;
      error = '';
      loaded = true;
      // The chosen person shares nothing any more.
      if (sharedView.from && !people.some((p) => p.id === sharedView.from)) return choose('');
    } catch (e) {
      if (mine.signal.aborted) return;
      error = (e as Error).message;
    }
    loading = false;
  }

  async function more() {
    const mine = (abort = new AbortController());
    loading = true;
    try {
      const page = await get<SharedPage>(query(next), mine.signal);
      if (mine.signal.aborted) return;
      const have = new Set(items.map((i) => i.id));
      items = items.concat(page.items.filter((i) => !have.has(i.id)));
      next = page.next;
    } catch (e) {
      if (mine.signal.aborted) return;
      error = (e as Error).message;
    }
    loading = false;
  }

  function choose(from: string) {
    sharedView.from = from;
    items = [];
    next = null;
    loaded = false;
    generation++;
    void load();
  }

  onMount(() => {
    void load();
    const off = onLive((e) => {
      if (e.type === 'shared' || e.type === 'reconnected') void load();
    });
    return () => {
      off();
      abort?.abort();
    };
  });
</script>

{#if people.length > 1}
  <div class="from" role="group" aria-label="From">
    <button class="chip" aria-pressed={!sharedView.from} onclick={() => choose('')}>Everyone</button>
    {#each people as p (p.id)}<button class="chip" aria-pressed={sharedView.from === p.id} onclick={() => choose(p.id)}>{p.name}</button>{/each}
  </div>
{/if}

{#if error}
  <div class="empty"><p>{error}</p><button class="btn" onclick={() => load()}>Try again</button></div>
{:else if cards.length}
  <Columns name="shared" {cards} {generation}>
    {#snippet card(one, width)}<SharedCard item={byId.get(one.id)!} {width} />{/snippet}
  </Columns>
{:else if loaded}
  <div class="empty"><p>Nothing is shared with you.</p></div>
{/if}
{#if loading && !cards.length}<p class="loading">Loading...</p>{:else if next}<p class="loading"><button class="btn" disabled={loading} onclick={more}>Show more</button></p>{/if}
