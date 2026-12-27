<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import { arrange, columnsFor } from '../lib/layout';
  import { list } from '../lib/list.svelte';
  import CardView from './Card.svelte';
  import type { Card } from '../lib/types';

  let { onopen }: { onopen: (c: Card) => void } = $props();

  // The width of the last visit, so the cards are there at once on the way back.
  let width = $state(lastWidth);
  let narrow = $state(matchMedia('(max-width: 800px)').matches);
  let end = $state<HTMLElement>();
  let box = $state<HTMLElement>();

  const cols = $derived(columnsFor(width, narrow));

  // Remembered between visits to the grid, so cards are where they were.
  const columns = $derived.by(() => {
    if (!width) return [];
    lastWidth = width;
    return arrange(list.cards, cols, placement(cols.count, list.generation));
  });

  onMount(() => {
    const media = matchMedia('(max-width: 800px)');
    const change = () => (narrow = media.matches);
    media.addEventListener('change', change);
    // Come back to where you were.
    const y = list.scroll;
    void tick().then(() => window.scrollTo(0, y));
    return () => media.removeEventListener('change', change);
  });

  const remember = () => {
    if (box?.isConnected && location.hash.replace(/^#\/?/, '') === '') list.scroll = window.scrollY;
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

<script lang="ts" module>
  let lastWidth = 0;
  let saved = { key: '', placed: new Map<string, number>() };
  function placement(count: number, generation: number) {
    const key = `${count}:${generation}`;
    if (saved.key !== key) saved = { key, placed: new Map() };
    return saved.placed;
  }
</script>

<svelte:window onscroll={remember} />

<div bind:this={box} bind:clientWidth={width}>
  {#if list.cards.length}
    <div class="columns" style="gap:{cols.gap}px">
      {#each columns as column, i (i)}
        <div class="column">
          {#each column as card (card.key)}<CardView {card} width={cols.width} {onopen} />{/each}
        </div>
      {/each}
    </div>
  {:else if list.error}
    <div class="empty">{list.error} <button class="btn" onclick={() => list.reload()}>Try again</button></div>
  {:else if !list.loaded || list.loading}
    <p class="loading">Loading...</p>
  {:else if list.q || list.tag || list.kind !== 'all'}
    <div class="empty">Nothing found{list.q ? ` for "${list.q}"` : ''}. <button class="btn" onclick={() => list.showAll()}>Show everything</button></div>
  {:else}
    <div class="empty">Nothing saved yet. Paste a link in the box above, or make a new note.</div>
  {/if}
  {#if list.cards.length && list.error}
    <p class="loading">{list.error} <button class="btn" onclick={() => (list.next ? ((list.error = ''), list.more()) : list.reload(true))}>Try again</button></p>
  {/if}
  <div class="more" bind:this={end}></div>
</div>
