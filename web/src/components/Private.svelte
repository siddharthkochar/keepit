<script lang="ts">
  import { onMount } from 'svelte';
  import { privateList } from '../lib/list.svelte';
  import { privacy } from '../lib/private.svelte';
  import { openItem } from '../lib/session.svelte';
  import { menu } from '../lib/ui.svelte';
  import Grid from './Grid.svelte';
  import Icon from './Icon.svelte';
  import PinForm from './PinForm.svelte';

  let pin = $state('');
  let error = $state('');
  let sending = $state(false);
  let find = $state(privateList.q);

  onMount(() => {
    if (!privacy.unlocked) window.scrollTo(0, 0);
  });

  async function unlock(e: SubmitEvent) {
    e.preventDefault();
    sending = true;
    error = '';
    try {
      await privacy.unlock(pin);
      find = '';
    } catch (err) {
      error = (err as Error).message;
    } finally {
      pin = '';
      sending = false;
    }
  }

  function tagMenu(e: MouseEvent, tag: string) {
    menu.show({
      anchor: e.currentTarget as HTMLElement,
      label: `#${tag}`,
      entries: () => [
        { label: 'Show its items', icon: 'items', run: () => privateList.setFilter('all', tag) },
        { label: 'Make tag visible', icon: 'unlock', run: () => void privacy.markTag(tag, false) },
      ],
    });
  }
</script>

{#if privacy.unlocked}
  <div class="private-bar">
    <input class="input" type="search" placeholder="Search private items" aria-label="Search private items" autocomplete="off" bind:value={find} oninput={() => privateList.search(find.trim())} />
    <button class="btn" onclick={() => privacy.lock()}><Icon name="lock" />Lock</button>
  </div>
  {#if privacy.tags.length}
    <div class="private-tags" role="group" aria-label="Private tags">
      <span class="fine">Private tags:</span>
      {#each privacy.tags as tag (tag)}<button class="chip" aria-haspopup="menu" onclick={(e) => tagMenu(e, tag)}>#{tag}</button>{/each}
    </div>
  {/if}
  <Grid from={privateList} onopen={(c) => openItem(c.id)} />
{:else if privacy.loaded}
  <div class="column-page">
    <div class="heading"><h1>Private</h1></div>
    {#if privacy.pinSet}
      <form class="form" onsubmit={unlock}>
        <!-- svelte-ignore a11y_autofocus -->
        <label>PIN <input type="password" inputmode="numeric" autocomplete="off" required autofocus bind:value={pin} /></label>
        {#if error}<p class="problem" role="alert">{error}</p>{/if}
        <div class="buttons"><button class="btn main" disabled={sending}>Open</button></div>
      </form>
      <p class="fine">It locks by itself after 15 minutes without use. Forgot the PIN? Set a new one in Settings with your password.</p>
    {:else}
      <p class="fine">Private items and tags are left out of your lists, search and tags. This page opens only with your PIN.</p>
      <PinForm />
    {/if}
  </div>
{:else}
  <p class="loading">Loading...</p>
{/if}
