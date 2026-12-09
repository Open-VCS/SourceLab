<script lang="ts">
  import { resolve } from '$app/paths';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import SharedRunnerRegistry from '$lib/ci/SharedRunnerRegistry.svelte';

  initialiseAuth();
</script>

<svelte:head><title>Instance runners — SourceLab</title></svelte:head>

<section aria-labelledby="instance-runners-heading">
  <header>
    <a href={resolve('/admin/settings')}>Server settings</a>
    <h1 id="instance-runners-heading">Instance runners</h1>
    <p>Manage runners that repositories across this SourceLab instance can opt in to.</p>
  </header>

  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if authState.isAdmin}
    <SharedRunnerRegistry registrationScope={{ kind: 'instance' }} />
  {:else}
    <p role="alert">Only an instance administrator can manage instance runners.</p>
  {/if}
</section>

<style>
  section { display: grid; gap: var(--space-6); padding: var(--space-6); max-width: 68rem; margin-inline: auto; min-width: 0; }
  header { display: grid; gap: var(--space-3); }
  h1, p { margin: 0; }
  a { color: var(--color-signal-1); width: fit-content; }
  p { color: var(--color-ink-2); }
  @media (max-width: 640px) {
    section { padding: var(--space-4); }
  }
</style>
