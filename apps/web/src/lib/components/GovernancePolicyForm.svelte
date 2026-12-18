<script lang="ts">
  import type { Snippet } from 'svelte';
  import { instanceInfo, refreshInstanceInfo } from '$lib/instance-info.svelte';

  let { children, saving, onsave }: {
    children: Snippet;
    saving: boolean;
    onsave: () => Promise<void>;
  } = $props();

  const notice = $props.id();
  let retrying = $state(false);
  const editable = $derived(instanceInfo.receivedPolicy && instanceInfo.repositoryWritesEnabled);

  async function retry() {
    retrying = true;
    try {
      await refreshInstanceInfo();
    } finally {
      retrying = false;
    }
  }

  function submit(event: SubmitEvent) {
    event.preventDefault();
    if (editable && !saving) void onsave();
  }
</script>

<form onsubmit={submit}>
  {#if !editable}
    <p id={notice} role="status">
      {#if instanceInfo.readOnly}
        You can inspect saved and inherited settings, but changes and resets are disabled while this instance is read-only.
      {:else if !instanceInfo.ready || retrying}
        Checking instance policy…
      {:else}
        Could not verify whether this instance allows changes.
        <button type="button" onclick={retry}>Retry</button>
      {/if}
    </p>
  {/if}
  <fieldset disabled={!editable || saving} aria-describedby={editable ? undefined : notice}>
    {@render children()}
  </fieldset>
</form>

<style>
  form, fieldset { display: grid; gap: var(--governance-policy-gap, var(--space-3)); min-width: 0; }
  fieldset { margin: 0; padding: 0; border: 0; }
  p { margin: 0; overflow-wrap: anywhere; }
  button { padding: var(--space-2) var(--space-3); }
</style>
