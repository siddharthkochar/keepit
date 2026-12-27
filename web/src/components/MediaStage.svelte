<script lang="ts">
  import { size } from '../lib/format';
  import Viewer from './Viewer.svelte';
  import type { Media } from '../lib/types';

  let { current, media }: { current: Media; media: Media[] } = $props();

  let zoom = $state<string | null>(null);
  const pictures = $derived(media.filter((m) => m.type === 'image'));
</script>

<div class="stage">
  {#if current.type === 'video'}
    {#key current.id}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video src={current.url} poster={current.thumb || undefined} controls playsinline preload="metadata" aria-label={current.name}></video>
    {/key}
  {:else if current.type === 'image'}
    <button aria-label="Open full screen" onclick={() => (zoom = current.id)}>
      <img src={current.url} alt={current.name} width={current.width || undefined} height={current.height || undefined} />
    </button>
  {:else}
    <div class="file">
      <p><b>{current.name}</b><br />{size(current.size)}</p>
      <a href="{current.url}?download=1" download={current.name}>Download this file</a>
    </div>
  {/if}
</div>

{#if zoom}
  <Viewer {pictures} start={zoom} onclose={() => (zoom = null)} />
{/if}
