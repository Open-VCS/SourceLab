<script lang="ts">
  import type { Snippet } from 'svelte';

  let { id, title, danger = false, children }: {
    id: string;
    title: string;
    danger?: boolean;
    children: Snippet;
  } = $props();
</script>

<section {id} aria-labelledby={`${id}-heading`} class={danger ? 'danger' : undefined}>
  <h2 id={`${id}-heading`}>{title}</h2>
  <div class="body">
    {@render children()}
  </div>
</section>

<style>
  section {
    min-width: 0;
    border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
    scroll-margin-top: var(--space-4);
  }
  section.danger {
    border-color: color-mix(in srgb, var(--color-status-error) 45%, var(--color-line-1));
  }
  h2 {
    margin: 0;
    padding: var(--space-4) var(--space-6);
    border-bottom: var(--border-width) solid var(--color-line-1);
    color: var(--color-ink-1);
    font: 650 var(--type-subheading) var(--font-ui);
  }
  .body { min-width: 0; padding: var(--space-6); }
  @media (max-width: 640px) {
    h2, .body { padding: var(--space-4); }
  }
</style>
