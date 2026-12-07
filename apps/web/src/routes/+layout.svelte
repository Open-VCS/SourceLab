<script lang="ts">
  import type { Snippet } from 'svelte';
  import '../app.css';
  import AppFooter from '$lib/components/AppFooter.svelte';
  import AppHeader from '$lib/components/AppHeader.svelte';

  let { children }: { children: Snippet } = $props();
</script>

<a class="skip-link" href="#main-content">Skip to main content</a>
<AppHeader />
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

</style>
