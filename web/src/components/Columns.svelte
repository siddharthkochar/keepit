<script lang="ts" module>
  // Remembered between visits, so cards are where they were.
  const widths = new Map<string, number>();
  const places = new Map<string, { key: string; placed: Map<string, number> }>();

  function placement(name: string, count: number, generation: number) {
    const key = `${count}:${generation}`;
    let saved = places.get(name);
    if (saved?.key !== key) places.set(name, (saved = { key, placed: new Map() }));
    return saved.placed;
  }
</script>

<script lang="ts">
  import { untrack, type Snippet } from 'svelte';
  import { arrange, columnsFor } from '../lib/layout';
  import type { Card } from '../lib/types';

  let { name, cards, generation = 0, card }: { name: string; cards: Card[]; generation?: number; card: Snippet<[Card, number]> } = $props();

  // The width of the last visit, so the cards are there at once on the way back.
  let width = $state(untrack(() => widths.get(name) ?? 0));
  const cols = $derived(columnsFor(width));
  const columns = $derived.by(() => {
    if (!width) return [];
    widths.set(name, width);
    return arrange(cards, cols, placement(name, cols.count, generation));
  });
</script>

<div bind:clientWidth={width}>
  <div class="columns" style="gap:{cols.gap}px">
    {#each columns as column, i (i)}
      <div class="column" style="gap:{cols.gap}px">
        {#each column as one (one.key)}{@render card(one, cols.width)}{/each}
      </div>
    {/each}
  </div>
</div>
