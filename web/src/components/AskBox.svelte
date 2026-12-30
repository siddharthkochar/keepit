<script lang="ts">
  import { answer, names } from '../lib/shared.svelte';
  import type { Ask } from '../lib/types';

  /** With `tag` the box also says which tag it is about. */
  let { id, ask, tag = false }: { id: string; ask: Ask; tag?: boolean } = $props();

  const question = $derived(`Share this with ${names(ask.people)}?`);
  let sending = $state(false);

  async function say(share: boolean) {
    if (sending) return;
    sending = true;
    await answer(id, ask.tag, share);
    sending = false;
  }
</script>

<div class="ask" role="group" aria-label="{question} Tag {ask.tag}">
  <span title="Because of #{ask.tag}">{question}{#if tag} <small>#{ask.tag}</small>{/if}</span>
  <button class="btn" disabled={sending} onclick={() => say(true)}>Yes</button>
  <button class="btn" disabled={sending} onclick={() => say(false)}>No</button>
</div>
