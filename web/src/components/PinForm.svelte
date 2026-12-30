<script lang="ts">
  import { privacy } from '../lib/private.svelte';
  import { toasts } from '../lib/toast.svelte';

  let { ondone }: { ondone?: () => void } = $props();

  let pin = $state('');
  let again = $state('');
  let password = $state('');
  let error = $state('');
  let sending = $state(false);

  async function save(e: SubmitEvent) {
    e.preventDefault();
    error = pin === again ? '' : 'The two PINs are not the same.';
    if (error) return;
    sending = true;
    try {
      await privacy.setPin(pin, password);
      pin = again = password = '';
      toasts.show('PIN saved');
      ondone?.();
    } catch (err) {
      error = (err as Error).message;
    } finally {
      sending = false;
    }
  }
</script>

<form class="form" onsubmit={save}>
  <label>New PIN (4 to 12 digits) <input type="password" inputmode="numeric" autocomplete="off" required bind:value={pin} /></label>
  <label>New PIN again <input type="password" inputmode="numeric" autocomplete="off" required bind:value={again} /></label>
  {#if privacy.pinSet}<label>Account password <input type="password" autocomplete="current-password" required bind:value={password} /></label>{/if}
  {#if error}<p class="problem" role="alert">{error}</p>{/if}
  <div class="buttons"><button class="btn main" disabled={sending}>Save PIN</button></div>
</form>
