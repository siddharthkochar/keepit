<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { get, post } from '../lib/api';
  import { go, session } from '../lib/session.svelte';
  import type { User } from '../lib/types';

  let { mode, code = '' }: { mode: 'setup' | 'login' | 'invite'; code?: string } = $props();

  const texts = {
    setup: ['Welcome to KeepIt', 'Make the first account. This account manages this copy of KeepIt.', 'Make account'],
    login: ['Sign in to KeepIt', '', 'Sign in'],
    invite: ['You are invited to KeepIt', 'Choose a name and a password for your account.', 'Make account'],
  };

  let name = $state('');
  let password = $state('');
  let error = $state('');
  let sending = $state(false);
  let invalid = $state('');
  const signedIn = $derived(mode === 'invite' && session.screen === 'app' && session.user);

  onMount(() => {
    if (mode === 'invite')
      get(`/invites/${encodeURIComponent(untrack(() => code))}`).catch((e) => (invalid = e.message || 'This invite link does not work.'));
  });

  async function send(e: SubmitEvent) {
    e.preventDefault();
    sending = true;
    error = '';
    const path = mode === 'setup' ? '/setup' : mode === 'login' ? '/login' : `/invites/${encodeURIComponent(code)}`;
    try {
      const user = await post<User>(path, { name: name.trim(), password });
      password = '';
      await session.signedIn(user);
      if (mode === 'invite') go('#/');
    } catch (err) {
      error = (err as Error).message;
    } finally {
      sending = false;
    }
  }
</script>

<div class="door">
  <h1>{texts[mode][0]}</h1>
  {#if invalid}
    <p class="problem">{invalid}</p>
    <p><a href="#/">Go to KeepIt</a></p>
  {:else if signedIn}
    <p>You are signed in as {signedIn.name}. Sign out first to use this invite.</p>
    <p class="buttons"><button class="btn" onclick={() => session.signOut().then(() => go(`#/invite/${encodeURIComponent(code)}`))}>Sign out</button> <a href="#/">Back</a></p>
  {:else}
    {#if texts[mode][1]}<p class="fine">{texts[mode][1]}</p>{/if}
    {#if session.notice}<p class="problem" role="status">{session.notice}</p>{/if}
    <form class="form" onsubmit={send}>
      <label>Name <input name="name" autocomplete="username" autocapitalize="none" required bind:value={name} /></label>
      <label>Password <input name="password" type="password" autocomplete={mode === 'login' ? 'current-password' : 'new-password'} required bind:value={password} /></label>
      {#if error}<p class="problem" role="alert">{error}</p>{/if}
      <button class="btn main" disabled={sending}>{texts[mode][2]}</button>
    </form>
  {/if}
</div>
