<script lang="ts">
  import { duration } from '../lib/format';
  import { busy, list } from '../lib/list.svelte';
  import { estimateHeight } from '../lib/layout';
  import { shortUrl } from '../lib/url';
  import Marked from './Marked.svelte';
  import type { Card, Job } from '../lib/types';

  let { card, width, onopen }: { card: Card; width: number; onopen: (c: Card) => void } = $props();

  const names = { text: 'Title and text', images: 'Images', video: 'Video', tags: 'Tags' };
  const picture = $derived(card.media.find((m) => m.type !== 'file'));
  const ratio = $derived(picture && picture.width > 0 && picture.height > 0 ? `${picture.width} / ${Math.min(picture.height, picture.width * 2)}` : '4 / 3');
  const working = $derived(busy(card) && !card.pending?.error);
  const steps = $derived(card.jobs.filter((j) => j.state !== 'none'));
  const done = $derived(steps.reduce((n, j) => n + (j.state === 'done' || j.state === 'failed' ? 1 : j.state === 'running' ? j.progress || 0 : 0), 0));
  const failed = $derived(card.jobs.find((j) => j.state === 'failed'));
  const problem = $derived(
    failed ? failed.message || `${names[failed.part]} could not be saved.` : card.needsBrowser ? 'Open this page in your browser and click Save to KeepIt.' : '',
  );
  const title = $derived(card.title || (card.url ? shortUrl(card.url) : 'Untitled note'));
  const q = $derived(list.shownQ);

  const state = (j: Job) => (j.state === 'done' ? 'saved' : j.state === 'running' ? 'saving...' : j.state === 'failed' ? 'not saved' : 'waiting');
</script>

{#snippet inside()}
  {#if working}<span class="prog"><u style="width:{steps.length ? Math.max(5, (done / steps.length) * 100) : 5}%"></u></span>{/if}
  {#if picture}
    {#if picture.thumb}
      <span class="pic" style="aspect-ratio:{ratio}">
        <img src={picture.thumb} alt="" loading="lazy" decoding="async" />
        {#if card.kind === 'video' || picture.type === 'video'}<span class="dur">▶ {duration(picture.duration)}</span>{/if}
      </span>
    {:else}
      <span class="pic blank">{#if picture.type === 'video'}<span class="dur">▶ {duration(picture.duration)}</span>{/if}</span>
    {/if}
  {/if}
  <span class="in">
    <b><Marked text={title} query={q} /></b>
    {#if working}
      <span class="steps">
        {#each steps as j (j.part)}<span class={j.state === 'done' ? 'ok' : ''}><span>{names[j.part]}</span><em>{state(j)}</em></span>{/each}
      </span>
    {:else if card.pending?.error}
      <span class="alert">Not saved yet. {card.pending.error}</span>
    {:else if problem}
      <span class="alert">{problem}</span>
    {:else if q && card.match && card.match.field !== 'title'}
      <span class="sn">{#if card.match.field === 'file'}File: {/if}<Marked text={card.match.line} query={q} /></span>
    {:else if !picture && card.text}
      <p>{card.text.slice(0, 150)}</p>
    {/if}
    <span class="meta">
      {card.site || 'Note'}{#each card.tags.slice(0, 3) as tag (tag)}{' '}<i>#{tag}</i>{/each}{#if card.tags.length > 3}{' '}<i>+{card.tags.length - 3}</i>{/if}
    </span>
  </span>
{/snippet}

<!-- A card not yet known to the server cannot be opened. -->
{#if card.pending}
  <div class="card" data-key={card.key} style="contain-intrinsic-size:auto {estimateHeight(card, width)}px">
    {@render inside()}
    {#if card.pending.error}
      <span class="in acts">
        <button class="btn" onclick={() => list.retryPending(card.key)}>Try again</button>
        <button class="btn bad" onclick={() => list.dropPending(card.key)}>Remove</button>
      </span>
    {/if}
  </div>
{:else}
  <button class="card" data-key={card.key} data-id={card.id} style="contain-intrinsic-size:auto {estimateHeight(card, width)}px" onclick={() => onopen(card)}>
    {@render inside()}
  </button>
{/if}
