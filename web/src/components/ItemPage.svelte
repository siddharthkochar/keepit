<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { del, post } from '../lib/api';
  import { editorFor } from '../lib/editor.svelte';
  import { date } from '../lib/format';
  import { cardTitle } from '../lib/layout';
  import { list, place, privateList } from '../lib/list.svelte';
  import type { Field } from '../lib/merge';
  import { privacy } from '../lib/private.svelte';
  import { go, session } from '../lib/session.svelte';
  import { Sharing } from '../lib/share.svelte';
  import { names } from '../lib/shared.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { menu, shareBox, type Entry } from '../lib/ui.svelte';
  import { uploads } from '../lib/uploads.svelte';
  import { webLink } from '../lib/url';
  import AskBox from './AskBox.svelte';
  import Icon from './Icon.svelte';
  import Markdown from './Markdown.svelte';
  import MediaStage from './MediaStage.svelte';
  import MediaStrip from './MediaStrip.svelte';
  import TagsEditor from './TagsEditor.svelte';
  import type { Job } from '../lib/types';

  let { id }: { id: string } = $props();

  // The page is made again for every item (see App), so `id` does not change.
  // svelte-ignore state_referenced_locally
  const editor = editorFor(id, session.user!.id, place);
  // Kept as a plain value: an Undo pressed after leaving the page still needs it.
  const itemId = editor.id;
  const item = $derived(editor.item);
  const media = $derived(editor.media);
  const waiting = $derived(uploads.forItem(editor.id));
  let selected = $state('');
  const current = $derived(media.find((m) => m.id === selected) ?? media[0]);
  const hasMedia = $derived(media.length > 0);
  // With a finger, nothing is changed by a tap until Edit is pressed.
  const touch = matchMedia('(pointer: coarse)').matches;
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

  let share = $state.raw<Sharing | null>(null);
  /** Changes when something else has to be shared. */
  const shared = $derived.by(() => {
    if (!item || item.trashedAt) return null;
    if (current) return current.id;
    return item.url ? `${item.url}\n${item.title}` : `${item.title}\n${item.text}`;
  });
  $effect(() => {
    if (shared === null) return;
    const made = untrack(() => new Sharing(editor.item!, current));
    share = made;
    return () => {
      made.stop();
      share = null;
    };
  });

  onMount(() => {
    window.scrollTo(0, 0);
    void editor.load();
    return () => {
      if (editor.dirty) void editor.save();
    };
  });

  const back = () => go(editor.item?.hidden && privacy.unlocked ? '#/private' : '#/');

  async function mark(on: boolean) {
    const failed = await privacy.mark([{ id: itemId }], on);
    if (on && !failed.length) go('#/');
  }

  async function remove() {
    try {
      await editor.after(() => del(`/items/${encodeURIComponent(itemId)}`));
    } catch (e) {
      toasts.show(`Not deleted. ${(e as Error).message}`);
      return;
    }
    const gone = editor.item;
    list.remove(itemId);
    privateList.remove(itemId);
    back();
    toasts.show('Moved to Trash', 'Undo', async () => {
      try {
        await post(`/items/${encodeURIComponent(itemId)}/restore`);
        await editor.load();
        if (editor.item) {
          list.put(editor.item);
          privateList.put(editor.item);
        }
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

  function more(e: MouseEvent) {
    const entries = (): Entry[] => {
      const out: Entry[] = [];
      if (current) out.push({ label: 'Download', icon: 'download', href: `${current.url}?download=1`, download: current.name });
      if (original) out.push({ label: 'Fetch again', icon: 'refresh', disabled: fetching, run: () => void fetchAgain() });
      const hidden = !!item?.hidden;
      if (item && !hidden) out.push({ label: 'Share with...', icon: 'people', run: () => (shareBox.target = { id: itemId, title: cardTitle(item) }) });
      out.push({ label: hidden ? 'Make visible' : 'Make private', icon: hidden ? 'unlock' : 'lock', run: () => void mark(!hidden) });
      out.push({ label: 'Delete', icon: 'trash', danger: true, run: () => void remove() });
      return out;
    };
    menu.show({ anchor: e.currentTarget as HTMLElement, label: item ? cardTitle(item) : 'Item', entries });
  }

  function add(files: FileList | File[] | null | undefined) {
    if (files?.length && editor.item && !editor.item.trashedAt) uploads.add(itemId, [...files]);
  }

  const hasFiles = (e: DragEvent) => e.dataTransfer?.types.includes('Files') ?? false;
  /** A dialog on top takes what is dropped or pasted, not this item. */
  const covered = () => !!document.querySelector('dialog[open]');

  function dragover(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dropping = !covered();
  }

  function drop(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dropping = false;
    if (!covered()) add(e.dataTransfer?.files);
  }

  function paste(e: ClipboardEvent) {
    const files = e.clipboardData?.files;
    if (!files?.length || (e.target as HTMLElement).id === 'q' || covered()) return;
    e.preventDefault();
    add(files);
  }

  function titleKey(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      startEditing();
    }
  }

  function startEditing(focus = true) {
    if (!editor.item || editor.item.trashedAt) return;
    editing = true;
    if (!focus) return;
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

<div class={['item-page', { one: item && !hasMedia }]}>
  <div class="actions">
    <button class="btn quiet" title="Back" onclick={back}><Icon name="back" /><span class="label">Back</span></button>
    <span class="sp"></span>
    {#if item && !item.trashedAt}
      {#if share?.possible}
        <button class="btn" title="Share" disabled={!share.data} onclick={() => share?.send()}>
          <Icon name="share" /><span class="label">{share.data ? 'Share' : 'Preparing...'}</span>
        </button>
      {/if}
      {#if original}
        <a class="btn" title="Open original" href={original} target="_blank" rel="noopener noreferrer"><Icon name="external" /><span class="label">Open original</span></a>
      {/if}
      <button class="btn" title={editing ? 'Done' : 'Edit'} onclick={() => (editing ? (editing = false) : startEditing(!touch))}>
        <Icon name={editing ? 'check' : 'edit'} /><span class="label">{editing ? 'Done' : 'Edit'}</span>
      </button>
      <button class="btn icon-only" aria-label="More" title="More" aria-haspopup="menu" onclick={more}><Icon name="more" /></button>
    {/if}
  </div>

  {#if editor.gone}
    <div class="empty"><p>This item is no longer here.</p><button class="btn" onclick={back}>Back to the list</button></div>
  {:else if !item}
    {#if editor.loadError}
      <div class="empty"><p>{editor.loadError}</p><button class="btn" onclick={() => editor.load()}>Try again</button></div>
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
      <div class="alert">
        {#each failed as j (j.part)}<div>{j.message || `The ${partNames[j.part]} could not be saved.`}</div>{/each}
        <button class="btn" disabled={fetching} onclick={() => fetchAgain(failed.map((j) => j.part))}>Try again</button>
      </div>
    {/if}
    {#if item.needsBrowser}
      <div class="alert">
        This site does not let KeepIt read the page. Open the original page in your browser, then click your <b>Save to KeepIt</b> bookmark.
        To add that bookmark, open Settings and drag the button to your bookmarks bar.
      </div>
    {/if}

    <div class={['item', { drop: dropping }]}>
      {#if current}
        <section>
          <MediaStage {current} {media} />
          <MediaStrip {editor} {media} {waiting} {editing} selected={current.id} onselect={(m) => (selected = m)} onadd={() => picker?.click()} />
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
            readonly={!!item.trashedAt || (touch && !editing)}
            value={editor.value('title')}
            onfocus={() => editor.focus('title')}
            onblur={() => editor.blur('title')}
            oninput={(e) => typed('title', e)}
            onkeydown={titleKey}
            {@attach grow(editor.value('title'))}></textarea>
        </h1>
        <div class="info">
          <span>{where}</span>
          {#if date(item.created)}<span>{date(item.created)}</span>{/if}
          {#if item.sharedWith?.length}<span class="with"><Icon name="people" />Shared with {names(item.sharedWith)}</span>{/if}
          <span class={['saved', { on: editor.status !== 'idle' || editor.dirty, bad: editor.status === 'failed' }]} role="status">
            {#if editor.status === 'saving'}Saving...
            {:else if editor.status === 'failed'}Not saved. {editor.error}
              {#if !editor.conflicts.length}<button class="btn" onclick={() => editor.save()}>Try again</button>{/if}
            {:else if editor.dirty}Not saved yet
            {:else if editor.status === 'saved'}Saved{/if}
          </span>
        </div>
        {#each item.ask ?? [] as ask (ask.tag)}<AskBox id={itemId} {ask} tag />{/each}
        {#if running.length}
          <div class="still">
            Still saving: {running.map((j) => partNames[j.part] + (j.state === 'running' && j.progress ? ` ${Math.round(j.progress * 100)}%` : '')).join(', ')}
          </div>
        {/if}

        {#each editor.conflicts as field (field)}
          <div class="clash" role="group" aria-label="Two versions of the {field}">
            <strong>The {field} was changed somewhere else while you were writing.</strong>
            <small>Your version</small>
            <div class="side-by">{editor.draft[field]?.value}</div>
            <small>The other version</small>
            <div class="side-by">{item[field]}</div>
            <button class="btn" onclick={() => editor.keepMine(field)}>Keep mine</button>
            <button class="btn" onclick={() => editor.useTheirs(field)}>Use the other one</button>
          </div>
        {/each}

        <TagsEditor {editor} />

        {#if editing && !item.trashedAt}
          <textarea
            bind:this={body}
            class="body field"
            rows="6"
            aria-label="Text"
            placeholder="Write something..."
            value={editor.value('text')}
            onfocus={() => editor.focus('text')}
            onblur={() => editor.blur('text')}
            oninput={(e) => typed('text', e)}
            onkeydown={(e) => {
              if (e.key !== 'Escape') return;
              e.stopPropagation();
              body?.blur();
              editing = false;
            }}
            {@attach grow(editor.value('text'))}></textarea>
        {:else}
          <Markdown source={editor.value('text')} empty={touch ? 'No text yet.' : 'Write something...'} onedit={startEditing} />
        {/if}

        {#if !current}
          <MediaStrip {editor} {media} {waiting} {editing} selected="" onselect={(m) => (selected = m)} onadd={() => picker?.click()} />
        {/if}
      </section>
    </div>
  {/if}
</div>

<input
  bind:this={picker}
  type="file"
  multiple
  hidden
  onchange={(e) => {
    add(e.currentTarget.files);
    e.currentTarget.value = '';
  }} />
