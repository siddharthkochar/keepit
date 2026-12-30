<script lang="ts">
  import type { Editor } from '../lib/editor.svelte';
  import { list, privateList } from '../lib/list.svelte';
  import { normaliseTag } from '../lib/merge';
  import Icon from './Icon.svelte';

  let { editor }: { editor: Editor } = $props();

  const uid = $props.id();
  const tags = $derived(editor.tags);
  const locked = $derived(!!editor.item?.trashedAt);
  /** For a private item also the private tags. Empty while locked. */
  const known = $derived([...new Set([...list.tags, ...(editor.item?.hidden ? privateList.tags : [])].map((t) => t.name))]);
  let value = $state('');

  /** Also adds what is typed but not yet confirmed with Enter. */
  export function flush() {
    const names = value.split(',').map(normaliseTag).filter(Boolean);
    value = '';
    for (const name of names) if (!editor.tags.includes(name)) void editor.changeTags({ add: name }).then(() => list.tagsChanged());
  }

  function input(e: Event) {
    value = (e.target as HTMLInputElement).value;
    // Picking a suggestion from the list adds it at once.
    const kind = (e as InputEvent).inputType;
    if ((!kind || kind === 'insertReplacementText') && known.includes(value)) flush();
  }
</script>

<div class="tags">
  {#each tags as tag (tag)}
    <span class="tag"
      ><span>#{tag}</span>{#if !locked}<button aria-label="Remove tag {tag}" title="Remove tag {tag}" onclick={() => editor.changeTags({ remove: tag }).then(() => list.tagsChanged())}><Icon name="close" /></button>{/if}</span>
  {/each}
  {#if !locked}
    <input list={uid} placeholder="Add tag" aria-label="Add tag" autocapitalize="none" autocomplete="off" enterkeyhint="done" {value} oninput={input} onkeydown={(e) => e.key === 'Enter' && flush()} />
    <datalist id={uid}>
      {#each known as name (name)}{#if !tags.includes(name)}<option value={name}></option>{/if}{/each}
    </datalist>
  {/if}
</div>
