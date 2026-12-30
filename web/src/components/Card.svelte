<script lang="ts">
  import { fetchAgain, removeCards } from '../lib/actions';
  import { duration } from '../lib/format';
  import { cardPicture, cardTitle, estimateHeight, pictureRatio, shownTags } from '../lib/layout';
  import { busy, list as mainList, type List } from '../lib/list.svelte';
  import { privacy } from '../lib/private.svelte';
  import { showFilter } from '../lib/session.svelte';
  import { Sharing } from '../lib/share.svelte';
  import { names as peopleNames } from '../lib/shared.svelte';
  import { menu, selection, shareBox, tagBox, type Entry } from '../lib/ui.svelte';
  import { webLink } from '../lib/url';
  import AskBox from './AskBox.svelte';
  import Icon from './Icon.svelte';
  import Marked from './Marked.svelte';
  import type { Snippet } from 'svelte';
  import type { Card, Job } from '../lib/types';

  /** With `actions` the card cannot be opened; it shows those buttons instead (Trash). */
  let { card, width, onopen, actions, from: list = mainList }: { from?: List; card: Card; width: number; onopen?: (c: Card) => void; actions?: Snippet } = $props();

  const names = { text: 'Title and text', images: 'Images', video: 'Video', tags: 'Tags' };
  const picture = $derived(cardPicture(card));
  const working = $derived(busy(card) && !card.pending?.error);
  const steps = $derived(card.jobs.filter((j) => j.state !== 'none'));
  const done = $derived(steps.reduce((n, j) => n + (j.state === 'done' || j.state === 'failed' ? 1 : j.state === 'running' ? j.progress || 0 : 0), 0));
  const failed = $derived(card.jobs.find((j) => j.state === 'failed'));
  const problem = $derived(
    failed
      ? failed.message || `${names[failed.part]} could not be saved.`
      : card.needsBrowser
        ? 'Open this page in your browser and click Save to KeepIt.'
        : '',
  );
  const title = $derived(cardTitle(card));
  const q = $derived(list.shownQ);
  const opens = $derived(!!onopen && !card.pending);
  const selecting = $derived(opens && selection.on);
  const chosen = $derived(selecting && selection.ids.has(card.id));
  const tags = $derived(shownTags(card.tags, width));
  const sharedWith = $derived(card.sharedWith?.length ? `Shared with ${peopleNames(card.sharedWith)}` : '');
  // A list holds the text as written; on a card the marks for headings and empty lines only take room.
  const text = $derived(card.text.replace(/^#{1,6}\s+/gm, '').replace(/\n{2,}/g, '\n'));

  const state = (j: Job) => (j.state === 'done' ? 'saved' : j.state === 'running' ? 'saving...' : j.state === 'failed' ? 'not saved' : 'waiting');

  function more(e: MouseEvent) {
    const anchor = e.currentTarget as HTMLElement;
    const media = picture ?? card.media[0];
    const url = webLink(card.url);
    const sharing = new Sharing(card, media, !media && !card.url && card.text.length >= 300);
    const entries = (): Entry[] => {
      const out: Entry[] = [];
      if (problem && !working) out.push({ label: 'Try again', icon: 'refresh', run: () => void fetchAgain(card) });
      if (url) out.push({ label: 'Open original', icon: 'external', href: url, external: true });
      // Beside "Share with..." the phone's own sharing needs another name.
      const send = card.hidden ? 'Share' : 'Send to app';
      if (sharing.possible) out.push({ label: sharing.data ? send : 'Preparing...', icon: 'share', disabled: !sharing.data, run: () => sharing.send() });
      else if (media) out.push({ label: 'Download', icon: 'download', href: `${media.url}?download=1`, download: media.name });
      out.push({ label: 'Edit tags', icon: 'tag', run: () => (tagBox.target = { id: card.id }) });
      if (!card.hidden) out.push({ label: 'Share with...', icon: 'people', run: () => (shareBox.target = { id: card.id, title }) });
      out.push(
        card.hidden
          ? { label: 'Make visible', icon: 'unlock', run: () => void privacy.mark([card], false) }
          : { label: 'Make private', icon: 'lock', run: () => void privacy.mark([card], true) },
        { label: 'Select', icon: 'select', run: () => selection.start(card.id) },
        { label: 'Delete', icon: 'trash', danger: true, run: () => void removeCards([card]) },
      );
      return out;
    };
    menu.show({ anchor, label: title, entries, onclose: () => sharing.stop() });
  }

  // A long press with a finger starts choosing.
  let timer: ReturnType<typeof setTimeout> | undefined;
  let start = { x: 0, y: 0 };
  let held = false;

  function release() {
    clearTimeout(timer);
    timer = undefined;
  }

  function hold() {
    release();
    held = true;
    selection.start(card.id);
  }

  // Some phones report the long press themselves, before the timer.
  function context(e: MouseEvent) {
    if (timer) hold();
    if (held) e.preventDefault();
  }

  function press(e: PointerEvent) {
    held = false;
    release();
    if (e.pointerType === 'mouse' || !opens || selection.on) return;
    start = { x: e.clientX, y: e.clientY };
    timer = setTimeout(hold, 500);
  }

  function moved(e: PointerEvent) {
    if (Math.hypot(e.clientX - start.x, e.clientY - start.y) > 10) release();
  }

  function open(e: MouseEvent) {
    // Lifting the finger after a long press must not open or untick.
    if (held) {
      held = false;
      e.preventDefault();
    } else if (selection.on) selection.toggle(card.id);
    else onopen?.(card);
  }

  $effect(() => release);
</script>

<article
  class={['card', { opens, chosen, selecting, plain: !picture }]}
  data-key={card.key}
  data-id={card.id || undefined}
  style="contain-intrinsic-size:auto {estimateHeight(card, width)}px"
  onpointerdown={press}
  onpointermove={moved}
  onpointerup={release}
  onpointercancel={release}
  oncontextmenu={context}>
  {#if opens}
    <button class="open" aria-label={title} aria-pressed={selecting ? chosen : undefined} onclick={open}></button>
  {/if}
  {#if working}<span class="prog"><u style="width:{steps.length ? Math.max(5, (done / steps.length) * 100) : 5}%"></u></span>{/if}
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
    <h2><Marked text={title} query={q} /></h2>
    {#if working}
      <span class="steps">
        {#each steps as j (j.part)}<span class={j.state === 'done' ? 'ok' : ''}><span>{names[j.part]}</span><em>{state(j)}</em></span>{/each}
      </span>
    {:else if card.pending?.error}
      <span class="alert">Not saved yet. {card.pending.error}</span>
    {:else if problem}
      <span class="alert short" title={problem}><Icon name="warning" /><span>{problem}</span></span>
    {:else if q && card.match && card.match.field !== 'title'}
      <span class="sn">{#if card.match.field === 'file'}File: {/if}<Marked text={card.match.line} query={q} /></span>
    {:else if !picture && card.text}
      <p>{text}</p>
    {/if}
    <div class="foot">
      <span class="site">{card.site || 'Note'}</span>
      {#if sharedWith}<span class="with" role="img" aria-label={sharedWith} title={sharedWith}><Icon name="people" /></span>{/if}
      {#if opens && !selection.on}
        <button class="btn quiet icon-only more" aria-label="More for {title}" title="More" aria-haspopup="menu" onclick={more}><Icon name="more" /></button>
      {/if}
    </div>
    {#if card.tags.length}
      <div class="ctags">
        {#each tags as tag (tag)}
          {#if opens && !selection.on}
            <button class="ct" title="Show items tagged #{tag}" onclick={() => (list.onlyPrivate ? list.setFilter(list.kind, tag) : showFilter(list.kind, tag))}><span>#{tag}</span></button>
          {:else}
            <span class="ct"><span>#{tag}</span></span>
          {/if}
        {/each}
        {#if card.tags.length > tags.length}<span class="plus">+{card.tags.length - tags.length}</span>{/if}
      </div>
    {/if}
    {#if card.ask?.length && opens && !selection.on}
      {#key card.ask[0].tag}<AskBox id={card.id} ask={card.ask[0]} />{/key}
    {/if}
    {#if card.pending?.error}
      <div class="acts">
        <button class="btn" onclick={() => list.retryPending(card.key)}>Try again</button>
        <button class="btn danger" onclick={() => list.dropPending(card.key)}>Remove</button>
      </div>
    {/if}
    {#if actions}<div class="acts">{@render actions()}</div>{/if}
  </div>
  {#if selecting}<span class="tick" aria-hidden="true">{#if chosen}<Icon name="check" />{/if}</span>{/if}
</article>
