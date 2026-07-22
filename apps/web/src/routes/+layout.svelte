<script lang="ts">
  import type { Snippet } from 'svelte';
  import '../app.css';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import AppFooter from '$lib/components/AppFooter.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import AppHeader from '$lib/components/AppHeader.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import RuntimeStatus from '$lib/components/RuntimeStatus.svelte';

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let { children }: { children: Snippet } = $props();
</script>

<a class="skip-link" href="#main-content">Skip to main content</a>
<AppHeader />
<div class="runtime-region"><RuntimeStatus /></div>
<main id="main-content">
  {@render children()}
</main>
<AppFooter />

<style>
  .skip-link {
    position: absolute;
    top: var(--space-2);
    left: var(--space-2);
    z-index: var(--z-popover, 20);
    padding: var(--space-2) var(--space-3);
    transform: translateY(-150%);
    border-radius: var(--radius-control);
    color: var(--color-canvas);
    background: var(--color-signal-1);
  }

  .skip-link:focus { transform: translateY(0); }

  .runtime-region {
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: var(--space-4) auto 0;
  }

  @media (max-width: 640px) {
    .runtime-region { width: calc(100% - var(--space-6) * 2); }
  }
</style>
