<script lang="ts">
  import { resolve } from '$app/paths';
  import type { Snippet } from 'svelte';

  const { title, intro, children, backHref, backLabel = 'Your work' }: {
    title: string; intro?: string; children: Snippet; backHref?: string; backLabel?: string;
  } = $props();
</script>

<div class="subpage">
  <a class="back" href={backHref ?? resolve('/dashboard')}>← {backLabel}</a>
  <header>
    <h1>{title}</h1>
    {#if intro}<p>{intro}</p>{/if}
  </header>
  {@render children()}
</div>

<style>
  .subpage { max-width: 72rem; padding: var(--space-6); margin-inline: auto; }
  header { border-bottom: var(--border-width) solid var(--color-line-1); padding-block: var(--space-4); margin-block-end: var(--space-4); }
  h1 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); overflow-wrap: anywhere; }
  header p { margin: var(--space-2) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .back { color: var(--color-signal-1); font: 600 var(--type-meta) var(--font-ui); }
</style>
