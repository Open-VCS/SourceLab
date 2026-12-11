<script lang="ts">
  import { resolve } from '$app/paths';
  import InstanceAdminNav from '$lib/components/InstanceAdminNav.svelte';
  import WebhookSettings from '$lib/components/WebhookSettings.svelte';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  initialiseAuth();
</script>

<svelte:head>
  <title>System hooks — SourceLab</title>
  <meta name="description" content="Manage instance-wide webhook endpoints." />
</svelte:head>

<section aria-labelledby="system-hooks-title">
  <header>
    <p class="eyebrow">Instance administration</p>
    <h1 id="system-hooks-title">System hooks</h1>
    <p>Send supported SourceLab events to an external HTTPS endpoint.</p>
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if authState.isAdmin}
    <InstanceAdminNav />
    <WebhookSettings webhookScope={{ kind: 'system' }} />
  {:else if authState.isAuthenticated}
    <p role="alert">Only an instance administrator can manage system hooks.</p>
  {:else}
    <p><a href={resolve('/sign-in')}>Sign in</a> to access instance administration.</p>
  {/if}
</section>

<style>
  section {
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: var(--space-10) auto var(--space-16);
  }
  header { margin-bottom: var(--space-6); }
  .eyebrow {
    color: var(--color-signal-1);
    font: var(--type-overline) var(--font-mono);
    text-transform: uppercase;
    letter-spacing: .12em;
  }
  h1 {
    margin: var(--space-2) 0;
    color: var(--color-ink-1);
    font: 650 var(--type-title) var(--font-ui);
  }
  p { color: var(--color-ink-2); }
</style>
