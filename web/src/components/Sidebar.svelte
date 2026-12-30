<script lang="ts">
  import { KINDS } from '../lib/kinds';
  import { list } from '../lib/list.svelte';
  import { privacy } from '../lib/private.svelte';
  import { session, showFilter, showHome } from '../lib/session.svelte';
  import Icon from './Icon.svelte';

  let find = $state('');
  const onGrid = $derived(session.route.name === 'grid');
  const shown = $derived(list.tags.filter((t) => t.name.toLowerCase().includes(find.trim().replace(/^#/, '').toLowerCase())));
</script>

<aside class="side" aria-label="Sidebar">
  <button class="logo" onclick={showHome}>KeepIt</button>
  <nav aria-label="Types">
    {#each KINDS as k (k.kind)}
      <button class="nav" aria-pressed={onGrid && list.kind === k.kind && !(k.kind === 'all' && list.tag)} onclick={() => showFilter(k.kind, k.kind === 'all' ? '' : list.tag)}><Icon name={k.icon} />{k.name}</button>
    {/each}
  </nav>
  <div class="side-head">
    <h2>Tags</h2>
    <a href="#/tags" aria-label="All tags" aria-current={session.route.name === 'tags' ? 'page' : undefined}>All</a>
  </div>
  <input class="input small" type="search" placeholder="Find" aria-label="Filter the tag list" bind:value={find} />
  <div class="side-tags" role="group" aria-label="Tags">
    {#each shown as t (t.name)}
      <button class="nav" aria-pressed={onGrid && list.tag === t.name} onclick={() => showFilter(list.kind, onGrid && list.tag === t.name ? '' : t.name)}>
        <span class="name">#{t.name}</span> <span class="count">{t.count}</span>
      </button>
    {:else}
      <p class="fine">{list.tags.length ? 'No tag with that name' : 'No tags yet'}</p>
    {/each}
  </div>
  <nav class="side-foot" aria-label="More places">
    {#if privacy.unlocked}<a class="nav" href="#/private" aria-current={session.route.name === 'private' ? 'page' : undefined}><Icon name="unlock" />Private</a>{/if}
    <a class="nav" href="#/shared" aria-current={session.route.name === 'shared' || session.route.name === 'shared-item' ? 'page' : undefined}><Icon name="people" />Shared</a>
    <a class="nav" href="#/trash" aria-current={session.route.name === 'trash' ? 'page' : undefined}><Icon name="trash" />Trash</a>
    <a class="nav" href="#/settings" aria-current={session.route.name === 'settings' ? 'page' : undefined}><Icon name="settings" />Settings</a>
  </nav>
</aside>
