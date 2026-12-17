<script lang="ts">
  import type { RepositoryCommitContributor } from '$lib/api/repository-activity';
  import PageNavigation from '$lib/components/PageNavigation.svelte';

  const { contributors }: { contributors: RepositoryCommitContributor[] } = $props();
  const kinds = {
    verified: 'Verified web account',
    recorded: 'Recorded identity (unverified)',
    unknown: 'Identity unavailable',
  } as const;
  const pageSize = 20;
  const number = new Intl.NumberFormat();
  let page = $state(1);
  const totalPages = $derived(Math.max(1, Math.ceil(contributors.length / pageSize)));
  const visiblePage = $derived(Math.min(page, totalPages));
  const start = $derived((visiblePage - 1) * pageSize);
  const rows = $derived(contributors.slice(start, start + pageSize));
</script>

<section class="panel" aria-labelledby="commit-contributors-title">
  <h2 id="commit-contributors-title">Commit contributors</h2>
  <p>Verified web accounts come from SourceLab's commit records. Recorded Lore identities are unverified and may not identify a unique person. Commits without a usable identity are grouped under Unknown.</p>
  {#if rows.length}
    <table aria-label="Commit contributors, most commits first">
      <thead>
        <tr><th scope="col">Contributor</th><th scope="col">Commits</th></tr>
      </thead>
      <tbody>
        {#each rows as row}
          <tr>
            <th scope="row">
              <span>{row.label}</span>
              <small>{kinds[row.kind]}</small>
            </th>
            <td>{number.format(row.count)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    <PageNavigation label="Commit contributor pages" page={visiblePage} {totalPages}
      detail={`${start + 1}–${start + rows.length} of ${contributors.length} rows`}
      onPage={(next) => { page = next; }} />
  {:else}
    <p>No commit contributors for this period.</p>
  {/if}
</section>

<style>
  .panel {
    min-width: 0;
    padding: var(--space-3);
    border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }
  h2 { margin: 0 0 var(--space-2); }
  p { margin: 0 0 var(--space-3); color: var(--color-ink-2); }
  table { width: 100%; table-layout: fixed; border-collapse: collapse; font-size: .85rem; }
  th, td { padding: var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); overflow-wrap: anywhere; }
  th:first-child { width: 72%; text-align: left; }
  th:last-child, td { text-align: right; font-variant-numeric: tabular-nums; }
  small { display: block; color: var(--color-ink-2); font-weight: 400; }
</style>
