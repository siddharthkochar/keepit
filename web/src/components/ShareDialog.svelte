<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { get, request } from '../lib/api';
  import { openEditor } from '../lib/editor.svelte';
  import { list } from '../lib/list.svelte';
  import { session } from '../lib/session.svelte';
  import { names, took } from '../lib/shared.svelte';
  import { shareBox } from '../lib/ui.svelte';
  import type { Item, Person, TagShare } from '../lib/types';

  let { target }: { target: { id: string; title: string } | { tag: string } } = $props();

  // The dialog is made again for every target (see App).
  const what = untrack(() => target);
  const tag = 'tag' in what ? what.tag : '';
  const id = 'id' in what ? what.id : '';
  const tagPath = `/tag-shares/${encodeURIComponent(tag)}`;

  let dialog: HTMLDialogElement;
  let people = $state.raw<Person[] | null>(null);
  let chosen = $state.raw<string[]>([]);
  let preview = $state.raw<TagShare | null>(null);
  /** The waiting posts that were ticked or unticked by hand. */
  let picks = $state<Record<string, boolean>>({});
  let error = $state('');
  let adding = $state(false);
  let queue = Promise.resolve();

  const ticked = (w: TagShare['waiting'][number]) => picks[w.id] ?? !w.no;
  const picked = $derived(preview?.waiting.filter(ticked) ?? []);
  /** Seen by them although not ticked here: through a tag. */
  const item = $derived(id ? (openEditor(id)?.item ?? list.cards.find((c) => c.id === id)) : undefined);
  const through = $derived.by(() => {
    const direct = (people ?? []).filter((p) => chosen.includes(p.id)).map((p) => p.name);
    return (item?.sharedWith ?? []).filter((n) => !direct.includes(n));
  });

  const posts = (n: number) => `${n} ${n === 1 ? 'post' : 'posts'}`;
  const sharedLine = $derived.by(() => {
    const n = preview?.shared.length ?? 0;
    if (!n) return chosen.length ? 'No posts are shared now' : 'No posts will be shared yet';
    if (!chosen.length) return `${posts(n)} will be shared`;
    return `${posts(n)} ${n === 1 ? 'is' : 'are'} shared now`;
  });
  const waitingLine = $derived.by(() => {
    const n = preview?.waiting.length ?? 0;
    return `${posts(n)} ${n === 1 ? 'waits' : 'wait'}, because KeepIt added the tag or the tag is older than this version`;
  });

  async function load() {
    try {
      const all = await get<Person[]>('/people');
      if (tag) {
        preview = await get<TagShare>(tagPath);
        chosen = preview.people.map((p) => p.id);
      } else chosen = (await get<{ people: Person[] }>(`/items/${encodeURIComponent(id)}/shares`)).people.map((p) => p.id);
      people = all;
    } catch (e) {
      error = (e as Error).message;
    }
  }

  onMount(() => {
    dialog.showModal();
    void load();
  });

  /** One change after the other, so the answers cannot pass each other. */
  function toggle(person: Person, box: HTMLInputElement) {
    const on = box.checked;
    queue = queue.then(async () => {
      error = '';
      const method = on ? 'PUT' : 'DELETE';
      try {
        if (tag) {
          const answer = await request<{ people: Person[] }>(method, `/tag-shares/${encodeURIComponent(person.id)}/${encodeURIComponent(tag)}`);
          chosen = answer.people.map((p) => p.id);
          preview = await get<TagShare>(tagPath);
          void list.reload(true);
        } else {
          took(await request<Item>(method, `/items/${encodeURIComponent(id)}/shares/${encodeURIComponent(person.id)}`));
          chosen = on ? [...chosen, person.id] : chosen.filter((p) => p !== person.id);
        }
      } catch (e) {
        error = (e as Error).message;
        box.checked = chosen.includes(person.id);
      }
    });
  }

  async function shareWaiting() {
    adding = true;
    error = '';
    try {
      preview = await request<TagShare>('POST', tagPath, { body: { ids: picked.map((w) => w.id) } });
      picks = {};
      void list.reload(true);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      adding = false;
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<dialog bind:this={dialog} class="box sheet" aria-labelledby="share-title" onclose={() => (shareBox.target = null)} onclick={(e) => e.target === dialog && dialog.close()}>
  <div class="box-body">
    <h2 id="share-title">Share with...</h2>
    <p class="fine subject">{'tag' in what ? `#${what.tag}` : what.title}</p>
    {#if error}<p class="problem" role="alert">{error}</p>{/if}

    {#if !people}
      {#if !error}<p class="fine">Loading...</p>{/if}
    {:else if !people.length}
      <p>Nobody else has an account on this server.</p>
      {#if session.user?.admin}<p><a href="#/settings" onclick={() => dialog.close()}>Invite someone in Settings</a></p>{/if}
    {:else}
      <div role="group" aria-label="People">
        {#each people as p (p.id)}
          <label class="pick"><input type="checkbox" checked={chosen.includes(p.id)} onchange={(e) => toggle(p, e.currentTarget)} /><span>{p.name}</span></label>
        {/each}
      </div>
      <p class="fine">They can look, not change.{#if tag}{' '}Posts you give this tag later are shared too.{/if}</p>
      {#if through.length}<p class="fine">{names(through)} {through.length === 1 ? 'sees' : 'see'} it because of a tag.</p>{/if}

      {#if preview}
        <h3>{sharedLine}</h3>
        {#if preview.shared.length}
          <ul class="titles" aria-label="Shared posts">
            {#each preview.shared as s (s.id)}<li>{s.title}</li>{/each}
          </ul>
        {/if}
        {#if preview.waiting.length}
          <h3>{waitingLine}</h3>
          <ul class="titles" aria-label="Waiting posts">
            {#each preview.waiting as w (w.id)}
              <li>
                <label class="pick">
                  <input type="checkbox" checked={ticked(w)} onchange={(e) => (picks[w.id] = e.currentTarget.checked)} />
                  <span>{w.title}{#if w.no}{' '}<small>you said No</small>{/if}</span>
                </label>
              </li>
            {/each}
          </ul>
          <div class="buttons">
            <button class="btn" disabled={adding || !chosen.length || !picked.length} onclick={shareWaiting}>Share these too</button>
            {#if !chosen.length}<span class="fine">Choose a person first.</span>{/if}
          </div>
        {/if}
      {/if}
    {/if}

    <div class="box-foot">
      <span class="sp"></span>
      <button class="btn main" onclick={() => dialog.close()}>Done</button>
    </div>
  </div>
</dialog>
