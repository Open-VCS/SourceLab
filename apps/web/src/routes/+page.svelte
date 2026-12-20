<script lang="ts">
  import { goto } from '$app/navigation';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import ProductShowcase from './ProductShowcase.svelte';

  initialiseAuth();
  $effect(() => {
    if (authState.isAuthenticated) {
      void goto('/dashboard', { replaceState: true });
    } else if (authState.status === 'anonymous' && instanceInfo.ready) {
      if (instanceInfo.landingMode === 'explore_repositories') void goto('/explore', { replaceState: true });
      if (instanceInfo.landingMode === 'sign_in') void goto('/sign-in', { replaceState: true });
    }
  });
</script>

<svelte:head><title>{instanceInfo.name}</title></svelte:head>

{#if authState.status === 'anonymous' && instanceInfo.ready}
  {#if instanceInfo.landingMode === 'product_showcase'}
    <ProductShowcase />
  {:else if instanceInfo.landingMode === 'custom_markdown'}
    <article>
      {#await import('$lib/components/MarkdownView.svelte') then { default: MarkdownView }}
        <MarkdownView source={instanceInfo.landingMarkdown} />
      {/await}
      <nav><a href="/sign-in">Sign in</a>
        {#if instanceInfo.canStartRegistration}<a href="/register">Register</a>{/if}
      </nav>
    </article>
  {/if}
{/if}

<style>
  article { width: min(var(--layout-reading), 100% - 40px); margin: var(--space-12) auto; overflow-wrap: anywhere; }
  nav { display: flex; gap: var(--space-6); margin-top: var(--space-8); border-top: var(--border-width) solid var(--color-line-1); padding-top: var(--space-5); color: var(--color-signal-1); }
</style>
