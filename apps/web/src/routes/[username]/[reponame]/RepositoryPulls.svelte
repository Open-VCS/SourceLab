<script lang="ts">
import Icon from '$lib/components/Icon.svelte';
import { fetchRepositoryPulls } from '$lib/api/lore';

let { repoId, repositoryHref, canCreate, branchStatus, branchTips }: {
  repoId: string;
  repositoryHref: string;
  canCreate: boolean;
  branchStatus: 'loading' | 'ready' | 'error';
  branchTips: readonly string[];
} = $props();
const differentTips = $derived(new Set(branchTips.map((tip) => tip.toLowerCase())).size);
const newPullHref = $derived(`${repositoryHref}/pulls/new`);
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
  <header class="pulls-heading">
    <h2 id="pulls-title">Pull requests</h2>
    {#if canCreate && (branchStatus === 'error' || differentTips > 1)}
      <a class="pull-action" href={newPullHref}><Icon name="plus" /> New pull request</a>
    {/if}
  </header>
  {#if canCreate && branchStatus === 'ready' && differentTips < 2}
    <p class="branch-help">
      {branchTips.length < 2
        ? 'Push commits to two Lore branches to open a pull request.'
        : 'These branches point to the same revision. Push a change to your source branch to open a pull request.'}
      <a href={`${repositoryHref}/branches`}>View branches</a>
    </p>
  {/if}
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
            <a href={`${repositoryHref}/pulls/${encodeURIComponent(pull.id)}`}>{pull.title}</a>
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
  .repository-pulls { padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  h2 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); }
  a { color: var(--color-signal-1); font-weight: 650; }
  .pulls-heading { display: flex; justify-content: space-between; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .pull-action {
    display: inline-flex; align-items: center; justify-content: center; gap: var(--space-2); min-height: 40px; max-width: 100%;
    padding: var(--space-1) var(--space-3); border: var(--border-width) solid var(--color-signal-1); border-radius: var(--radius-control);
    color: var(--color-canvas); background: var(--color-signal-1); text-decoration: none;
  }
  .pull-action:hover { background: var(--color-signal-2); border-color: var(--color-signal-2); }
  .branch-help a { white-space: nowrap; }
  ul { margin: var(--space-3) 0; padding: 0; list-style: none; }
  li { display: flex; gap: var(--space-2); align-items: start; justify-content: space-between; padding: var(--space-3) 0; border-bottom: var(--border-width) solid var(--color-line-1); }
  li > div { min-width: 0; overflow-wrap: anywhere; }
  li p { margin: var(--space-1) 0 0; }
  li > span { flex: none; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-2); text-transform: capitalize; }
  button { padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: inherit; cursor: pointer; }
</style>
