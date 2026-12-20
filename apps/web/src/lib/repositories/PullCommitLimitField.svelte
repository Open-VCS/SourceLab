<script lang="ts">
  import { maxPullCommits } from '$lib/api/pull-settings';

  let {
    value = $bindable(),
    instance,
    team,
    effective,
    disabled = false,
    onedit,
  }: {
    value: number | undefined;
    instance: number;
    team?: number;
    effective: number;
    disabled?: boolean;
    onedit: () => void;
  } = $props();

  const id = $props.id();
  const formatLimit = (limit: number): string => limit === 0 ? 'No limit' : String(limit);
</script>

<div class="commit-limit">
  <label for={id}>Maximum source-only commits per pull request</label>
  <input {id} type="number" min="0" max={maxPullCommits} step="1" required aria-describedby={id + '-help'} bind:value {disabled} oninput={onedit} />
  <p id={id + '-help'}>
    Applies when opening a pull request or refreshing its comparison. Use 0 to inherit.
    The lowest nonzero limit wins; a local change cannot relax an inherited limit.
  </p>
  <p>Instance: {formatLimit(instance)}.{#if team !== undefined} Team: {formatLimit(team)}.{/if}
    <strong>Saved effective limit: {formatLimit(effective)}.</strong></p>
</div>

<style>
  .commit-limit { display: grid; gap: var(--space-2); min-width: 0; }
  input { width: 10rem; max-width: 100%; padding: var(--space-2); }
  p { margin: 0; }
</style>
