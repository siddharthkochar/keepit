<script lang="ts">
  import { duration } from '../lib/format';
  import { cardPicture, cardTitle, estimateHeight, pictureRatio } from '../lib/layout';
  import { asCard } from '../lib/shared.svelte';
  import { menu, type Entry } from '../lib/ui.svelte';
  import { webLink } from '../lib/url';
  import Icon from './Icon.svelte';
  import type { SharedItem } from '../lib/types';

  let { item, width }: { item: SharedItem; width: number } = $props();

  const picture = $derived(cardPicture(asCard(item)));
  const media = $derived(picture ?? item.media[0]);
  const title = $derived(cardTitle(asCard(item)));
  const url = $derived(webLink(item.url));
  const text = $derived(item.text.slice(0, 300).replace(/^#{1,6}\s+/gm, '').replace(/\n{2,}/g, '\n'));

  function more(e: MouseEvent) {
    const entries = (): Entry[] => {
      const out: Entry[] = [];
      if (url) out.push({ label: 'Open original', icon: 'external', href: url, external: true });
      if (media) out.push({ label: 'Download', icon: 'download', href: `${media.url}?download=1`, download: media.name });
      return out;
    };
    menu.show({ anchor: e.currentTarget as HTMLElement, label: title, entries });
  }
</script>

<article class={['card', 'opens', { plain: !picture }]} data-id={item.id} style="contain-intrinsic-size:auto {estimateHeight(asCard(item), width)}px">
  <a class="open" href="#/shared/{encodeURIComponent(item.id)}" aria-label={title}></a>
  {#if picture}
    <span class="pic" style="aspect-ratio:{1 / pictureRatio(picture)}">
      {#if picture.thumb}
        <img src={picture.thumb} alt="" loading="lazy" decoding="async" />
      {:else}
        <span class="no-thumb"><Icon name={picture.type === 'video' ? 'video' : 'image'} /></span>
      {/if}
      {#if picture.type === 'video'}<span class="dur">▶ {duration(picture.duration)}</span>{/if}
    </span>
  {/if}
  <div class="in">
    <h2>{title}</h2>
    {#if !picture && text}<p>{text}</p>{/if}
    <div class="foot">
      <span class="site">From {item.owner.name} · {item.site || 'Note'}</span>
      {#if url || media}
        <button class="btn quiet icon-only more" aria-label="More for {title}" title="More" aria-haspopup="menu" onclick={more}><Icon name="more" /></button>
      {/if}
    </div>
    {#if item.tags.length}
      <div class="ctags">
        {#each item.tags.slice(0, 2) as tag (tag)}<span class="ct"><span>#{tag}</span></span>{/each}
        {#if item.tags.length > 2}<span class="plus">+{item.tags.length - 2}</span>{/if}
      </div>
    {/if}
  </div>
</article>
