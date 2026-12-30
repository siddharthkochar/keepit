<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import { removeCards } from '../lib/actions';
  import { KINDS } from '../lib/kinds';
  import { list as mainList, type List } from '../lib/list.svelte';
  import { privacy } from '../lib/private.svelte';
  import { selection, tagBox } from '../lib/ui.svelte';
  import CardView from './Card.svelte';
  import Columns from './Columns.svelte';
  import Icon from './Icon.svelte';
  import type { Card } from '../lib/types';

  let { onopen, from: list = mainList }: { onopen: (c: Card) => void; from?: List } = $props();

  const home = $derived(list.onlyPrivate ? 'private' : '');

  let end = $state<HTMLElement>();
  let box = $state<HTMLElement>();

  const kind = $derived(KINDS.find((k) => k.kind === list.kind)!);
  const filtered = $derived(!!(list.q || list.tag || list.kind !== 'all'));
  const heading = $derived.by(() => {
    const parts = [list.kind !== 'all' ? kind.name : '', list.tag ? `#${list.tag}` : ''].filter(Boolean);
    if (list.q) return [`Results for "${list.q}"`, ...parts].join(' · ');
    return parts.join(' · ') || (list.onlyPrivate ? 'Private' : kind.name);
  });
  const chosen = $derived(selection.on ? list.cards.filter((c) => selection.ids.has(c.id)) : []);
  let deleting = $state(false);

  async function remove() {
    deleting = true;
    await removeCards(chosen);
    deleting = false;
  }

  async function mark() {
    deleting = true;
    const failed = await privacy.mark(chosen, !list.onlyPrivate);
    deleting = false;
    if (failed.length) selection.keep(failed);
    else selection.stop();
  }

  onMount(() => {
    // Come back to where you were.
    const y = list.scroll;
    void tick().then(() => window.scrollTo(0, y));
    return () => selection.stop();
  });

  // Another filter or search: what was chosen is no longer on screen.
  $effect(() => {
    list.generation;
    untrack(() => selection.stop());
  });

  const remember = () => {
    if (box?.isConnected && location.hash.replace(/^#\/?/, '') === home) list.scroll = window.scrollY;
  };

  $effect(() => {
    if (!end) return;
    const watcher = new IntersectionObserver((entries) => entries[0].isIntersecting && untrack(() => void list.more()), { rootMargin: '1200px' });
    // Watch again after each load: the end may still be on screen.
    list.cards.length;
    watcher.observe(end);
    return () => watcher.disconnect();
  });
</script>

<svelte:window onscroll={remember} />

<div bind:this={box}>
  <div class="heading">
    <h1>{heading}</h1>
    {#if list.loaded && !list.loading}<span class="count">{list.total}</span>{/if}
    {#if filtered}<button class="btn quiet clear" title="Show everything" onclick={() => list.showAll()}><Icon name="close" /><span>Show everything</span></button>{/if}
    <span class="sp"></span>
    {#if list.cards.length && !selection.on}<button class="btn quiet" onclick={() => selection.start()}><Icon name="select" />Select</button>{/if}
  </div>

  {#if list.cards.length}
    <Columns name={list.onlyPrivate ? 'private' : 'list'} cards={list.cards} generation={list.generation}>
      {#snippet card(one, width)}<CardView from={list} card={one} {width} {onopen} />{/snippet}
    </Columns>
  {:else if list.error}
    <div class="empty"><p>{list.error}</p><button class="btn" onclick={() => list.reload()}>Try again</button></div>
  {:else if !list.loaded || list.loading}
    <p class="loading">Loading...</p>
  {:else if filtered}
    <div class="empty"><p>Nothing found{list.q ? ` for "${list.q}"` : ''}.</p></div>
  {:else if list.onlyPrivate}
    <div class="empty"><p>Nothing private yet. Choose "Make private" in the menu of an item, or of a tag on the Tags page.</p></div>
  {:else}
    <div class="empty"><p>Nothing saved yet. Paste a link in the search box, or press Add.</p></div>
  {/if}
  {#if list.cards.length && list.error}
    <p class="loading">{list.error} <button class="btn" onclick={() => (list.next ? ((list.error = ''), list.more()) : list.reload(true))}>Try again</button></p>
  {/if}
  <div class="more-end" bind:this={end}></div>
</div>

{#if selection.on}
  <div class="selbar" role="toolbar" aria-label="Chosen items">
    <b role="status">{chosen.length} selected</b>
    <button class="btn" disabled={!chosen.length} onclick={() => (tagBox.target = 'chosen')}><Icon name="tag" />Add tag</button>
    <button class="btn" disabled={!chosen.length || deleting} onclick={mark}><Icon name={list.onlyPrivate ? 'unlock' : 'lock'} />{list.onlyPrivate ? 'Make visible' : 'Make private'}</button>
    <button class="btn danger" disabled={!chosen.length || deleting} onclick={remove}><Icon name="trash" />Delete</button>
    <button class="btn quiet" onclick={() => selection.stop()}>Cancel</button>
  </div>
{/if}
