<script lang="ts">
  // What another person shared: read only, its own page and its own type.
  import { onMount, untrack } from 'svelte';
  import { ApiError, get } from '../lib/api';
  import { date } from '../lib/format';
  import { cardTitle } from '../lib/layout';
  import { onLive } from '../lib/live';
  import { go } from '../lib/session.svelte';
  import { asCard } from '../lib/shared.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { webLink } from '../lib/url';
  import Icon from './Icon.svelte';
  import Markdown from './Markdown.svelte';
  import MediaStage from './MediaStage.svelte';
  import type { SharedItem } from '../lib/types';

  let { id }: { id: string } = $props();
  // The page is made again for every item (see App).
  const path = untrack(() => `/shared/items/${encodeURIComponent(id)}`);

  let item = $state.raw<SharedItem | null>(null);
  let error = $state('');
  let selected = $state('');
  let abort: AbortController | null = null;

  const media = $derived(item?.media ?? []);
  const current = $derived(media.find((m) => m.id === selected) ?? media[0]);
  const original = $derived(item ? webLink(item.url) : null);

  const back = () => go('#/shared');

  async function load() {
    abort?.abort();
    const mine = (abort = new AbortController());
    try {
      const fresh = await get<SharedItem>(path, mine.signal);
      if (mine.signal.aborted) return;
      item = fresh;
      error = '';
    } catch (e) {
      if (mine.signal.aborted) return;
      // Only "not there" closes it. Without a connection what is shown stays.
      if (e instanceof ApiError && e.status === 404) {
        item = null;
        toasts.show('This is no longer shared with you.');
        // In place of this address, so that Back does not come here again.
        location.replace('#/shared');
      } else error = (e as Error).message;
    }
  }

  onMount(() => {
    window.scrollTo(0, 0);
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

<div class={['item-page', { one: item && !media.length }]}>
  <div class="actions">
    <button class="btn quiet" title="Back" onclick={back}><Icon name="back" /><span class="label">Back</span></button>
    <span class="sp"></span>
    {#if original}
      <a class="btn" title="Open original" href={original} target="_blank" rel="noopener noreferrer"><Icon name="external" /><span class="label">Open original</span></a>
    {/if}
    {#if current}
      <a class="btn" title="Download" href="{current.url}?download=1" download={current.name}><Icon name="download" /><span class="label">Download</span></a>
    {/if}
  </div>

  {#if !item}
    {#if error}
      <div class="empty"><p>{error}</p><button class="btn" onclick={load}>Try again</button></div>
    {:else}
      <p class="loading">Loading...</p>
    {/if}
  {:else}
    <div class="item">
      {#if current}
        <section>
          <MediaStage {current} {media} />
          {#if media.length > 1}
            <div class="strip read">
              {#each media as m, n (m.id)}
                <div class={['th', { on: m.id === current.id }]}>
                  <button aria-label="Show {n + 1}: {m.name}" title={m.name} aria-current={m.id === current.id} onclick={() => (selected = m.id)}>
                    {#if m.thumb}<img src={m.thumb} alt="" loading="lazy" />{:else}<span class="name">{m.name}</span>{/if}
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        </section>
      {/if}
      <section>
        <h1>{cardTitle(asCard(item))}</h1>
        <div class="info">
          <span>From {item.owner.name}</span>
          <span>{item.site || 'Note'}</span>
          {#if date(item.created)}<span>{date(item.created)}</span>{/if}
        </div>
        {#if item.tags.length}
          <div class="tags">
            {#each item.tags as tag (tag)}<span class="tag"><span>#{tag}</span></span>{/each}
          </div>
        {/if}
        <Markdown source={item.text} empty="" />
      </section>
    </div>
  {/if}
</div>
