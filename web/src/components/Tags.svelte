<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { del, patch } from '../lib/api';
  import { list } from '../lib/list.svelte';
  import { normaliseTag } from '../lib/merge';
  import { privacy } from '../lib/private.svelte';
  import { showFilter } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { menu, shareBox } from '../lib/ui.svelte';
  import Icon from './Icon.svelte';

  let box: HTMLInputElement;
  let find = $state('');
  let chosen = $state('');
  let name = $state('');
  let working = $state(false);

  const shown = $derived(list.tags.filter((t) => t.name.toLowerCase().includes(find.trim().replace(/^#/, '').toLowerCase())));
  const target = $derived(normaliseTag(name));
  const merges = $derived(target !== chosen && list.tags.some((t) => t.name === target));

  onMount(() => {
    window.scrollTo(0, 0);
    // With a finger this would open the keyboard before the list is seen.
    if (matchMedia('(pointer: fine)').matches) box.focus();
    void list.loadTags();
  });

  const pick = (tag: string) => showFilter(list.kind, tag);

  async function startRename(tag: string) {
    chosen = tag;
    name = tag;
    await tick();
    document.getElementById('new-name')?.focus();
  }

  async function change(tag: string, call: () => Promise<unknown>, newName: string, done: string) {
    working = true;
    try {
      await call();
      const filtered = list.tag === tag;
      chosen = '';
      await list.loadTags();
      if (filtered) list.setFilter(list.kind, newName);
      else void list.reload(true);
      toasts.show(done);
    } catch (e) {
      toasts.show((e as Error).message);
    } finally {
      working = false;
    }
  }

  function rename(e: SubmitEvent) {
    e.preventDefault();
    const tag = chosen;
    const to = target;
    if (!to || to === tag) return;
    void change(tag, () => patch(`/tags/${encodeURIComponent(tag)}`, { name: to }), to, merges ? 'Tags merged' : 'Tag renamed');
  }

  function remove(tag: string) {
    if (!confirm(`Remove #${tag} from all items?`)) return;
    void change(tag, () => del(`/tags/${encodeURIComponent(tag)}`), '', 'Tag deleted');
  }

  function more(e: MouseEvent, tag: string) {
    menu.show({
      anchor: e.currentTarget as HTMLElement,
      label: `#${tag}`,
      entries: () => [
        { label: 'Share with...', icon: 'people', run: () => (shareBox.target = { tag }) },
        { label: 'Rename or merge', icon: 'edit', run: () => void startRename(tag) },
        { label: 'Make private', icon: 'lock', run: () => void privacy.markTag(tag, true) },
        { label: 'Delete', icon: 'trash', danger: true, run: () => remove(tag) },
      ],
    });
  }
</script>

<div class="column-page" id="tags">
  <div class="heading">
    <h1>Tags</h1>
    <span class="count">{list.tags.length}</span>
  </div>
  <input
    bind:this={box}
    class="input"
    type="search"
    placeholder="Find a tag"
    aria-label="Find a tag"
    bind:value={find}
    onkeydown={(e) => {
      if (e.key !== 'Enter') return;
      e.preventDefault();
      if (shown[0]) pick(shown[0].name);
    }} />
  <ul class="tag-list">
    {#each shown as t (t.name)}
      <li>
        <button class="tag-open" aria-pressed={list.tag === t.name} title="Show items tagged #{t.name}" onclick={() => pick(t.name)}>
          <span class="name">#{t.name}</span> <span class="count">{t.count}</span>
        </button>
        <button class="btn quiet icon-only" aria-label="Change #{t.name}" title="Change" aria-haspopup="menu" onclick={(e) => more(e, t.name)}><Icon name="more" /></button>
        {#if chosen === t.name}
          <form class="form" onsubmit={rename}>
            <label>New name for #{t.name} <input id="new-name" bind:value={name} autocapitalize="none" autocomplete="off" onkeydown={(e) => e.key === 'Escape' && (chosen = '')} /></label>
            {#if merges}<p class="fine">A tag #{target} already exists. The two will become one.</p>{/if}
            <div class="buttons">
              <button class="btn" disabled={working || !target || target === chosen}>{merges ? `Merge into #${target}` : 'Rename'}</button>
              <button type="button" class="btn quiet" onclick={() => (chosen = '')}>Cancel</button>
            </div>
          </form>
        {/if}
      </li>
    {:else}
      <li class="empty-line">{list.tags.length ? 'No tag with that name' : 'No tags yet'}</li>
    {/each}
  </ul>
</div>
