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
  };
</script>

<fieldset {disabled}>
  <legend>Subscribed events</legend>
  {#each options as name (name)}
    <label><input type="checkbox" value={name} bind:group={selected} /> {labels[name] ?? name}</label>
  {/each}
</fieldset>

<style>
  fieldset { min-width: 0; display: grid; gap: var(--space-1); padding: var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); }
  legend { color: var(--color-ink-1); padding-inline: var(--space-1); }
  label { display: flex; align-items: center; gap: var(--space-2); min-width: 0; }
  input { flex: none; accent-color: var(--color-signal-1); }
</style>
