<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { menu, type Entry, type OpenMenu } from '../lib/ui.svelte';
  import Icon from './Icon.svelte';

  let { shown }: { shown: OpenMenu } = $props();

  let dialog: HTMLDialogElement;
  let x = $state(0);
  let y = $state(0);
  const entries = $derived(shown.entries());

  const items = () => [...dialog.querySelectorAll<HTMLElement>('[role=menuitem]:not(:disabled)')];

  onMount(() => {
    dialog.showModal();
    // Below the button, inside the window. On a phone the style sheet puts it at the bottom instead.
    const anchor = untrack(() => shown.anchor).getBoundingClientRect();
    const box = dialog.getBoundingClientRect();
    x = Math.max(8, Math.min(anchor.right - box.width, innerWidth - box.width - 8));
    const below = anchor.bottom + 4;
    y = Math.max(8, below + box.height > innerHeight - 8 ? anchor.top - box.height - 4 : below);
    items()[0]?.focus();
  });

  /** Closing first gives the focus back to the button the menu came from. */
  function close() {
    dialog.close();
    if (menu.current === shown) menu.close();
  }

  function choose(entry: Entry) {
    close();
    entry.run?.();
  }

  function key(e: KeyboardEvent) {
    const all = items();
    const at = all.indexOf(document.activeElement as HTMLElement);
    const to =
      e.key === 'ArrowDown' ? at + 1 : e.key === 'ArrowUp' ? at - 1 : e.key === 'Home' ? 0 : e.key === 'End' ? all.length - 1 : null;
    if (to === null) return;
    e.preventDefault();
    all[(to + all.length) % all.length]?.focus();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<dialog
  bind:this={dialog}
  class="menu"
  style="--x:{x}px;--y:{y}px"
  aria-label={shown.label}
  onkeydown={key}
  onclose={() => menu.current === shown && menu.close()}
  onclick={(e) => e.target === dialog && close()}>
  <div class="menu-box">
    <p class="menu-title" aria-hidden="true">{shown.label}</p>
    <div role="menu" aria-label={shown.label}>
      {#each entries as entry, i (i)}
        {#if entry.href}
          <a
            role="menuitem"
            class={{ danger: entry.danger }}
            href={entry.href}
            download={entry.download}
            target={entry.external ? '_blank' : undefined}
            rel={entry.external ? 'noopener noreferrer' : undefined}
            onclick={() => setTimeout(close)}><Icon name={entry.icon} />{entry.label}</a>
        {:else}
          <button role="menuitem" class={{ danger: entry.danger }} disabled={entry.disabled} onclick={() => choose(entry)}><Icon name={entry.icon} />{entry.label}</button>
        {/if}
      {/each}
    </div>
  </div>
</dialog>
