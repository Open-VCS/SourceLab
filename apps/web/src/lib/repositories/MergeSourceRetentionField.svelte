<script lang="ts">
  let { retain = $bindable(), instance, team, effective, onedit }: {
    retain: boolean;
    instance: boolean;
    team?: boolean;
    effective: boolean;
    onedit: () => void;
  } = $props();

  const description = $props.id();
</script>

<label>
  <input type="checkbox" bind:checked={retain} aria-describedby={description} onchange={onedit} />
  Keep source branches after pull request merges
</label>
<p id={description}>
  Uncheck to inherit. Instance: {instance ? 'keep' : 'optional'}.
  {#if team !== undefined}Team: {team ? 'keep' : 'optional'}.{/if}
  <strong>Saved effective source branch rule: {effective ? 'keep' : 'optional'}.</strong>
  An inherited rule cannot be turned off here. Manual branch archiving is unaffected.
</p>

<style>
  label { display: flex; align-items: flex-start; gap: var(--space-2); }
</style>
