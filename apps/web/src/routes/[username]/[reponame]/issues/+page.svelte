<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import {
    fetchRepositoryIssues,
    type Issue,
    type IssueStateFilter,
  } from '$lib/api/issues';
  import { fetchRepositoryByOwnerAndSlug } from '$lib/api/repos';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  // biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
  import Icon from '$lib/components/Icon.svelte';

  initialiseAuth();

  const username = $derived(page.params.username);
  const reponame = $derived(page.params.reponame);
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let loading = $state(true);
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let error = $state<string | null>(null);
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let provisioningState = $state('');
  let issues = $state<Issue[]>([]);
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let total = $state(0);
  let stateFilter = $state<IssueStateFilter>('all');

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const visibleIssues = $derived(
    stateFilter === 'all'
      ? issues
      : issues.filter((issue) => issue.state === stateFilter),
  );

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const openCount = $derived(
    issues.filter((issue) => issue.state === 'open').length,
  );

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const formatDate = (value: string): string => {
    const date = new Date(value);
    return Number.isNaN(date.getTime())
      ? value
      : date.toLocaleDateString(undefined, {
          year: 'numeric',
          month: 'short',
          day: 'numeric',
        });
  };

  $effect(() => {
    if (authState.status === 'anonymous') {
      void goto('/sign-in', { replaceState: true });
    }
  });

  $effect(() => {
    if (!authState.isAuthenticated || !username || !reponame) return;
    loading = true;
    error = null;
    issues = [];
    total = 0;
    provisioningState = '';

    fetchRepositoryByOwnerAndSlug(username, reponame)
      .then(async (repository) => {
        provisioningState = repository.provisioning_state;
        if (repository.provisioning_state !== 'active') return;
        const result = await fetchRepositoryIssues(repository.id);
        issues = result.items;
        total = result.total;
      })
      .catch((cause: unknown) => {
        error =
          cause instanceof Error ? cause.message : 'Failed to load issues';
      })
      .finally(() => {
        loading = false;
      });
  });
</script>

<svelte:head>
  <title>Issues · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="issues-status" role="status">Loading issues…</div>
{:else if error}
  <div class="issues-status issues-status--error" role="alert">
    <h1>Issues unavailable</h1>
    <p>{error}</p>
    <a href="/{username}/{reponame}">Back to repository</a>
  </div>
{:else}
  <div class="issues-page">
    <nav class="issues-breadcrumbs" aria-label="Repository">
      <a href={`/explore?owner=${encodeURIComponent(username ?? '')}`}>{username}</a>
      <span aria-hidden="true">/</span>
      <a href="/{username}/{reponame}">{reponame}</a>
    </nav>

    <header class="issues-header">
      <div>
        <h1><Icon name="file-text" /> Issues</h1>
        <p class="issues-summary">
          {openCount} open · {total} total
        </p>
      </div>
      <a class="issues-back" href="/{username}/{reponame}">Back to code</a>
    </header>

    <nav class="repo-tabs" aria-label="Repository navigation">
      <a class="repo-tab" href="/{username}/{reponame}"><Icon name="file-text" /> Code</a>
      <a class="repo-tab repo-tab--active" aria-current="page" href="/{username}/{reponame}/issues"><Icon name="file-text" /> Issues</a>
      <a class="repo-tab" href="/{username}/{reponame}/commits"><Icon name="arrow-right" /> Commits</a>
    </nav>

    {#if provisioningState !== 'active'}
      <p class="issues-empty" role="status">
        Repository content is unavailable until provisioning is active.
      </p>
    {:else if issues.length === 0}
      <p class="issues-empty">No issues have been opened in this repository.</p>
    {:else}
      <div class="issues-toolbar">
        <label class="state-filter">
          <span>Filter by state</span>
          <select bind:value={stateFilter}>
            <option value="all">All issues</option>
            <option value="open">Open</option>
            <option value="closed">Closed</option>
          </select>
        </label>
      </div>
      {#if issues.length < total}
        <p class="issues-limit">
          Showing the first {issues.length} of {total} issues.
        </p>
      {/if}

      {#if visibleIssues.length === 0}
        <p class="issues-empty" role="status">
          No {stateFilter} issues in this repository.
        </p>
      {:else}
        <ul class="issue-list">
          {#each visibleIssues as issue (issue.id)}
            <li class="issue-row">
              <span class="issue-state issue-state--{issue.state}">{issue.state}</span>
              <div class="issue-body">
                <h2>{issue.title}</h2>
                {#if issue.body}
                  <p>{issue.body}</p>
                {/if}
                <span class="issue-date">Opened {formatDate(issue.created_at)}</span>
              </div>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .issues-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .issues-status--error { align-content: center; gap: var(--space-3); text-align: center; }
  .issues-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issues-status a, .issues-breadcrumbs a, .issues-back { color: var(--color-signal-1); }
  .issues-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .issues-breadcrumbs { display: flex; gap: var(--space-2); color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .issues-header { display: flex; align-items: start; justify-content: space-between; gap: var(--space-4); margin-top: var(--space-3); }
  .issues-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issues-summary { margin: var(--space-2) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .issues-back { font: 500 var(--type-caption) var(--font-ui); text-decoration: none; }
  .repo-tabs { display: flex; gap: var(--space-1); overflow-x: auto; padding: var(--space-4) 0; border-bottom: 1px solid var(--color-line-1); }
  .repo-tab { display: flex; flex: 0 0 auto; align-items: center; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border-radius: var(--radius-control); color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
  .repo-tab:hover, .repo-tab--active { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .issues-toolbar { display: flex; justify-content: flex-end; margin-top: var(--space-5); }
  .issues-limit { margin: var(--space-2) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); text-align: right; }
  .state-filter { display: flex; align-items: center; gap: var(--space-2); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .state-filter select { min-height: 36px; padding: var(--space-1) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  .issue-list { display: grid; margin: var(--space-3) 0 0; padding: 0; overflow: hidden; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); list-style: none; }
  .issue-row { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: var(--space-3); padding: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  .issue-row:last-child { border-bottom: 0; }
  .issue-state { align-self: start; padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); text-align: center; font: 500 var(--type-caption) var(--font-ui); }
  .issue-state--open { color: var(--color-signal-1); background: var(--color-signal-subtle); }
  .issue-state--closed { color: var(--color-ink-3); background: var(--color-surface-3); }
  .issue-body { min-width: 0; }
  .issue-body h2 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .issue-body p { display: -webkit-box; margin: var(--space-2) 0; overflow: hidden; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); -webkit-box-orient: vertical; -webkit-line-clamp: 3; line-clamp: 3; }
  .issue-date { color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .issues-empty { margin-top: var(--space-5); padding: var(--space-8); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .issues-breadcrumbs a:focus-visible, .issues-back:focus-visible, .repo-tab:focus-visible, .state-filter select:focus-visible, .issues-status a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  @media (max-width: 640px) {
    .issues-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); }
    .issues-header { flex-direction: column; }
    .issue-row { grid-template-columns: 1fr; }
  }
</style>
