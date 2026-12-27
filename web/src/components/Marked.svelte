<script lang="ts">
  import { segments } from '../lib/marks';

  let { text, query }: { text: string; query: string } = $props();
</script>

{#each segments(text, query) as s, i (i)}{#if s.mark}<mark>{s.text}</mark>{:else}{s.text}{/if}{/each}
