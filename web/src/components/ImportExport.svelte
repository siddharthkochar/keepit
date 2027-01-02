<script lang="ts">
  import { onMount } from 'svelte';
  import { BASE, get, request } from '../lib/api';
  import { privacy } from '../lib/private.svelte';

  interface Status {
    state: 'idle' | 'running' | 'done' | 'failed';
    total: number;
    done: number;
    added: number;
    existing: number;
    skipped: number;
    failed: number;
    message: string;
    problems: { name: string; reason: string }[];
  }

  /** room is how many bytes the account may still store. */
  let { room = Infinity }: { room?: number } = $props();

  let status = $state.raw<Status | null>(null);
  let videos = $state(false);
  let sending = $state(false);
  let error = $state('');
  let picker: HTMLInputElement;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let gone = false;

  const busy = $derived(sending || status?.state === 'running');

  onMount(() => () => {
    gone = true;
    clearTimeout(timer);
  });

  /** Asks how far the import is, again and again while it runs. */
  async function poll() {
    clearTimeout(timer);
    try {
      status = await get<Status>('/import');
    } catch {
      // asked again below if an import was running
    }
    clearTimeout(timer);
    if (!gone && status?.state === 'running') timer = setTimeout(() => void poll(), 1000);
  }

  // Asked when the screen opens, and again after the PIN, which decides what may be named.
  $effect(() => {
    void privacy.unlocked;
    void poll();
  });

  async function send() {
    const file = picker.files?.[0];
    picker.value = '';
    if (!file) return;
    error = '';
    if (file.size > room) {
      error = 'This file is bigger than the space you have left.';
      return;
    }
    sending = true;
    try {
      status = await request<Status>('POST', `/import?video=${videos ? 1 : 0}`, { raw: file });
      void poll();
    } catch (e) {
      error = (e as Error).message;
    }
    sending = false;
  }
</script>

<section class="group" id="import-export">
  <h2>Import and export</h2>
  <div class="panel">
    <div class="row">
      <div>Import<small>Google Keep (.zip) or Raindrop (.csv)</small></div>
      <button class="btn" disabled={busy} onclick={() => picker.click()}>Choose file</button>
      <input type="file" accept=".zip,.csv" aria-label="File to import" hidden bind:this={picker} onchange={send} />
    </div>
    <div class="form">
      <label class="check"><input type="checkbox" bind:checked={videos} disabled={busy} /> Also download videos (Raindrop links)</label>
      {#if error}<p class="problem" role="alert">{error}</p>{/if}
      {#if sending}
        <p class="fine" role="status">Sending the file. Stay on this page.</p>
      {:else if status?.state === 'running'}
        <p class="fine" role="status">{status.total ? `Importing ${status.done} of ${status.total}` : 'Reading the file'}...</p>
        {#if status.total}<progress max={status.total} value={status.done}></progress>{/if}
      {:else if status && status.state !== 'idle'}
        {#if status.state === 'failed'}<p class="problem" role="alert">{status.message}</p>{/if}
        {#if status.state === 'done' || status.done}
          <p class="fine" role="status">Added {status.added}, already there {status.existing}, skipped {status.skipped}, failed {status.failed}.</p>
        {/if}
        {#if status.problems.length}
          <ul class="plain">
            {#each status.problems as p, i (i)}<li><span>{p.name}<small>{p.reason}</small></span></li>{/each}
          </ul>
        {/if}
      {/if}
    </div>
    <div class="row">
      <div>Export<small>A .zip with your items and a bookmarks file. Trash is left out.</small></div>
      <a class="btn" href="{BASE}/export" download>Download</a>
    </div>
    {#if privacy.pinSet}
      <div class="form">
        <p class="fine">
          {#if privacy.unlocked}
            Your private items are included.
          {:else}
            Private items are left out. To include them, <a href="#/private">open Private</a> with your PIN first.
          {/if}
        </p>
      </div>
    {/if}
  </div>
</section>
