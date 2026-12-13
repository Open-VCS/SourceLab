<script lang="ts">
  let { options, selected = $bindable(), disabled = false }: {
    options: string[];
    selected: string[];
    disabled?: boolean;
  } = $props();

  const labels: Record<string, string> = {
    'release.published': 'Release published',
    'pull_request.opened': 'Pull request opened',
    'pull_request.source_updated': 'Pull request source refreshed',
    'branch.tip_changed': 'Observed branch tip changed',
  };
</script>

<fieldset {disabled}>
  <legend>Subscribed events</legend>
  {#each options as name (name)}
    <label><input type="checkbox" value={name} bind:group={selected} /> {labels[name] ?? name}</label>
  {/each}
  {#if options.includes('branch.tip_changed')}
    <p>Branch tip events start without history. Multiple updates between scans can appear as one event. Repositories with more than 32 branches are not monitored; no partial results are sent.</p>
  {/if}
</fieldset>

<style>
  fieldset { min-width: 0; display: grid; gap: var(--space-1); padding: var(--space-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); }
  legend { color: var(--color-ink-1); padding-inline: var(--space-1); }
  label { display: flex; align-items: center; gap: var(--space-2); min-width: 0; }
  p { margin: 0; color: var(--color-ink-2); font-size: 0.875rem; overflow-wrap: anywhere; }
  input { flex: none; accent-color: var(--color-signal-1); }
</style>
