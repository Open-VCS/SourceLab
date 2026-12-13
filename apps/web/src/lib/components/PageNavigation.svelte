<script lang="ts">
  let { label, page, totalPages, detail, busy = false, onPage }: {
    label: string;
    page: number;
    totalPages: number;
    detail?: string;
    busy?: boolean;
    onPage: (page: number) => void;
  } = $props();
</script>

{#if totalPages > 1}
  <nav aria-label={label}>
    <button type="button" aria-disabled={busy || page <= 1}
      onclick={() => { if (!busy && page > 1) onPage(page - 1); }}>Previous</button>
    <span role="status">Page {page} of {totalPages}{detail ? ` · ${detail}` : ''}</span>
    <button type="button" aria-disabled={busy || page >= totalPages}
      onclick={() => { if (!busy && page < totalPages) onPage(page + 1); }}>Next</button>
  </nav>
{/if}

<style>
  nav { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); margin-block: var(--space-3); }
  span { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  button { min-height: 44px; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: var(--type-caption) var(--font-ui); }
  button[aria-disabled='true'] { opacity: 0.6; cursor: default; }
</style>
