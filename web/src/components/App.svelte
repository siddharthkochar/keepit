<script lang="ts">
  import { go, session, openItem } from '../lib/session.svelte';
  import { toasts } from '../lib/toast.svelte';
  import { addBox, menu, selection, shareBox, tagBox } from '../lib/ui.svelte';
  import AddDialog from './AddDialog.svelte';
  import BottomBar from './BottomBar.svelte';
  import Door from './Door.svelte';
  import Grid from './Grid.svelte';
  import Header from './Header.svelte';
  import ItemPage from './ItemPage.svelte';
  import Menu from './Menu.svelte';
  import ShareDialog from './ShareDialog.svelte';
  import Sidebar from './Sidebar.svelte';
  import TagDialog from './TagDialog.svelte';

  const titles = { private: 'Private', trash: 'Trash', tags: 'Tags', settings: 'Settings', shared: 'Shared' };
  /** A page of one item fills a phone's screen. */
  const onItem = $derived(session.route.name === 'item' || session.route.name === 'shared-item');
  const sharedId = $derived(session.route.name === 'shared-item' ? session.route.id : '');

  function shortcuts(e: KeyboardEvent) {
    if (session.screen !== 'app' || e.ctrlKey || e.metaKey || e.altKey) return;
    // An open menu or dialog has the keys.
    if ((e.target as HTMLElement).closest('input, textarea, select') || document.querySelector('dialog[open]')) return;
    if (e.key === '/') {
      e.preventDefault();
      document.getElementById('q')?.focus();
    } else if (e.key === 'n') {
      e.preventDefault();
      addBox.open = true;
    } else if (e.key === 'Escape') {
      if (selection.on) selection.stop();
      else if (session.route.name !== 'grid') go(session.route.name === 'shared-item' ? '#/shared' : '#/');
    }
  }

  $effect(() => {
    const name = session.route.name;
    document.title = name in titles ? `${titles[name as keyof typeof titles]} - KeepIt` : 'KeepIt';
  });
</script>

<svelte:window onkeydown={shortcuts} />

{#if session.route.name === 'invite' && session.screen !== 'wait'}
  <main class="outside"><Door mode="invite" code={session.route.code} /></main>
{:else if session.screen === 'setup' || session.screen === 'login'}
  <main class="outside"><Door mode={session.screen} /></main>
{:else if session.screen === 'app' && session.user}
  <div class={['frame', { 'on-item': onItem }]}>
    <Sidebar />
    <div class="frame-main">
      <Header />
      <main class="page">
        {#if session.offline}<p class="alert offline" role="status">Cannot reach KeepIt. You see the last saved list.</p>{/if}
        {#if session.route.name === 'item'}
          {#key session.route.id}<ItemPage id={session.route.id} />{/key}
        {:else if session.route.name === 'private'}
          {#await import('./Private.svelte') then m}<m.default />{:catch}<p class="empty">This page could not be loaded.</p>{/await}
        {:else if session.route.name === 'trash'}
          {#await import('./Trash.svelte') then m}<m.default />{:catch}<p class="empty">This page could not be loaded.</p>{/await}
        {:else if session.route.name === 'tags'}
          {#await import('./Tags.svelte') then m}<m.default />{:catch}<p class="empty">This page could not be loaded.</p>{/await}
        {:else if session.route.name === 'settings'}
          {#await import('./Settings.svelte') then m}<m.default />{:catch}<p class="empty">This page could not be loaded.</p>{/await}
        {:else if session.route.name === 'shared'}
          {#await import('./Shared.svelte') then m}<m.default />{:catch}<p class="empty">This page could not be loaded.</p>{/await}
        {:else if session.route.name === 'shared-item'}
          {#key sharedId}
            {#await import('./SharedItemPage.svelte') then m}<m.default id={sharedId} />{:catch}<p class="empty">This page could not be loaded.</p>{/await}
          {/key}
        {:else}
          <Grid onopen={(c) => openItem(c.id)} />
        {/if}
      </main>
    </div>
    {#if !onItem && !selection.on}<BottomBar />{/if}
  </div>
  {#if menu.current}{#key menu.current}<Menu shown={menu.current} />{/key}{/if}
  {#if addBox.open}<AddDialog />{/if}
  {#if tagBox.target}{#key tagBox.target}<TagDialog target={tagBox.target} />{/key}{/if}
  {#if shareBox.target}{#key shareBox.target}<ShareDialog target={shareBox.target} />{/key}{/if}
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
