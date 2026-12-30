<script lang="ts">
  import { onMount } from 'svelte';
  import { del, get, post } from '../lib/api';
  import { cardTitle } from '../lib/layout';
  import { list } from '../lib/list.svelte';
  import { onLive } from '../lib/live';
  import { took } from '../lib/shared.svelte';
  import { toasts } from '../lib/toast.svelte';
  import AskBox from './AskBox.svelte';
  import type { Item, Page, Person, Shares } from '../lib/types';

  let shares = $state.raw<Shares | null>(null);
  let waiting = $state.raw<Item[]>([]);
  let next = $state<string | null>(null);
  let total = $state(0);
  let error = $state('');
  let working = $state(false);
  let abort: AbortController | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const empty = $derived(!!shares && !shares.tags.length && !shares.items.length && !waiting.length);
  const posts = (n: number) => `${n} ${n === 1 ? 'post' : 'posts'}`;

  /** Loads everything again, with as many waiting posts as are shown now. */
  async function load(wanted = waiting.length) {
    abort?.abort();
    const mine = (abort = new AbortController());
    const path = (cursor: string | null) => `/shares/waiting?limit=60${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`;
    try {
      const all = await get<Shares>('/shares', mine.signal);
      let page = await get<Page>(path(null), mine.signal);
      let items = page.items;
      while (page.next && items.length < wanted) {
        page = await get<Page>(path(page.next), mine.signal);
        items = items.concat(page.items);
      }
      if (mine.signal.aborted) return;
      shares = all;
      waiting = items;
      next = page.next;
      total = page.total;
      error = '';
    } catch (e) {
      if (!mine.signal.aborted) error = (e as Error).message;
    }
  }

  const soon = () => {
    clearTimeout(timer);
    timer = setTimeout(() => void load(), 500);
  };

  onMount(() => {
    void load();
    // Changes to my own things arrive as these, not as "shared".
    const off = onLive((e) => e.type !== 'shared' && soon());
    return () => {
      off();
      clearTimeout(timer);
      abort?.abort();
    };
  });

  async function run(work: () => Promise<unknown>) {
    working = true;
    try {
      await work();
    } catch (e) {
      toasts.show((e as Error).message);
    }
    await load();
    working = false;
  }

  function yesToAll() {
    const byTag = new Map<string, string[]>();
    for (const item of waiting) for (const { tag } of item.ask ?? []) byTag.set(tag, [...(byTag.get(tag) ?? []), item.id]);
    if (!confirm(`Share ${posts(waiting.length)}?`)) return;
    void run(async () => {
      for (const [tag, ids] of byTag) await post(`/tag-shares/${encodeURIComponent(tag)}`, { ids });
      void list.reload(true);
    });
  }

  function stopTag(tag: string, person: Person) {
    void run(async () => {
      await del(`/tag-shares/${encodeURIComponent(person.id)}/${encodeURIComponent(tag)}`);
      void list.reload(true);
      toasts.show(`Stopped sharing #${tag} with ${person.name}`);
    });
  }

  function stopItem(item: Item, person: Person) {
    void run(async () => {
      took(await del<Item>(`/items/${encodeURIComponent(item.id)}/shares/${encodeURIComponent(person.id)}`));
      toasts.show(`Stopped sharing with ${person.name}`);
    });
  }
</script>

<div class="column-page by-me">
  {#if error}
    <div class="empty"><p>{error}</p><button class="btn" onclick={() => load()}>Try again</button></div>
  {:else if !shares}
    <p class="loading">Loading...</p>
  {:else if empty}
    <div class="empty"><p>You share nothing yet. Choose "Share with..." in the menu of a post, or of a tag on the Tags page.</p></div>
  {:else}
    {#if waiting.length}
      <section class="group" aria-labelledby="by-waiting">
        <div class="group-head">
          <h2 id="by-waiting">Waiting for your answer ({total})</h2>
          <button class="btn" disabled={working} onclick={yesToAll}>{next ? `Yes to these ${waiting.length}` : 'Yes to all'}</button>
        </div>
        <ul class="panel shares">
          {#each waiting as item (item.id)}
            <li>
              <a class="share-name" href="#/item/{encodeURIComponent(item.id)}">{cardTitle(item)}</a>
              {#each item.ask ?? [] as ask (ask.tag)}<AskBox id={item.id} {ask} tag />{/each}
            </li>
          {/each}
        </ul>
        {#if next}<p class="loading"><button class="btn" onclick={() => load(waiting.length + 1)}>Show more</button></p>{/if}
      </section>
    {/if}
    {#if shares.tags.length}
      <section class="group" aria-labelledby="by-tags">
        <h2 id="by-tags">Tags</h2>
        <ul class="panel shares">
          {#each shares.tags as t (t.name)}
            <li>
              <span class="share-name">#{t.name}</span>
              <small>{posts(t.shared)} shared{t.waiting ? `, ${t.waiting} waiting` : ''}</small>
              {#each t.people as p (p.id)}
                <div class="share-row">
                  <span>{p.name}</span>
                  <button class="btn danger" aria-label="Stop sharing #{t.name} with {p.name}" disabled={working} onclick={() => stopTag(t.name, p)}>Stop</button>
                </div>
              {/each}
            </li>
          {/each}
        </ul>
      </section>
    {/if}
    {#if shares.items.length}
      <section class="group" aria-labelledby="by-posts">
        <h2 id="by-posts">Posts</h2>
        <ul class="panel shares">
          {#each shares.items as s (s.item.id)}
            <li>
              <a class="share-name" href="#/item/{encodeURIComponent(s.item.id)}">{cardTitle(s.item)}</a>
              {#each s.people as p (p.id)}
                <div class="share-row">
                  <span>{p.name}</span>
                  <button class="btn danger" aria-label="Stop sharing {cardTitle(s.item)} with {p.name}" disabled={working} onclick={() => stopItem(s.item, p)}>Stop</button>
                </div>
              {/each}
            </li>
          {/each}
        </ul>
      </section>
    {/if}
  {/if}
</div>
