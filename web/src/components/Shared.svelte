<script lang="ts">
  import { onMount } from 'svelte';
  import { sharedView } from '../lib/shared.svelte';
  import SharedByMe from './SharedByMe.svelte';
  import SharedWithMe from './SharedWithMe.svelte';

  const tabs = [['with', 'With me'], ['by', 'By me']] as const;

  onMount(() => window.scrollTo(0, 0));

  function key(e: KeyboardEvent) {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    sharedView.tab = sharedView.tab === 'with' ? 'by' : 'with';
    document.getElementById(`tab-${sharedView.tab}`)?.focus();
  }
</script>

<div class="heading"><h1>Shared</h1></div>
<div class="tabs" role="tablist" aria-label="Shared">
  {#each tabs as [tab, label] (tab)}
    <button
      id="tab-{tab}"
      class="chip"
      role="tab"
      aria-selected={sharedView.tab === tab}
      aria-controls="shared-panel"
      tabindex={sharedView.tab === tab ? 0 : -1}
      onclick={() => (sharedView.tab = tab)}
      onkeydown={key}>{label}</button>
  {/each}
</div>
<div id="shared-panel" role="tabpanel" aria-labelledby="tab-{sharedView.tab}">
  {#if sharedView.tab === 'with'}<SharedWithMe />{:else}<SharedByMe />{/if}
</div>
