<script lang="ts">
  import { onMount } from 'svelte';
  import type { Organisation } from '$lib/api/organisations';
  import { dismissOnBackdrop } from './dismiss-on-backdrop';

  let { organisations, title, description, onchoose, oncancel }:
    { organisations: Organisation[]; title: string; description: string; onchoose: (id: string) => void; oncancel: () => void } = $props();
  let dialog: HTMLDialogElement;
  let selected = $state('');
  let confirmed = false;

  onMount(() => { dialog.showModal(); });

  function choose(event: SubmitEvent) {
    event.preventDefault();
    if (!organisations.some(({ id }) => id === selected)) return;
    confirmed = true;
    dialog.close();
    onchoose(selected);
  }
</script>

<dialog bind:this={dialog} use:dismissOnBackdrop aria-labelledby="organisation-chooser-title"
  aria-describedby="organisation-chooser-description" onclose={() => { if (!confirmed) oncancel(); }}>
  <form onsubmit={choose}>
    <h2 id="organisation-chooser-title">{title}</h2>
    <p id="organisation-chooser-description">{description}</p>
    <label>Organisation
      <select bind:value={selected} required>
        <option value="" disabled>Select an organisation</option>
        {#each organisations as { id, name, slug } (id)}
          <option value={id}>{name} ({slug})</option>
        {/each}
      </select>
    </label>
    <div class="actions">
      <button type="button" onclick={() => dialog.close()}>Cancel</button>
      <button type="submit" disabled={!selected}>Continue</button>
    </div>
  </form>
</dialog>

<style>
  dialog { width: min(28rem, calc(100% - 2rem)); max-height: calc(100dvh - 2rem); box-sizing: border-box; padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); color: var(--color-ink-1); }
  dialog::backdrop { background: rgb(0 0 0 / 55%); }
  form, label { display: grid; min-width: 0; gap: var(--space-2); }
  form { gap: var(--space-3); }
  h2, p { margin: 0; overflow-wrap: anywhere; }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  p { color: var(--color-ink-2); }
  select, button { min-height: 2.5rem; box-sizing: border-box; padding: var(--space-2) var(--space-3); font: inherit; background: var(--color-surface-1); color: var(--color-ink-1); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); }
  select { width: 100%; min-width: 0; }
  .actions { display: flex; justify-content: end; flex-wrap: wrap; gap: var(--space-2); }
  button[type="submit"]:enabled { background: var(--color-surface-selected); color: var(--color-signal-1); }
  button:disabled { opacity: 0.6; }
</style>
