<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { addBox } from '../lib/ui.svelte';
  import Icon from './Icon.svelte';

  const at = $derived(session.route.name);
</script>

<nav class="bottom" aria-label="Main">
  <a href="#/" aria-current={at === 'grid' ? 'page' : undefined} onclick={() => at === 'grid' && window.scrollTo(0, 0)}><Icon name="items" />Items</a>
  <a href="#/tags" aria-current={at === 'tags' ? 'page' : undefined}><Icon name="tag" />Tags</a>
  <button onclick={() => (addBox.open = true)}><span class="plus"><Icon name="plus" /></span>Add</button>
  <a href="#/settings" aria-current={at === 'settings' || at === 'trash' || at === 'private' || at === 'shared' ? 'page' : undefined}><Icon name="settings" />Settings</a>
</nav>
