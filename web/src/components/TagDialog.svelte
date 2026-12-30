<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { tagCards } from '../lib/actions';
  import { editorFor } from '../lib/editor.svelte';
  import { list, place, privateList } from '../lib/list.svelte';
  import { normaliseTag } from '../lib/merge';
  import { session } from '../lib/session.svelte';
  import { selection, tagBox } from '../lib/ui.svelte';
  import TagsEditor from './TagsEditor.svelte';

  let { target }: { target: { id: string } | 'chosen' } = $props();

  let dialog: HTMLDialogElement;
  let tagsEditor = $state<TagsEditor>();
  let value = $state('');

  // The dialog is made again for every target (see App).
  const editor = untrack(() => (target === 'chosen' ? null : editorFor(target.id, session.user!.id, place)));
  const chosen = $derived([...list.cards, ...privateList.cards].filter((c) => selection.ids.has(c.id)));
  const names = $derived([...new Set(value.split(',').map(normaliseTag).filter(Boolean))]);

  onMount(() => {
    if (editor && !editor.item) void editor.load();
    dialog.showModal();
  });

  function add(e: SubmitEvent) {
    e.preventDefault();
    if (!names.length) return;
    const cards = chosen;
    const tags = names;
    dialog.close();
    void tagCards(cards, tags);
  }

  function done() {
    tagsEditor?.flush();
    dialog.close();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<dialog bind:this={dialog} class="box sheet" aria-labelledby="tag-title" onclose={() => (tagBox.target = null)} onclick={(e) => e.target === dialog && dialog.close()}>
  {#if editor}
    <div class="box-body">
      <h2 id="tag-title">Edit tags</h2>
      {#if editor.item}
        <TagsEditor bind:this={tagsEditor} {editor} />
      {:else if editor.loadError}
        <p class="problem" role="alert">{editor.loadError}</p>
      {:else}
        <p class="fine">Loading...</p>
      {/if}
      <div class="box-foot">
        <span class="sp"></span>
        <button class="btn main" onclick={done}>Done</button>
      </div>
    </div>
  {:else}
    <form onsubmit={add}>
      <h2 id="tag-title">Add a tag to {chosen.length} {chosen.length === 1 ? 'item' : 'items'}</h2>
      <input class="input" list="tags-for-all" aria-label="Tag to add" placeholder="Tag name" autocapitalize="none" autocomplete="off" bind:value />
      <datalist id="tags-for-all">
        {#each list.tags as t (t.name)}<option value={t.name}></option>{/each}
      </datalist>
      <div class="box-foot">
        <span class="sp"></span>
        <button type="button" class="btn quiet" onclick={() => dialog.close()}>Cancel</button>
        <button class="btn main" disabled={!names.length || !chosen.length}>Add tag</button>
      </div>
    </form>
  {/if}
</dialog>
