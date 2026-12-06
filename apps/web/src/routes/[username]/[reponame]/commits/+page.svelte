<script lang="ts">
import { goto } from '$app/navigation';
import { page } from '$app/state';
import { fetchHistory, type HistoryEntry } from '$lib/api/lore';
import { fetchRepositoryByOwnerAndSlug } from '$lib/api/repos';
import { authState, initialiseAuth } from '$lib/auth.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import Icon from '$lib/components/Icon.svelte';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
const selectedRevision = $derived(
  page.url.searchParams.get('revision') ?? '',
);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let loading = $state(true);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let error = $state<string | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let provisioningState = $state('');
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let commits = $state<HistoryEntry[]>([]);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let total = $state(0);

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const isSelected = (revision: string): boolean =>
  selectedRevision !== '' &&
  (revision === selectedRevision || revision.startsWith(selectedRevision));

$effect(() => {
  if (authState.status === 'anonymous')
    void goto('/sign-in', { replaceState: true });
});

$effect(() => {
  if (!authState.isAuthenticated || !username || !reponame) return;
  loading = true;
  error = null;
  commits = [];
  total = 0;

  fetchRepositoryByOwnerAndSlug(username, reponame)
    .then(async (repository) => {
      provisioningState = repository.provisioning_state;
      if (repository.provisioning_state !== 'active') return;
      const history = await fetchHistory(repository.id, 200);
      commits = history.entries;
      total = history.total ?? history.entries.length;
    })
    .catch((cause: unknown) => {
      error =
        cause instanceof Error ? cause.message : 'Failed to load commits';
    })
    .finally(() => {
      loading = false;
    });
});
</script>

<svelte:head>
  <title>Commits · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="commits-status" role="status">Loading commits…</div>
{:else if error}
  <div class="commits-status commits-status--error" role="alert">
    <h1>Commits unavailable</h1>
    <p>{error}</p>
    <a href="/{username}/{reponame}">Back to repository</a>
  </div>
{:else}
  <div class="commits-page">
    <nav class="commits-breadcrumbs" aria-label="Repository">
      <a href={`/explore?owner=${encodeURIComponent(username ?? '')}`}>{username}</a>
      <span aria-hidden="true">/</span>
      <a href="/{username}/{reponame}">{reponame}</a>
    </nav>

    <header class="commits-header">
      <h1><Icon name="file-text" /> Commits</h1>
      <div class="commits-actions">
        <a class="commits-compare" href="/{username}/{reponame}/compare">Compare revisions</a>
        <a class="commits-back" href="/{username}/{reponame}">Back to code</a>
      </div>
    </header>

    {#if provisioningState !== 'active'}
      <p class="commits-empty" role="status">
        Repository content is unavailable until provisioning is active.
      </p>
    {:else if commits.length === 0}
      <p class="commits-empty">No commits yet.</p>
    {:else}
      <div class="commits-summary">
        <span>{total} commit{total !== 1 ? 's' : ''}</span>
        {#if commits.length < total}
          <span>Showing the latest {commits.length} cached revisions.</span>
        {/if}
      </div>
      <ol class="commit-list">
        {#each commits as commit}
          <li class="commit-row" class:commit-row--selected={isSelected(commit.revision)}>
            <a
              class="commit-revision"
              href={`?revision=${encodeURIComponent(commit.revision)}`}
              aria-current={isSelected(commit.revision) ? 'true' : undefined}
            >{commit.revision.slice(0, 8)}</a>
            <span class="commit-summary">{commit.summary}</span>
          </li>
        {/each}
      </ol>
    {/if}
  </div>
{/if}

<style>
  .commits-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .commits-status--error { align-content: center; gap: var(--space-3); text-align: center; }
  .commits-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .commits-status a, .commits-breadcrumbs a, .commits-back { color: var(--color-signal-1); }
  .commits-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .commits-breadcrumbs { display: flex; gap: var(--space-2); color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .commits-header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-top: var(--space-3); padding-bottom: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  .commits-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .commits-actions { display: flex; align-items: center; gap: var(--space-4); }
  .commits-compare, .commits-back { font: 500 var(--type-caption) var(--font-ui); text-decoration: none; }
  .commits-compare { border: 1px solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); }
  .commits-compare:hover { background: var(--color-surface-3); }
  .commits-summary { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-2); margin-top: var(--space-5); padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-1); border-bottom: 0; border-radius: var(--radius-panel) var(--radius-panel) 0 0; color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .commit-list { margin: 0; padding: 0; overflow: hidden; border: 1px solid var(--color-line-1); border-radius: 0 0 var(--radius-panel) var(--radius-panel); background: var(--color-surface-2); list-style: none; }
  .commit-row { display: grid; grid-template-columns: 96px minmax(0, 1fr); gap: var(--space-4); padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  .commit-row:last-child { border-bottom: 0; }
  .commit-row--selected { background: var(--color-surface-selected); }
  .commit-revision { color: var(--color-signal-1); font: var(--type-caption) var(--font-mono); text-decoration: none; }
  .commit-revision:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .commit-summary { overflow-wrap: anywhere; color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .commits-empty { margin-top: var(--space-5); padding: var(--space-8); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .commits-breadcrumbs a:focus-visible, .commits-back:focus-visible, .commits-compare:focus-visible, .commits-status a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  @media (max-width: 640px) { .commits-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } .commits-header { align-items: flex-start; flex-direction: column; } .commit-row { grid-template-columns: 1fr; gap: var(--space-1); } }
</style>
