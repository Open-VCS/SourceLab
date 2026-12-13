<script lang="ts">
  import type { Snippet } from 'svelte';

  let { id, heading, title, description, eyebrow, badge, children }: {
    id?: string;
    heading: string;
    title: string;
    description?: string;
    eyebrow?: string;
    badge?: string;
    children: Snippet;
  } = $props();
</script>

<section {id} class="panel settings-controls" aria-labelledby={heading}>
  <header>
    <div>
      {#if eyebrow}<p class="eyebrow">{eyebrow}</p>{/if}
      <h2 id={heading}>{title}</h2>
    </div>
    {#if badge}<span class="badge">{badge}</span>{/if}
  </header>
  {#if description}<p>{description}</p>{/if}
  {@render children()}
</section>

<style>
  .panel { display: grid; gap: var(--space-4); min-width: 0; padding: var(--space-6); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); overflow-wrap: anywhere; }
  header { display: flex; align-items: start; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2) var(--space-4); }
  .panel :global(p) { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .panel .eyebrow { margin-bottom: var(--space-2); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: .12em; text-transform: uppercase; }
  .badge { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-signal-1); background: var(--color-signal-subtle); font: var(--type-caption) var(--font-ui); }

  @media (max-width: 640px) {
    .panel { padding: var(--space-4); }
  }
</style>
