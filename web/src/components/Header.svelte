<script lang="ts">
  import { untrack } from 'svelte';
  import { post } from '../lib/api';
  import { list, type KindFilter } from '../lib/list.svelte';
  import { go, openItem, session } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { isUrl } from '../lib/url';
  import type { Item } from '../lib/types';

  let { onsettings, ontags }: { onsettings: () => void; ontags: () => void } = $props();

  const kinds: [KindFilter, string][] = [['all', 'All'], ['video', 'Videos'], ['image', 'Images'], ['article', 'Articles'], ['note', 'Notes']];
  // Six most used tags, plus the chosen one.
  const top = $derived.by(() => {
    const names = list.tags.slice(0, 6).map((t) => t.name);
    if (list.tag && !names.includes(list.tag)) names.unshift(list.tag);
    return names;
  });

  let value = $state(list.q);
  let creating = false;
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

  function home() {
    value = '';
    go('#/');
    list.showAll();
    window.scrollTo(0, 0);
  }

  function filter(kind: KindFilter, tag: string) {
    go('#/');
    list.setFilter(kind, tag);
  }

  async function newNote() {
    if (creating) return;
    creating = true;
    try {
      const item = await post<Item>('/items', { title: '', text: '', tags: [] });
      list.apply(item);
      session.again = '';
      openItem(item.id);
    } catch (e) {
      toasts.show(`Could not make a note. ${(e as Error).message}`, 'Try again', () => void newNote());
    } finally {
      creating = false;
    }
  }
</script>

<header>
  <div class="bar">
    <button class="logo" onclick={home}>KeepIt</button>
    <input class="search" id="q" type="search" placeholder="Search or paste a link" aria-label="Search, or paste a link to save it" autocomplete="off" bind:value oninput={input} onkeydown={keydown} />
    <button class="btn main" aria-label="New note" onclick={newNote}>+<span class="wide">&nbsp;New note</span></button>
    <button class="btn" aria-label="Settings" onclick={onsettings}><span class="wide">Settings</span><span class="nar" aria-hidden="true">⚙</span></button>
  </div>
  <div class="frow">
    <div class="filters" role="group" aria-label="Filters">
      {#each kinds as [kind, label] (kind)}
        <button class="chip" aria-pressed={list.kind === kind} onclick={() => filter(kind, list.tag)}>{label}</button>
      {/each}
      <span class="sep"></span>
      {#each top as tag (tag)}
        <button class="chip" aria-pressed={list.tag === tag} onclick={() => filter(list.kind, list.tag === tag ? '' : tag)}>#{tag}</button>
      {/each}
    </div>
    <button class="btn" onclick={ontags}>All tags ({list.tags.length})</button>
  </div>
  {#if isUrl(value)}<p class="frow fine" role="status">Press Enter to save this link.</p>{/if}
</header>
