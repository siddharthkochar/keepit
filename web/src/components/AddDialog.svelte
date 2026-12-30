<script lang="ts">
  import { onMount } from 'svelte';
  import { post } from '../lib/api';
  import { list } from '../lib/list.svelte';
  import { go, openItem, session } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { addBox } from '../lib/ui.svelte';
  import { uploads } from '../lib/uploads.svelte';
  import { isUrl } from '../lib/url';
  import Icon from './Icon.svelte';
  import type { Item } from '../lib/types';

  const TITLE = 120;

  let dialog: HTMLDialogElement;
  let area: HTMLTextAreaElement;
  let picker: HTMLInputElement;
  let sending = $state(false);
  let error = $state('');

  onMount(() => {
    dialog.showModal();
    area.focus();
    area.setSelectionRange(area.value.length, area.value.length);
  });

  /** A short first line is the title. Nothing typed is left out. */
  function note(typed: string) {
    const [first, ...rest] = typed.split('\n');
    if (first.length > TITLE) return { title: '', text: typed };
    return { title: first.trim(), text: rest.join('\n').replace(/^(\s*\n)+/, '') };
  }

  async function create(fields: { title: string; text: string }): Promise<Item | null> {
    sending = true;
    error = '';
    const typed = addBox.text;
    try {
      const item = await post<Item>('/items', { ...fields, tags: [] });
      list.apply(item);
      session.again = '';
      if (addBox.text === typed) addBox.text = '';
      return item;
    } catch (e) {
      error = `Not saved. ${(e as Error).message}`;
      return null;
    } finally {
      sending = false;
    }
  }

  async function save(e?: Event) {
    e?.preventDefault();
    const typed = addBox.text.trim();
    if (!typed || sending) return;
    if (isUrl(typed)) {
      addBox.text = '';
      dialog.close();
      go('#/');
      void list.save(typed);
      return;
    }
    const item = await create(note(typed));
    if (!item) return;
    dialog.close();
    toasts.show('Note saved', 'Open it', () => openItem(item.id));
  }

  async function files(chosen: FileList | null) {
    if (!chosen?.length || sending) return;
    const all = [...chosen];
    const typed = addBox.text.trim();
    const item = await create(typed ? note(typed) : { title: all[0].name, text: '' });
    if (!item) return;
    uploads.add(item.id, all);
    dialog.close();
    openItem(item.id);
  }

  function key(e: KeyboardEvent) {
    // A lone link needs no new line.
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey || (!e.shiftKey && isUrl(addBox.text)))) void save(e);
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<dialog bind:this={dialog} class="box sheet" aria-labelledby="add-title" onclose={() => (addBox.open = false)} onclick={(e) => e.target === dialog && dialog.close()}>
  <form onsubmit={save}>
    <div class="box-head">
      <h2 id="add-title">Add</h2>
      <button type="button" class="btn quiet icon-only" aria-label="Close" title="Close" onclick={() => dialog.close()}><Icon name="close" /></button>
    </div>
    <textarea
      bind:this={area}
      bind:value={addBox.text}
      class="input"
      rows="5"
      aria-label="Paste a link or write a note"
      placeholder="Paste a link or write a note"
      readonly={sending}
      onkeydown={key}></textarea>
    {#if error}<p class="problem" role="alert">{error}</p>{/if}
    <div class="box-foot">
      <button type="button" class="btn" disabled={sending} onclick={() => picker.click()}><Icon name="file" />Add files</button>
      <span class="sp"></span>
      <button class="btn main" disabled={sending || !addBox.text.trim()}>{sending ? 'Saving...' : 'Save'}</button>
    </div>
  </form>
  <input
    bind:this={picker}
    type="file"
    multiple
    hidden
    onchange={(e) => {
      void files(e.currentTarget.files);
      e.currentTarget.value = '';
    }} />
</dialog>
