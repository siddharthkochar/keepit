<script lang="ts">
  import { list } from '../lib/list.svelte';
  import { session, openItem, go } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import Door from './Door.svelte';
  import Grid from './Grid.svelte';
  import Header from './Header.svelte';
  import ItemPage from './ItemPage.svelte';

  let settingsOpen = $state(false);
  let tagsOpen = $state(false);

  function shortcuts(e: KeyboardEvent) {
    if (session.screen !== 'app' || e.ctrlKey || e.metaKey || e.altKey) return;
    const t = e.target as HTMLElement;
    if (t.closest('input, textarea, select, dialog')) return;
    if (e.key === '/') {
      e.preventDefault();
      document.getElementById('q')?.focus();
    } else if (e.key === 'Escape' && session.route.name !== 'grid') go('#/');
  }

  $effect(() => {
    document.title = session.route.name === 'trash' ? 'Trash - KeepIt' : 'KeepIt';
  });
</script>

<svelte:window onkeydown={shortcuts} />

{#if session.route.name === 'invite' && session.screen !== 'wait'}
  <main><Door mode="invite" code={session.route.code} /></main>
{:else if session.screen === 'setup' || session.screen === 'login'}
  <main><Door mode={session.screen} /></main>
{:else if session.screen === 'app' && session.user}
  <Header onsettings={() => (settingsOpen = true)} ontags={() => (tagsOpen = true)} />
  <main>
    {#if session.offline}<p class="alert wide-gap" role="status">Cannot reach KeepIt. You see the last saved list.</p>{/if}
    {#if session.route.name === 'item'}
      {#key session.route.id}<ItemPage id={session.route.id} />{/key}
    {:else if session.route.name === 'trash'}
      {#await import('./Trash.svelte') then m}<m.default />{:catch}<p class="empty">This page could not be loaded.</p>{/await}
    {:else}
      <Grid onopen={(c) => openItem(c.id)} />
    {/if}
  </main>
  {#if settingsOpen}
    {#await import('./Settings.svelte') then m}<m.default onclose={() => (settingsOpen = false)} />{/await}
  {/if}
  {#if tagsOpen}
    {#await import('./TagsDialog.svelte') then m}<m.default onclose={() => (tagsOpen = false)} />{/await}
  {/if}
{/if}

<div class="toast" role="status" hidden={!toasts.current}>
  {#if toasts.current}
    <span>{toasts.current.message}</span>
    {#if toasts.current.action}
      <button
        onclick={() => {
          const action = toasts.current?.action;
          toasts.hide();
          action?.();
        }}>{toasts.current.label}</button>
    {/if}
  {/if}
</div>
