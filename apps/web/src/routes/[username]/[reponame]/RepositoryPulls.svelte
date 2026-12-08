<script lang="ts">
import { fetchRepositoryPulls } from '$lib/api/lore';

let { repoId }: { repoId: string } = $props();
type PullPage = Awaited<ReturnType<typeof fetchRepositoryPulls>>;
let results = $state<PullPage['items']>([]);
let nextOffset = $state<number | null>(0);
let loading = $state(false);
let error = $state(false);

$effect(() => { void load(0); });

async function load(offset: number): Promise<void> {
  loading = true;
  error = false;
  try {
    const result = await fetchRepositoryPulls(repoId, offset);
    results = offset === 0 ? result.items : [...results, ...result.items];
    nextOffset = result.next_offset;
  } catch {
    error = true;
  } finally {
    loading = false;
  }
}
</script>

<section aria-labelledby="pulls-title" class="repository-pulls">
  <h2 id="pulls-title">Pull requests</h2>
  {#if error}
    <p role="alert">Could not load pull requests.</p>
  {:else if !loading && results.length === 0}
    <p>No pull requests in this repository.</p>
  {/if}
  {#if results.length > 0}
    <ul>
      {#each results as pull (pull.id)}
        <li>
          <div>
            <a href={pull.href}>{pull.title}</a>
            <p><code>{pull.source_branch}</code> → <code>{pull.target_branch}</code></p>
          </div>
          <span>{pull.draft && pull.state === 'open' ? 'Draft' : pull.state}</span>
        </li>
      {/each}
    </ul>
  {/if}
  {#if loading}
    <p role="status">Loading pull requests…</p>
  {:else if nextOffset !== null && (nextOffset > 0 || error)}
    <button type="button" onclick={() => { if (nextOffset !== null) void load(nextOffset); }}>{error ? 'Retry' : 'Load more'}</button>
  {/if}
</section>

<style>
  .repository-pulls { padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  h2 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); }
  ul { margin: var(--space-3) 0; padding: 0; list-style: none; }
  li { display: flex; gap: var(--space-2); align-items: start; justify-content: space-between; padding: var(--space-3) 0; border-bottom: 1px solid var(--color-line-1); }
  li > div { min-width: 0; overflow-wrap: anywhere; }
  li p { margin: var(--space-1) 0 0; }
  li > span { flex: none; padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-2); text-transform: capitalize; }
  a { color: var(--color-signal-1); font-weight: 650; }
  button { padding: var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: inherit; cursor: pointer; }
</style>
