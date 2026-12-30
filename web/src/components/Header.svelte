<script lang="ts">
  import { untrack } from 'svelte';
  import { KINDS } from '../lib/kinds';
  import { list } from '../lib/list.svelte';
  import { go, session, showFilter } from '../lib/session.svelte';
  import { addBox } from '../lib/ui.svelte';
  import { isUrl } from '../lib/url';
  import Icon from './Icon.svelte';

  let value = $state(list.q);
  // The search cleared elsewhere (saving a link, "Show everything") also empties the box.
  $effect(() => {
    if (list.q === '')
      untrack(() => {
        if (!isUrl(value)) value = '';
      });
  });

  function save(url: string) {
    value = '';
    list.search('');
    go('#/');
    void list.save(url);
  }

  function input(e: Event) {
    const kind = (e as InputEvent).inputType;
    if (isUrl(value)) {
      if (kind === 'insertFromPaste' || kind === 'insertFromDrop') save(value);
      return;
    }
    if (session.route.name !== 'grid' && value.trim()) go('#/');
    list.search(value.trim());
  }

  function keydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && isUrl(value)) save(value);
    else if (e.key === 'Escape' && value) {
      value = '';
      list.search('');
    }
  }
</script>

<header class="top">
  <div class="bar">
    <div class="search">
      <Icon name="search" />
      <input id="q" type="search" placeholder="Search your items" aria-label="Search, or paste a link to save it" autocomplete="off" bind:value oninput={input} onkeydown={keydown} />
      <kbd aria-hidden="true">/</kbd>
    </div>
    <button class="btn main add-top" title="Add (n)" onclick={() => (addBox.open = true)}><Icon name="plus" />Add</button>
  </div>
  {#if session.route.name === 'grid'}
    <div class="kinds" role="group" aria-label="Type">
      {#each KINDS as k (k.kind)}
        <button class="chip" aria-pressed={list.kind === k.kind && !(k.kind === 'all' && list.tag)} onclick={() => showFilter(k.kind, k.kind === 'all' ? '' : list.tag)}>{k.short}</button>
      {/each}
    </div>
  {/if}
  {#if isUrl(value)}<p class="hint" role="status">Press Enter to save this link.</p>{/if}
</header>
