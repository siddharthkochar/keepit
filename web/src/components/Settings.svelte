<script lang="ts">
  import { onMount } from 'svelte';
  import { del, get, post } from '../lib/api';
  import { bookmarklet } from '../lib/bookmarklet';
  import { size } from '../lib/format';
  import { go, session } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import Admin from './Admin.svelte';
  import type { Me } from '../lib/types';

  let { onclose }: { onclose: () => void } = $props();

  let dialog: HTMLDialogElement;
  let me = $state.raw<Me | null>(null);
  let tokens = $state.raw<{ id: string; name: string; created?: string }[]>([]);
  let token = $state('');
  let tokenName = $state('');
  let oldPassword = $state('');
  let newPassword = $state('');
  let passwordError = $state('');
  let open = $state<'' | 'button' | 'password' | 'apps'>('');
  let theme = $state(localStorage.getItem('keepit.theme') || 'system');
  let error = $state('');

  const themes = [['system', 'System'], ['light', 'Light'], ['dark', 'Dark']];
  const link = $derived(me ? bookmarklet(location.origin, me.saveKey) : '');

  onMount(() => {
    dialog.showModal();
    void load();
  });

  async function load() {
    try {
      me = await get<Me>('/me');
      tokens = (await get('/me/tokens')) ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }

  function setTheme(value: string) {
    theme = value;
    (window as any).keepitTheme?.(value);
  }

  const toggle = (what: typeof open) => (open = open === what ? '' : what);

  async function replaceKey() {
    if (!confirm('The old button stops working. You will have to drag the new one to your bookmarks bar. Replace it?')) return;
    try {
      const { saveKey } = await post<{ saveKey: string }>('/me/savekey');
      me = { ...me!, saveKey };
      toasts.show('New button ready. Drag it to your bookmarks bar.');
    } catch (e) {
      toasts.show((e as Error).message);
    }
  }

  async function changePassword(e: SubmitEvent) {
    e.preventDefault();
    passwordError = '';
    try {
      await post('/me/password', { old: oldPassword, new: newPassword });
      oldPassword = newPassword = '';
      open = '';
      toasts.show('Password changed');
    } catch (err) {
      passwordError = (err as Error).message;
    }
  }

  async function newToken(e: SubmitEvent) {
    e.preventDefault();
    try {
      const made = await post<{ id: string; name: string; token: string }>('/me/tokens', { name: tokenName.trim() });
      token = made.token;
      tokenName = '';
      tokens = (await get('/me/tokens')) ?? [];
    } catch (err) {
      toasts.show((err as Error).message);
    }
  }

  async function removeToken(id: string, name: string) {
    if (!confirm(`Remove "${name}"? The app that uses it will be signed out.`)) return;
    try {
      await del(`/me/tokens/${encodeURIComponent(id)}`);
      tokens = tokens.filter((t) => t.id !== id);
      token = '';
    } catch (e) {
      toasts.show((e as Error).message);
    }
  }

  function trash() {
    dialog.close();
    go('#/trash');
  }

  async function signOut() {
    dialog.close();
    await session.signOut();
  }
</script>

<dialog id="settings" bind:this={dialog} {onclose} aria-labelledby="settings-title">
  <h2 id="settings-title">Settings</h2>
  {#if error}<p class="problem">{error}</p>{/if}

  <div class="row">
    <div>Theme</div>
    <div class="seg" role="group" aria-label="Theme">
      {#each themes as [value, label] (value)}<button class="chip" aria-pressed={theme === value} onclick={() => setTheme(value)}>{label}</button>{/each}
    </div>
  </div>

  <div class="row">
    <div>Save to KeepIt button<small>For pages KeepIt cannot read by itself</small></div>
    <button class="btn" aria-expanded={open === 'button'} onclick={() => toggle('button')}>Show</button>
  </div>
  {#if open === 'button' && me}
    <div class="form">
      <ol class="fine">
        <li>Show the bookmarks bar in your browser (Ctrl+Shift+B, or ⌘+Shift+B on a Mac).</li>
        <li>Drag the green button below to that bar.</li>
        <li>On a page you want to keep, click the bookmark.</li>
      </ol>
      <div class="buttons">
        <!-- A javascript: link on purpose: it is the bookmark. -->
        <a
          class="btn main drag"
          href={link}
          onclick={(e) => {
            e.preventDefault();
            toasts.show('Drag this button to your bookmarks bar. Do not click it here.');
          }}>Save to KeepIt</a>
        <button class="btn" onclick={replaceKey}>Replace key</button>
      </div>
      <p class="fine">The button holds your own key, which can only add pages. Use "Replace key" if someone else may have it.</p>
    </div>
  {/if}

  <div class="row">
    <div>Password<small>{me ? `Signed in as ${me.user.name}` : ''}</small></div>
    <button class="btn" aria-expanded={open === 'password'} onclick={() => toggle('password')}>Change</button>
  </div>
  {#if open === 'password'}
    <form class="form" onsubmit={changePassword}>
      <label>Current password <input type="password" autocomplete="current-password" required bind:value={oldPassword} /></label>
      <label>New password <input type="password" autocomplete="new-password" required bind:value={newPassword} /></label>
      {#if passwordError}<p class="problem" role="alert">{passwordError}</p>{/if}
      <div class="buttons"><button class="btn main">Save password</button></div>
    </form>
  {/if}

  <div class="row">
    <div>Apps<small>Keys that let other apps use your account</small></div>
    <button class="btn" aria-expanded={open === 'apps'} onclick={() => toggle('apps')}>Manage</button>
  </div>
  {#if open === 'apps'}
    <ul class="plain">
      {#each tokens as t (t.id)}
        <li><span>{t.name}</span> <button class="btn bad" onclick={() => removeToken(t.id, t.name)}>Remove</button></li>
      {/each}
    </ul>
    <form class="form" onsubmit={newToken}>
      <label>Name of the app <input required bind:value={tokenName} /></label>
      <div class="buttons"><button class="btn">Make a key</button></div>
      {#if token}
        <p class="fine">Copy this key now. It is shown only once.</p>
        <code class="secret">{token}</code>
      {/if}
    </form>
  {/if}

  <div class="row">
    <div>Storage<small>{me ? `${size(me.storageUsed)} used${me.storageLimit ? ` of ${size(me.storageLimit)}` : ''}` : 'Loading...'}</small></div>
  </div>

  <div class="row">
    <div>Trash<small>Kept for 30 days</small></div>
    <button class="btn" onclick={trash}>Open</button>
  </div>

  {#if session.user?.admin}<Admin />{/if}

  <div class="row">
    <button class="btn main" onclick={() => dialog.close()}>Done</button>
    <button class="btn" onclick={signOut}>Sign out</button>
  </div>
</dialog>
