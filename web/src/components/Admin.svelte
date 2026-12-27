<script lang="ts">
  import { onMount } from 'svelte';
  import { get, patch, post } from '../lib/api';
  import { date, size } from '../lib/format';
  import { session } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';

  interface Tagger {
    provider: 'off' | 'gemini' | 'openai';
    baseUrl: string;
    model: string;
    keySet: boolean;
  }
  interface Person {
    id: string;
    name: string;
    admin: boolean;
    disabled?: boolean;
    storageLimit: number;
    storageUsed?: number;
  }
  interface Plugin {
    name: string;
    version: string;
    lastCheck?: string;
    checked?: string;
  }

  const GB = 1e9;
  const providers = { off: 'Off', gemini: 'Gemini', openai: 'Other compatible service' };
  let open = $state<'' | 'tags' | 'video' | 'people' | 'downloaders'>('');
  let tagger = $state<Tagger | null>(null);
  let savedProvider = $state<Tagger['provider']>('off');
  let key = $state('');
  let video = $state<{ maxHeight: number; maxMB: number } | null>(null);
  let people = $state<Person[]>([]);
  let plugins = $state.raw<Plugin[]>([]);
  let invite = $state.raw<{ url: string; expires: string } | null>(null);
  let working = $state('');
  let error = $state('');

  const heights = $derived([...new Set([480, 720, 1080, video?.maxHeight ?? 720])].sort((a, b) => a - b));

  function useSettings(s: any) {
    tagger = { provider: 'off', baseUrl: '', model: '', keySet: false, ...s?.tagger };
    savedProvider = tagger!.provider;
    video = { maxHeight: 720, maxMB: 500, ...s?.video };
  }

  async function run(what: string, work: () => Promise<unknown>) {
    working = what;
    error = '';
    try {
      await work();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      working = '';
    }
  }

  onMount(() => {
    void run('load', async () => {
      useSettings(await get('/settings'));
      people = (await get<Person[]>('/users')) ?? [];
      plugins = (await get<Plugin[]>('/plugins')) ?? [];
    });
  });

  const toggle = (what: typeof open) => (open = open === what ? '' : what);

  function saveTagger(e: SubmitEvent) {
    e.preventDefault();
    const t = tagger!;
    const body: Record<string, unknown> = { provider: t.provider, baseUrl: t.baseUrl.trim(), model: t.model.trim() };
    if (key) body.key = key;
    void run('tagger', async () => {
      await patch('/settings', { tagger: body });
      key = '';
      useSettings(await get('/settings'));
      toasts.show('Saved');
    });
  }

  function saveVideo(e: SubmitEvent) {
    e.preventDefault();
    void run('video', async () => {
      await patch('/settings', { video: { maxHeight: Number(video!.maxHeight), maxMB: Number(video!.maxMB) } });
      toasts.show('Saved');
    });
  }

  function changePerson(p: Person, change: Partial<Person>) {
    void run('people', async () => {
      await patch(`/users/${encodeURIComponent(p.id)}`, change);
      people = (await get<Person[]>('/users')) ?? [];
      toasts.show('Saved');
    });
  }

  function makeInvite() {
    void run('invite', async () => {
      const made = await post<{ code: string; url: string; expires: string }>('/invites');
      const url = made.url ? new URL(made.url, location.origin).href : `${location.origin}/#/invite/${made.code}`;
      invite = { url, expires: made.expires };
    });
  }

  function update() {
    void run('update', async () => {
      await post('/plugins/update');
      plugins = (await get<Plugin[]>('/plugins')) ?? [];
      toasts.show('Checked for new versions');
    });
  }

  function rescan() {
    void run('rescan', async () => {
      await post('/rescan');
      toasts.show('Rescan done');
    });
  }
</script>

{#if error}<p class="problem" role="alert">{error}</p>{/if}

<div class="row">
  <div>Automatic tags<small>{savedProvider === 'off' ? 'Off' : `On, using ${providers[savedProvider]}`}</small></div>
  <button class="btn" aria-expanded={open === 'tags'} onclick={() => toggle('tags')}>Change</button>
</div>
{#if open === 'tags' && tagger}
  <form class="form" onsubmit={saveTagger}>
    <p class="fine">When this is on, the text of each new item and one of its pictures are sent to the service you choose.</p>
    <label>
      Service
      <select bind:value={tagger.provider}>
        {#each Object.entries(providers) as [value, label] (value)}<option {value}>{label}</option>{/each}
      </select>
    </label>
    {#if tagger.provider !== 'off'}
      {#if tagger.provider === 'openai'}<label>Address of the service <input type="url" bind:value={tagger.baseUrl} placeholder="https://example.com/v1" /></label>{/if}
      <label>Model <input bind:value={tagger.model} autocapitalize="none" /></label>
      <label>Key <input type="password" autocomplete="off" bind:value={key} placeholder={tagger.keySet ? 'A key is saved. Type to replace it.' : ''} /></label>
    {/if}
    <div class="buttons"><button class="btn main" disabled={!!working}>Save</button></div>
  </form>
{/if}

<div class="row">
  <div>Video quality<small>{video ? `Up to ${video.maxHeight}p, ${video.maxMB} MB each` : ''}</small></div>
  <button class="btn" aria-expanded={open === 'video'} onclick={() => toggle('video')}>Change</button>
</div>
{#if open === 'video' && video}
  <form class="form" onsubmit={saveVideo}>
    <label>
      Highest quality
      <select bind:value={video.maxHeight}>
        {#each heights as h (h)}<option value={h}>{h}p</option>{/each}
      </select>
    </label>
    <label>Largest size of one video, in MB <input type="number" min="1" bind:value={video.maxMB} /></label>
    <div class="buttons"><button class="btn main" disabled={!!working}>Save</button></div>
  </form>
{/if}

<div class="row">
  <div>People<small>Invite someone to use this copy</small></div>
  <button class="btn" aria-expanded={open === 'people'} onclick={() => toggle('people')}>Manage</button>
</div>
{#if open === 'people'}
  <ul class="plain">
    {#each people as p (p.id)}
      <li>
        <span>{p.name}{#if p.admin}{' '}(manages this copy){/if}{#if p.disabled}{' '}(turned off){/if}
          <small>{p.storageUsed !== undefined ? `${size(p.storageUsed)} used` : ''}</small></span>
        <span class="buttons">
          <label class="fine">Limit in GB
            <input
              class="input"
              style="width:90px"
              type="number"
              min="0"
              step="any"
              value={p.storageLimit ? p.storageLimit / GB : ''}
              placeholder="none"
              onchange={(e) => changePerson(p, { storageLimit: Math.round(Number(e.currentTarget.value || 0) * GB) })} />
          </label>
          {#if p.id !== session.user?.id}
            <button class="btn" onclick={() => changePerson(p, { disabled: !p.disabled })}>{p.disabled ? 'Turn on' : 'Turn off'}</button>
          {/if}
        </span>
      </li>
    {/each}
  </ul>
  <div class="form">
    <div class="buttons"><button class="btn" disabled={!!working} onclick={makeInvite}>Invite someone</button></div>
    {#if invite}
      <p class="fine">Send this link to the person{date(invite.expires) ? `. It works until ${date(invite.expires)}` : ''}.</p>
      <code class="secret">{invite.url}</code>
    {/if}
  </div>
{/if}

<div class="row">
  <div>Downloaders<small>The tools that fetch video and pictures</small></div>
  <button class="btn" aria-expanded={open === 'downloaders'} onclick={() => toggle('downloaders')}>Show</button>
</div>
{#if open === 'downloaders'}
  <ul class="plain">
    {#each plugins as p (p.name)}
      <li>
        <span>{p.name}<small>{date(p.lastCheck ?? p.checked ?? '') ? `checked ${date(p.lastCheck ?? p.checked ?? '')}` : ''}</small></span>
        <span class="fine">{p.version}</span>
      </li>
    {/each}
  </ul>
  <div class="form"><div class="buttons"><button class="btn" disabled={!!working} onclick={update}>{working === 'update' ? 'Updating...' : 'Update now'}</button></div></div>
{/if}

<div class="row">
  <div>Rescan<small>Read changes made to the files outside KeepIt</small></div>
  <button class="btn" disabled={!!working} onclick={rescan}>{working === 'rescan' ? 'Working...' : 'Rescan'}</button>
</div>
