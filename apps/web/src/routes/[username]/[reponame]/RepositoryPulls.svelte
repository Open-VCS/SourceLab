<script lang="ts">
import { page } from '$app/state';
import { goto } from '$app/navigation';
import WorkSearch from '$lib/repositories/WorkSearch.svelte';
import { correctedWorkListPage, workListHref, workListPage, workListPageHref } from '$lib/repositories/work-list';
import Icon from '$lib/components/Icon.svelte';
import PageNavigation from '$lib/components/PageNavigation.svelte';
import WorkFilters from '$lib/dashboard/WorkFilters.svelte';
import WorkRow from '$lib/dashboard/WorkRow.svelte';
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
let visiblePage = $state(1);
let totalPages = $state(0);
let loading = $state(true);
let error = $state(false);
let retryRequests = $state(0);

const searchQuery = $derived(page.url.searchParams.get('q')?.trim() ?? '');
const requestedPage = $derived(workListPage(page.url.searchParams.get('page')));
const requestedState = $derived(page.url.searchParams.get('state'));
const status = $derived(requestedState === 'closed' || requestedState === 'merged' ? 'closed' : 'open');

$effect(() => {
  const current = new AbortController();
  void retryRequests;
  void load(repoId, status, searchQuery, requestedPage, current.signal);
  return () => current.abort();
});

async function load(repository: string, state: RepositoryPullState, q: string, number: number, signal: AbortSignal): Promise<void> {
  loading = true;
  error = false;
  try {
    const result = await fetchRepositoryPulls(repository, { page: number, state, q }, signal);
    if (signal.aborted) return;
    const corrected = correctedWorkListPage(page.url, result.total_pages);
    if (corrected) {
      await goto(corrected, { replaceState: true, reset: false });
      if (signal.aborted || number > Math.max(1, result.total_pages)) return;
    }
    results = result.items;
    visiblePage = result.page;
    totalPages = result.total_pages;
  } catch {
    if (!signal.aborted) error = true;
  } finally {
    if (!signal.aborted) loading = false;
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
  <div class="pull-search">
    <WorkSearch label="Search pull requests" query={searchQuery}
      onSearch={(q) => { void goto(workListHref(page.url, { q }), { reset: false }); }} />
  </div>
  <WorkFilters label="Pull request status" current="page" active={status} filters={[
    { key: 'open', label: 'Open', href: workListHref(page.url, { state: null }) },
    { key: 'closed', label: 'Closed', href: workListHref(page.url, { state: 'closed' }) },
  ]} />
  {#if loading}
    <p role="status">Loading pull requests…</p>
  {:else if error}
    <p role="alert">Could not load pull requests.</p>
    <button type="button" onclick={() => { retryRequests++; }}>Retry</button>
  {:else if results.length === 0}
    <p role="status">No {status} pull requests{searchQuery ? ' match your search' : ''}.</p>
  {:else}
    <ul>
      {#each results as pull (pull.id)}
        <li>
          <WorkRow kind="pull" fullRowLink terminalStateColors href={`${repositoryHref}/pulls/${encodeURIComponent(pull.id)}`} title={pull.title}
            state={pull.draft && pull.state === 'open' ? 'Draft' : pull.state}>
            {#snippet context()}{#if pull.number}<span>#{pull.number}</span> · {/if}<code>{pull.source_branch}</code> → <code>{pull.target_branch}</code>{/snippet}
          </WorkRow>
        </li>
      {/each}
    </ul>
  {/if}
  <PageNavigation label="Pull request pages" page={visiblePage} {totalPages}
    busy={loading || error} hrefForPage={(number) => workListPageHref(page.url, number)} />
</section>

<style>
  .repository-pulls { padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  h2 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); }
  a { color: var(--color-signal-1); font-weight: 650; }
  .pulls-heading { margin-bottom: var(--space-2); display: flex; justify-content: space-between; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .pull-action {
    display: inline-flex; align-items: center; justify-content: center; gap: var(--space-2); min-height: 40px; max-width: 100%;
    padding: var(--space-1) var(--space-3); border: var(--border-width) solid var(--color-signal-1); border-radius: var(--radius-control);
    color: var(--color-canvas); background: var(--color-signal-1); text-decoration: none;
  }
  .pull-action:hover { background: var(--color-signal-2); border-color: var(--color-signal-2); }
  .pull-search { margin: var(--space-3) 0; }
  .branch-help a { white-space: nowrap; }
  ul { margin: 0; padding: 0; list-style: none; }
  li + li { border-top: var(--border-width) solid var(--color-line-1); }
  button { padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: inherit; cursor: pointer; }
</style>
