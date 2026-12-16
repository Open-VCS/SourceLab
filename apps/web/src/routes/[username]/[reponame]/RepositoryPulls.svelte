<script lang="ts">
import { page } from '$app/state';
import Icon from '$lib/components/Icon.svelte';
import { fetchRepositoryPulls, type RepositoryPullState } from '$lib/api/lore';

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
let loading = $state(true);
let error = $state(false);

const statuses = [
  { state: 'open', label: 'Open' },
  { state: 'closed', label: 'Closed' },
] as const;
const requestedState = $derived(page.url.searchParams.get('state'));
const status = $derived(requestedState === 'closed' || requestedState === 'merged' ? statuses[1] : statuses[0]);
let scope: AbortController | undefined;

$effect(() => {
  const current = new AbortController();
  scope = current;
  results = [];
  nextOffset = 0;
  void load(repoId, status.state, 0, current.signal);
  return () => current.abort();
});

async function load(repository: string, state: RepositoryPullState, offset: number, signal: AbortSignal): Promise<void> {
  loading = true;
  error = false;
  try {
    const result = await fetchRepositoryPulls(repository, offset, state, signal);
    if (signal.aborted) return;
    results = offset === 0 ? result.items : [...results, ...result.items];
    nextOffset = result.next_offset;
  } catch {
    if (!signal.aborted) error = true;
  } finally {
    if (!signal.aborted) loading = false;
  }
}

function loadNext(): void {
  if (scope && nextOffset !== null && !loading) void load(repoId, status.state, nextOffset, scope.signal);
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
  <nav class="pull-status" aria-label="Pull request status">
    {#each statuses as item (item.state)}
      <a href={`${repositoryHref}?view=pulls${item.state === 'open' ? '' : `&state=${item.state}`}`}
        aria-current={item.state === status.state ? 'page' : undefined}>{item.label}</a>
    {/each}
  </nav>
  {#if error}
    <p role="alert">Could not load pull requests.</p>
  {:else if !loading && results.length === 0}
    <p>No {status.state} pull requests.</p>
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
    <button type="button" onclick={loadNext}>{error ? 'Retry' : 'Load more'}</button>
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
  .pull-status { display: flex; flex-wrap: wrap; gap: var(--space-3); margin-top: var(--space-3); border-bottom: var(--border-width) solid var(--color-line-1); }
  .pull-status a { display: inline-flex; align-items: center; min-height: 44px; padding: 0 var(--space-2); border-bottom: 2px solid transparent; color: var(--color-ink-2); text-decoration: none; }
  .pull-status a[aria-current], .pull-status a:hover { color: var(--color-signal-1); }
  .pull-status a[aria-current] { border-bottom-color: var(--color-signal-1); }
  .pull-status a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  ul { margin: var(--space-3) 0; padding: 0; list-style: none; }
  li { display: flex; gap: var(--space-2); align-items: start; justify-content: space-between; padding: var(--space-3) 0; border-bottom: var(--border-width) solid var(--color-line-1); }
  li > div { min-width: 0; overflow-wrap: anywhere; }
  li p { margin: var(--space-1) 0 0; }
  li > span { flex: none; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-2); text-transform: capitalize; }
  button { padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: inherit; cursor: pointer; }
</style>
