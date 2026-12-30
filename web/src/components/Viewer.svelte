<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import type { Media } from '../lib/types';

  let { pictures, start, onclose }: { pictures: Media[]; start: string; onclose: () => void } = $props();

  let dialog: HTMLDialogElement;
  let at = $state(untrack(() => Math.max(0, pictures.findIndex((m) => m.id === start))));
  const picture = $derived(pictures[Math.min(at, pictures.length - 1)]);
  let touchX = 0;

  const step = (n: number) => (at = (at + n + pictures.length) % pictures.length);

  onMount(() => dialog.showModal());

  function key(e: KeyboardEvent) {
    if (e.key === 'ArrowRight') step(1);
    if (e.key === 'ArrowLeft') step(-1);
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<dialog
  id="view"
  bind:this={dialog}
  {onclose}
  onkeydown={key}
  ontouchstart={(e) => (touchX = e.touches[0].clientX)}
  ontouchend={(e) => {
    const moved = e.changedTouches[0].clientX - touchX;
    if (Math.abs(moved) > 60) step(moved < 0 ? 1 : -1);
  }}
  aria-label="Picture, full screen">
  {#if picture}<img src={picture.url} alt={picture.name} />{/if}
  <div class="buttons">
    {#if pictures.length > 1}
      <button class="btn" onclick={() => step(-1)}><Icon name="left" />Previous</button>
      <button class="btn" onclick={() => step(1)}>Next<Icon name="right" /></button>
    {/if}
    <button class="btn" onclick={() => dialog.close()}><Icon name="close" />Close</button>
  </div>
</dialog>
