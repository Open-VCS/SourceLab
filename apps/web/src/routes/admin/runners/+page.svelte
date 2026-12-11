<script lang="ts">
  import InstanceAdminNav from '$lib/components/InstanceAdminNav.svelte';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import SharedRunnerRegistry from '$lib/ci/SharedRunnerRegistry.svelte';
  import { resolve } from '$app/paths';

  initialiseAuth();
</script>

<svelte:head><title>Instance runners — SourceLab</title></svelte:head>

<section aria-labelledby="instance-runners-heading">
  <header>

    <h1 id="instance-runners-heading">Instance runners</h1>
    <p>Manage runners that repositories across this SourceLab instance can opt in to.</p>
    {#if authState.isAdmin}
      <a class="jobs-link" href={resolve('/admin/background-jobs')}>Background jobs</a>
    {/if}
  </header>

  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if authState.isAdmin}
    <InstanceAdminNav />
    <SharedRunnerRegistry registrationScope={{ kind: 'instance' }} />
  {:else}
    <p role="alert">Only an instance administrator can manage instance runners.</p>
  {/if}
</section>

<style>
  section { display: grid; gap: var(--space-6); padding: var(--space-6); max-width: 68rem; margin-inline: auto; min-width: 0; }
  header { display: grid; gap: var(--space-3); }
  h1, p { margin: 0; }
  p { color: var(--color-ink-2); }
  .jobs-link { justify-self: start; color: var(--color-signal-1); }
  @media (max-width: 640px) {
    section { padding: var(--space-4); }
  }
</style>
