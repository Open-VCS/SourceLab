<script lang="ts">
  import type { createSettingsSave } from './settings-session.svelte';

  let { save, label, disabled }: {
    save: ReturnType<typeof createSettingsSave>;
    label: string;
    disabled: boolean;
  } = $props();
</script>

{#if save.message}
  {#if save.failed}
    <p class="message message--error" role="alert">{save.message}</p>
  {:else}
    <p class="message message--ok" role="status">{save.message}</p>
  {/if}
{/if}
<div class="actions">
  <button type="submit" class="button button--primary" disabled={disabled || save.submitting}>
    {save.submitting ? 'Saving…' : label}
  </button>
</div>
