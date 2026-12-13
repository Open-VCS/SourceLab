<script lang="ts">
  import { instanceInfo } from '$lib/instance-info.svelte';
  import PublicDirectory from '$lib/components/PublicDirectory.svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { fetchUserRepos, type Repository } from '$lib/api/repos';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import { filterRepositories, repositoryPath } from '$lib/dashboard/format';
  import { formatRelativeTime } from '$lib/format-date';



  initialiseAuth();
  const publicBrowse = $derived(['explore_repositories', 'product_showcase'].includes(instanceInfo.landingMode));

  let repositories = $state<Repository[]>([]);
  let loading = $state(true);
  let error = $state<string | null>(null);

  // Read `page.url` only inside effects: accessing it eagerly during component
  // initialisation crashes prerendered SSR builds.
  let query = $state('');
  // Plain (non-reactive) tracker so local typing is never overwritten, while a
  // new owner link clicked on this same route still re-applies the filter.
  let appliedOwner = '';

  $effect(() => {
    // Owner links on other pages land here as `/explore?owner=<owner>`.
    const owner = page.url.searchParams.get('owner')?.trim() ?? '';
    if (owner === appliedOwner) return;
    appliedOwner = owner;
    if (owner.length > 0) query = owner;
  });

  const filteredRepositories = $derived(
    filterRepositories(repositories, query),
  );

  const loadRepositories = async (): Promise<void> => {
    loading = true;
    error = null;
    try {
      repositories = await fetchUserRepos();
    } catch (cause: unknown) {
      error =
        cause instanceof Error ? cause.message : 'Unable to load repositories';
    } finally {
      loading = false;
    }
  };

  $effect(() => {
    if (!authState.isAuthenticated) return;
    void loadRepositories();
  });

  $effect(() => {
    if (authState.status === 'anonymous' && instanceInfo.ready && !publicBrowse) {
      void goto('/sign-in', { replaceState: true });
    }
  });
</script>

<svelte:head>
  <title>Repositories — {instanceInfo.name}</title>
  <meta name="description" content="Browse the repositories in your SourceLab workspace." />
</svelte:head>

{#if authState.status === 'loading'}
  <section class="explore-loading" aria-live="polite" aria-busy="true">
    <p>Loading your repositories…</p>
  </section>
{:else if authState.status === 'anonymous' && publicBrowse}
  <PublicDirectory />
{:else if authState.isAuthenticated}
  <div class="explore-page">
    <header class="explore-header">
      <p class="eyebrow">Your workspace</p>
      <h1>Repositories</h1>
      <p class="explore-copy">
        Browse repositories you own or have access to.
      </p>
      <div class="explore-actions">
        {#if instanceInfo.canCreateRepository}<a class="button" href="/repositories/new"><Icon name="plus" /> New repository</a>{/if}
        <a class="button button--quiet" href="/dashboard">Back to dashboard</a>
      </div>
    </header>

    <section class="repository-section" aria-labelledby="repository-list-title" aria-busy={loading}>
      <div class="section-heading">
        <h2 id="repository-list-title">All repositories</h2>
        <span>{loading ? 'Loading' : `${repositories.length} total`}</span>
      </div>

      <label class="filter-field" for="repository-filter">
        <Icon name="search" />
        <span class="visually-hidden">Filter repositories</span>
        <input
          id="repository-filter"
          bind:value={query}
          type="search"
          placeholder="Filter by name, owner, or visibility"
          autocomplete="off"
        />
      </label>

      {#if loading}
        <p class="state-message" aria-live="polite">Loading repositories…</p>
      {:else if error}
        <div class="state-message state-message--error" role="alert">
          <p>{error}</p>
          <button class="retry-button" type="button" onclick={loadRepositories}>Retry</button>
        </div>
      {:else if repositories.length === 0}
        <div class="state-message">
          <p>You do not have any repositories yet.</p>
          {#if instanceInfo.canCreateRepository}<a class="text-link" href="/repositories/new">Create your first repository <Icon name="arrow-right" /></a>{/if}
        </div>
      {:else if filteredRepositories.length === 0}
        <p class="state-message" role="status">No repositories match “{query}”.</p>
      {:else}
        <ul class="repository-grid">
          {#each filteredRepositories as repository (repository.id)}
            <li>
              <a class="repository-card" href={repositoryPath(repository)}>
                <div class="repository-card__header">
                  <h3><Icon name="folder" /> {repository.slug}</h3>
                  <span class="visibility">{repository.visibility}</span>
                </div>
                <p class="owner">{repository.owner}</p>
                <p class="description">{repository.description || 'No description provided.'}</p>
                <div class="repository-card__footer">
                  <span>Created <time datetime={repository.created_at}>{formatRelativeTime(repository.created_at)}</time></span>
                  {#if repository.archived}
                    <span class="archived">Archived</span>
                  {/if}
                </div>
              </a>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  </div>
{/if}

<style>
  .explore-loading {
    display: grid;
    min-height: 50vh;
    place-items: center;
    color: var(--color-ink-3);
    font: var(--type-body) var(--font-ui);
  }

  .explore-page {
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: var(--space-8) auto var(--space-16);
  }

  .explore-header { padding-bottom: var(--space-6); border-bottom: var(--border-width) solid var(--color-line-1); }
  .eyebrow { margin: 0 0 var(--space-3); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: 0.12em; text-transform: uppercase; }
  h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); letter-spacing: -0.04em; }
  .explore-copy { max-width: 640px; margin: var(--space-3) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .explore-actions { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-5); }
  .button { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-4); border: var(--border-width) solid var(--color-signal-1); border-radius: var(--radius-control); color: var(--color-signal-1); background: transparent; font: 600 var(--type-meta) var(--font-ui); text-decoration: none; }
  .button:hover { color: var(--color-canvas); background: var(--color-signal-1); }
  .button--quiet { border-color: var(--color-line-2); color: var(--color-ink-2); }
  .button--quiet:hover { color: var(--color-ink-1); background: var(--color-surface-3); }

  .repository-section { padding-top: var(--space-8); }
  .section-heading { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); }
  .section-heading h2 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-caption) var(--font-ui); letter-spacing: 0.04em; text-transform: uppercase; }
  .section-heading span { color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }

  .filter-field { display: flex; align-items: center; gap: var(--space-3); max-width: 520px; min-height: 44px; margin-top: var(--space-4); padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-3); background: var(--color-surface-2); }
  .filter-field:focus-within { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }
  .filter-field input { min-width: 0; flex: 1; border: 0; outline: 0; color: var(--color-ink-1); background: transparent; font: var(--type-body) var(--font-ui); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

  .state-message { margin: var(--space-4) 0 0; padding: var(--space-4); border: var(--border-width) dashed var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .state-message p { margin: 0 0 var(--space-3); }
  .state-message--error { color: var(--color-status-error); }
  .retry-button { min-height: 32px; padding: var(--space-1) var(--space-3); border: var(--border-width) solid currentColor; border-radius: var(--radius-control); color: var(--color-ink-1); background: transparent; font: 600 var(--type-caption) var(--font-ui); cursor: pointer; }
  .text-link { display: inline-flex; align-items: center; gap: var(--space-2); color: var(--color-signal-1); font: 500 var(--type-meta) var(--font-ui); text-decoration: none; }
  .text-link:hover { color: var(--color-signal-2); text-decoration: underline; text-underline-offset: var(--space-1); }

  .repository-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-3); margin: var(--space-5) 0 0; padding: 0; list-style: none; }
  .repository-card { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2); padding: var(--space-5); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); color: inherit; background: var(--color-surface-1); text-decoration: none; }
  .repository-card:hover { border-color: var(--color-line-2); background: var(--color-surface-3); }
  .repository-card__header { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--space-3); }
  .repository-card h3 { min-width: 0; margin: 0; color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); overflow-wrap: anywhere; }
  .repository-card:hover h3 { color: var(--color-signal-1); text-decoration: underline; text-underline-offset: var(--space-1); }
  .visibility, .archived { flex: none; padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-ink-2); background: var(--color-surface-3); font: 600 var(--type-caption) var(--font-ui); text-transform: capitalize; white-space: nowrap; }
  .archived { color: var(--color-status-attention); }
  .owner, .description { overflow-wrap: anywhere; }
  .owner { margin: 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .description { margin: 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .repository-card__footer { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); margin-top: var(--space-2); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }

  @media (max-width: 720px) {
    .repository-grid { grid-template-columns: minmax(0, 1fr); }
    .repository-card { padding: var(--space-4); }
  }
  .button:not(.button--quiet) { color: var(--color-canvas); background: var(--color-ink-1); border-color: transparent; }
  .button:not(.button--quiet):hover { background: var(--color-signal-1); }
  .repository-card h3 :global(svg) { color: var(--color-signal-1); vertical-align: middle; }
  @media (min-width: 860px) {
    .explore-header { display: grid; grid-template-columns: 1fr auto; }
    .explore-actions { grid-column: 2; grid-row: 1 / span 3; align-self: center; }
    .repository-grid { grid-template-columns: 1fr; gap: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); overflow: hidden; }
    li + li { border-top: var(--border-width) solid var(--color-line-1); }
    .repository-card { border: none; border-radius: 0; grid-template-columns: minmax(0,1fr) minmax(0,1.2fr) auto; align-items: center; gap: 4px 36px; }
    .repository-card:focus-visible { outline-offset: -3px; }
    .owner { grid-column: 1; padding-left: 24px; }
    .description { grid-column: 2; grid-row: 1 / span 2; }
    .repository-card__footer { grid-column: 3; grid-row: 1 / span 2; }
  }
</style>
