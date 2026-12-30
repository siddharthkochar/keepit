<script lang="ts">
  import type { Editor } from '../lib/editor.svelte';
  import { size } from '../lib/format';
  import { move } from '../lib/merge';
  import { uploads, type Upload } from '../lib/uploads.svelte';
  import Icon from './Icon.svelte';
  import { tick } from 'svelte';
  import type { Media } from '../lib/types';

  let {
    editor,
    media,
    waiting,
    editing,
    selected,
    onselect,
    onadd,
  }: { editor: Editor; media: Media[]; waiting: Upload[]; editing: boolean; selected: string; onselect: (id: string) => void; onadd: () => void } = $props();

  const MOVE = 'application/x-keepit-media';
  const locked = $derived(!!editor.item?.trashedAt);
  let over = $state('');
  let strip: HTMLDivElement;
  let said = $state('');

  async function place(id: string, to: number, focus = true) {
    const ids = media.map((m) => m.id);
    const from = ids.indexOf(id);
    if (from < 0 || to < 0 || to >= ids.length || from === to) return;
    said = `Moved to place ${to + 1} of ${ids.length}`;
    void editor.reorder(move(ids, from, to));
    onselect(id);
    await tick();
    if (focus) strip.querySelector<HTMLElement>(`[data-media="${CSS.escape(id)}"]`)?.focus();
  }

  function key(e: KeyboardEvent, id: string, n: number) {
    const step = e.key === 'ArrowLeft' ? -1 : e.key === 'ArrowRight' ? 1 : 0;
    if (!step) return;
    e.preventDefault();
    if (e.shiftKey) {
      if (!locked) void place(id, n + step);
    } else strip.querySelectorAll<HTMLElement>('[data-media]')[n + step]?.focus();
  }

  const dragged = (e: DragEvent) => e.dataTransfer?.types.includes(MOVE) ?? false;
  const selectedIndex = $derived(media.findIndex((m) => m.id === selected));
</script>

<div class="strip" bind:this={strip}>
  {#each media as m, n (m.id)}
    <div class={["th", { on: m.id === selected, over: over === m.id }]}>
      <button
        data-media={m.id}
        aria-label="Show {n + 1}: {m.name}"
        aria-describedby="move-help"
        title={m.name}
        aria-current={m.id === selected}
        draggable={!locked}
        onclick={() => onselect(m.id)}
        onkeydown={(e) => key(e, m.id, n)}
        ondragstart={(e) => e.dataTransfer?.setData(MOVE, m.id)}
        ondragover={(e) => {
          if (!dragged(e)) return;
          e.preventDefault();
          over = m.id;
        }}
        ondragleave={() => (over = '')}
        ondragend={() => (over = '')}
        ondrop={(e) => {
          if (!dragged(e)) return;
          e.preventDefault();
          over = '';
          void place(e.dataTransfer!.getData(MOVE), n, false);
        }}>
        {#if m.thumb}<img src={m.thumb} alt="" loading="lazy" draggable="false" />{:else}<span class="name">{m.name}</span>{/if}
      </button>
      {#if !locked && editing}
        <button class="x" aria-label="Remove {n + 1}: {m.name}" title="Remove" onclick={() => editor.removeMedia(m.id)}><Icon name="close" /></button>
      {/if}
    </div>
  {/each}
  {#each waiting as u (u.key)}
    <div class={["up", { bad: u.error }]}>
      {u.file.name} · {size(u.file.size)}
      {#if u.error}
        <div>{u.error}</div>
        <button class="btn" onclick={() => uploads.retry(u.key)}>Try again</button>
      {:else}
        <progress max={u.file.size || 1} value={u.sent} aria-label="Uploading {u.file.name}"></progress>
      {/if}
      <button class="btn" onclick={() => uploads.cancel(u.key)}>Cancel</button>
    </div>
  {/each}
  {#if !locked}
    <button class="add" aria-label="Add image, video or file" title="Add image, video or file, or drop it here" onclick={onadd}><Icon name="plus" /></button>
  {/if}
</div>
<span class="hide" id="move-help">Press Shift and an arrow key to move it.</span>
<span class="hide" aria-live="polite">{said}</span>
{#if !locked && editing && media.length > 1 && selectedIndex >= 0}
  <div class="mover">
    Move the chosen one:
    <button class="btn icon-only" aria-label="Move earlier" title="Move earlier" disabled={selectedIndex === 0} onclick={() => place(selected, selectedIndex - 1, false)}><Icon name="left" /></button>
    <button class="btn icon-only" aria-label="Move later" title="Move later" disabled={selectedIndex === media.length - 1} onclick={() => place(selected, selectedIndex + 1, false)}><Icon name="right" /></button>
  </div>
{/if}
