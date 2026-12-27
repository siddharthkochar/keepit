<script lang="ts">
  import type { Editor } from '../lib/editor.svelte';
  import { list } from '../lib/list.svelte';
  import { normaliseTag } from '../lib/merge';

  let { editor }: { editor: Editor } = $props();

  const tags = $derived(editor.tags);
  const locked = $derived(!!editor.item?.trashedAt);
  let value = $state('');

  function add() {
    const names = value.split(',').map(normaliseTag).filter(Boolean);
    value = '';
    for (const name of names) if (!editor.tags.includes(name)) void editor.changeTags({ add: name }).then(() => list.tagsChanged());
  }

  function input(e: Event) {
    value = (e.target as HTMLInputElement).value;
    // Picking a suggestion from the list adds it at once.
    const kind = (e as InputEvent).inputType;
    if ((!kind || kind === 'insertReplacementText') && list.tags.some((t) => t.name === value)) add();
  }
</script>

<div class="tags">
  {#each tags as tag (tag)}
    <span class="tag">#{tag}{#if !locked}<button aria-label="Remove tag {tag}" onclick={() => editor.changeTags({ remove: tag }).then(() => list.tagsChanged())}>×</button>{/if}</span>
  {/each}
  {#if !locked}
    <input list="known" placeholder="Add tag" aria-label="Add tag" autocapitalize="none" autocomplete="off" enterkeyhint="done" {value} oninput={input} onkeydown={(e) => e.key === 'Enter' && add()} />
    <datalist id="known">
      {#each list.tags as t (t.name)}{#if !tags.includes(t.name)}<option value={t.name}></option>{/if}{/each}
    </datalist>
  {/if}
</div>
