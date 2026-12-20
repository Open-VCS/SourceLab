<script lang="ts">
  import { visiblePageLinks } from '$lib/page-navigation';

  let { label, page, totalPages, detail, busy = false, onPage, hrefForPage }: {
    label: string;
    page: number;
    totalPages: number;
    detail?: string;
    busy?: boolean;
  } & ({ onPage: (page: number) => void; hrefForPage?: never } | { hrefForPage: (page: number) => string; onPage?: never }) = $props();
  const links = $derived(hrefForPage ? visiblePageLinks(page, totalPages) : []);
</script>

{#if totalPages > 1}
  <nav aria-label={label} aria-busy={busy} data-sveltekit-reset={hrefForPage ? false : undefined}>
    {#if hrefForPage}
      <div class="controls">
        {#if page > 1}
          <a class="control" href={hrefForPage(page - 1)} rel="prev">Previous</a>
        {:else}
          <span class="control" aria-disabled="true">Previous</span>
        {/if}
        {#each links as number}
          {#if number === 'gap'}
            <span class="gap" aria-hidden="true">…</span>
          {:else}
            <a class="control page-number" href={hrefForPage(number)} aria-current={number === page ? 'page' : undefined}
              aria-label={`Page ${number}`}>{number}</a>
          {/if}
        {/each}
        {#if page < totalPages}
          <a class="control" href={hrefForPage(page + 1)} rel="next">Next</a>
        {:else}
          <span class="control" aria-disabled="true">Next</span>
        {/if}
      </div>
      <span class="summary" role="status">Page {page} of {totalPages}{detail ? ` · ${detail}` : ''}</span>
    {:else}
      <button class="control" type="button" aria-disabled={busy || page <= 1}
        onclick={() => { if (!busy && page > 1) onPage?.(page - 1); }}>Previous</button>
      <span class="summary" role="status">Page {page} of {totalPages}{detail ? ` · ${detail}` : ''}</span>
      <button class="control" type="button" aria-disabled={busy || page >= totalPages}
        onclick={() => { if (!busy && page < totalPages) onPage?.(page + 1); }}>Next</button>
    {/if}
  </nav>
{/if}

<style>
  nav, .controls { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  nav { margin-block: var(--space-3); }
  .controls { min-width: 0; }
  .summary { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .control { display: inline-flex; align-items: center; justify-content: center; box-sizing: border-box; min-height: 44px; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: var(--type-caption) var(--font-ui); text-decoration: none; }
  .control[aria-disabled='true'] { opacity: 0.6; cursor: default; }
  .page-number { min-width: 44px; font-variant-numeric: tabular-nums; }
  .page-number[aria-current='page'] { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .gap { color: var(--color-ink-2); }
</style>
