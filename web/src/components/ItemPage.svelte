<script lang="ts">
  import { onMount } from 'svelte';
  import { del, post } from '../lib/api';
  import { editorFor } from '../lib/editor.svelte';
  import { list } from '../lib/list.svelte';
  import type { Field } from '../lib/merge';
  import { go, session } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { uploads } from '../lib/uploads.svelte';
  import { webLink } from '../lib/url';
  import Markdown from './Markdown.svelte';
  import MediaStage from './MediaStage.svelte';
  import MediaStrip from './MediaStrip.svelte';
  import TagsEditor from './TagsEditor.svelte';
  import type { Job } from '../lib/types';

  let { id }: { id: string } = $props();

  // The page is made again for every item (see App), so `id` does not change.
  // svelte-ignore state_referenced_locally
  const editor = editorFor(id, session.user!.id, (i) => list.apply(i));
  // Kept as a plain value: an Undo pressed after leaving the page still needs it.
  const itemId = editor.id;
  const item = $derived(editor.item);
  const media = $derived(editor.media);
  const waiting = $derived(uploads.forItem(editor.id));
  let selected = $state('');
  const current = $derived(media.find((m) => m.id === selected) ?? media[0]);
  const hasMedia = $derived(media.length > 0);
  let editing = $state(false);
  let body = $state<HTMLTextAreaElement>();
  let picker = $state<HTMLInputElement>();
  let dropping = $state(false);
  let fetching = $state(false);

  const partNames: Record<Job['part'], string> = { text: 'title and text', images: 'images', video: 'video', tags: 'tags' };
  const failed = $derived(item?.jobs.filter((j) => j.state === 'failed') ?? []);
  const running = $derived(item?.jobs.filter((j) => j.state === 'waiting' || j.state === 'running') ?? []);
  const original = $derived(item ? webLink(item.url) : null);
  const where = $derived(item?.site || 'Note');

  onMount(() => {
    window.scrollTo(0, 0);
    void editor.load().then(() => {
      // A new empty note starts in the title.
      const i = editor.item;
      if (i && i.kind === 'note' && !i.title && !i.text && !i.media.length) document.getElementById('title')?.focus();
    });
    return () => {
      if (editor.dirty) void editor.save();
    };
  });

  const back = () => go('#/');

  async function remove() {
    try {
      await editor.after(() => del(`/items/${encodeURIComponent(itemId)}`));
    } catch (e) {
      toasts.show(`Not deleted. ${(e as Error).message}`);
      return;
    }
    const gone = editor.item;
    list.remove(itemId);
    back();
    toasts.show('Moved to Trash', 'Undo', async () => {
      try {
        await post(`/items/${encodeURIComponent(itemId)}/restore`);
        await editor.load();
        if (editor.item) list.put(editor.item);
        else if (gone) list.put({ ...gone, trashedAt: null });
        list.tagsChanged();
      } catch (e) {
        toasts.show(`Could not restore it. ${(e as Error).message}`);
      }
    });
  }

  async function restore() {
    try {
      await post(`/items/${encodeURIComponent(itemId)}/restore`);
      await editor.load();
    } catch (e) {
      toasts.show(`Could not restore it. ${(e as Error).message}`);
    }
  }

  async function fetchAgain(parts?: string[]) {
    fetching = true;
    session.again = '';
    await editor.fetchAgain(parts);
    fetching = false;
  }

  function add(files: FileList | File[] | null | undefined) {
    if (files?.length && editor.item && !editor.item.trashedAt) uploads.add(itemId, [...files]);
  }

  const hasFiles = (e: DragEvent) => e.dataTransfer?.types.includes('Files') ?? false;

  function dragover(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dropping = true;
  }

  function drop(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dropping = false;
    add(e.dataTransfer?.files);
  }

  function paste(e: ClipboardEvent) {
    const files = e.clipboardData?.files;
    if (!files?.length || (e.target as HTMLElement).id === 'q') return;
    e.preventDefault();
    add(files);
  }

  function titleKey(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      startEditing();
    }
  }

  function startEditing() {
    if (!editor.item || editor.item.trashedAt) return;
    editing = true;
    // Wait until the box is on the page.
    queueMicrotask(() => {
      body?.focus();
      body?.setSelectionRange(body.value.length, body.value.length);
    });
  }

  function typed(field: Field, e: Event) {
    const box = e.target as HTMLTextAreaElement;
    if (field === 'title' && box.value.includes('\n')) box.value = box.value.replace(/\s*\n\s*/g, ' ');
    editor.type(field, box.value);
  }

  /** Grows a text box with its text where the browser cannot do that by itself. */
  function grow(_value: string) {
    return (node: HTMLTextAreaElement) => {
      if (CSS.supports('field-sizing', 'content')) return;
      queueMicrotask(() => {
        node.style.height = 'auto';
        node.style.height = `${node.scrollHeight}px`;
      });
    };
  }
</script>

<svelte:window ondragover={dragover} ondrop={drop} ondragleave={(e) => !e.relatedTarget && (dropping = false)} onpaste={paste} />

<div class="top">
  <button class="btn" onclick={back}>Back</button>
  <span class="sp"></span>
  {#if item && !item.trashedAt}
    {#if original}<a class="btn" href={original} target="_blank" rel="noopener noreferrer">Open original</a>{/if}
    {#if current}<a class="btn" href="{current.url}?download=1" download={current.name}>Download</a>{/if}
    <button class="btn bad" onclick={remove}>Delete</button>
  {/if}
</div>

{#if editor.gone}
  <div class="empty">This item is no longer here. <button class="btn" onclick={back}>Back to the list</button></div>
{:else if !item}
  {#if editor.loadError}
    <div class="empty">{editor.loadError} <button class="btn" onclick={() => editor.load()}>Try again</button></div>
  {:else}
    <p class="loading">Loading...</p>
  {/if}
{:else}
  {#if item.trashedAt}
    <div class="note">This item is in Trash. <button class="btn" onclick={restore}>Restore</button></div>
  {/if}
  {#if session.again === itemId}
    <div class="note">You already saved this link. <button class="btn" disabled={fetching} onclick={() => fetchAgain()}>Fetch again</button></div>
  {/if}
  {#if failed.length}
    <div class="alert wide-gap">
      {#each failed as j (j.part)}<div>{j.message || `The ${partNames[j.part]} could not be saved.`}</div>{/each}
      <button class="btn" disabled={fetching} onclick={() => fetchAgain(failed.map((j) => j.part))}>Try again</button>
    </div>
  {/if}
  {#if item.needsBrowser}
    <div class="alert wide-gap">
      This site does not let KeepIt read the page. Open the original page in your browser, then click your <b>Save to KeepIt</b> bookmark.
      To add that bookmark, open Settings and drag the button to your bookmarks bar.
    </div>
  {/if}

  <div class={["item", { text: !hasMedia, drop: dropping }]}>
    {#if current}
      <section>
        <MediaStage {current} {media} />
        <MediaStrip {editor} {media} {waiting} selected={current.id} onselect={(m) => (selected = m)} onadd={() => picker?.click()} />
      </section>
    {/if}
    <section>
      <h1>
        <span class="hide">{editor.value('title') || 'Untitled note'}</span>
        <textarea
          id="title"
          class="field"
          rows="1"
          aria-label="Title"
          placeholder="Title"
          readonly={!!item.trashedAt}
          value={editor.value('title')}
          onfocus={() => editor.focus('title')}
          onblur={() => editor.blur('title')}
          oninput={(e) => typed('title', e)}
          onkeydown={titleKey}
          {@attach grow(editor.value('title'))}></textarea>
      </h1>
      <div class={["saved", { bad: editor.status === 'failed' }]} role="status">
        {#if editor.status === 'saving'}Saving...
        {:else if editor.status === 'failed'}Not saved. {editor.error}
          {#if !editor.conflicts.length}<button class="link" onclick={() => editor.save()}>Try again</button>{/if}
        {:else if editor.dirty}Not saved yet
        {:else if editor.status === 'saved'}Saved
        {:else}{where} · click any text to change it{/if}
      </div>
      {#if running.length}
        <div class="saved">
          Still saving: {running.map((j) => partNames[j.part] + (j.state === 'running' && j.progress ? ` ${Math.round(j.progress * 100)}%` : '')).join(', ')}
        </div>
      {/if}

      {#each editor.conflicts as field (field)}
        <div class="clash" role="group" aria-label="Two versions of the {field}">
          <strong>The {field} was changed somewhere else while you were writing.</strong>
          <small>Your version</small>
          <div class="side">{editor.draft[field]?.value}</div>
          <small>The other version</small>
          <div class="side">{item[field]}</div>
          <button class="btn main" onclick={() => editor.keepMine(field)}>Keep mine</button>
          <button class="btn" onclick={() => editor.useTheirs(field)}>Use the other one</button>
        </div>
      {/each}

      <TagsEditor {editor} />

      {#if editing}
        <textarea
          bind:this={body}
          class="body field"
          rows="6"
          aria-label="Text"
          placeholder="Write something..."
          value={editor.value('text')}
          onfocus={() => editor.focus('text')}
          onblur={() => {
            editor.blur('text');
            editing = false;
          }}
          oninput={(e) => typed('text', e)}
          onkeydown={(e) => e.key === 'Escape' && (e.stopPropagation(), body?.blur())}
          {@attach grow(editor.value('text'))}></textarea>
      {:else}
        <Markdown source={editor.value('text')} onedit={startEditing} />
      {/if}

      {#if !current}
        <MediaStrip {editor} {media} {waiting} selected="" onselect={(m) => (selected = m)} onadd={() => picker?.click()} />
      {/if}
    </section>
  </div>
{/if}

<input
  bind:this={picker}
  type="file"
  multiple
  hidden
  onchange={(e) => {
    add(e.currentTarget.files);
    e.currentTarget.value = '';
  }} />
