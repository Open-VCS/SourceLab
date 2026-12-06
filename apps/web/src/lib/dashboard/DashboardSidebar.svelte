<script lang="ts">
  import { tick } from 'svelte';

  import type { Repository } from '$lib/api/repos';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import Icon from '$lib/components/Icon.svelte';
  import {
    filterRepositories,
    // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
    repositoryPath,
  } from '$lib/dashboard/format';

  let {
    repositories,
    // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
    username,
    // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
    loading = false,
    // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
    error = null,
  }: {
    readonly repositories: readonly Repository[];
    readonly username: string;
    readonly loading?: boolean;
    readonly error?: string | null;
  } = $props();

  let searchOpen = $state(false);
  let query = $state('');
  let searchInput = $state<HTMLInputElement | null>(null);

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const filteredRepositories = $derived(
    filterRepositories(repositories, query),
  );

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const toggleSearch = async (): Promise<void> => {
    searchOpen = !searchOpen;
    if (searchOpen) {
      await tick();
      searchInput?.focus();
    }
  };
</script>

<aside class="dashboard-sidebar" aria-label="Personal navigation">
  <section class="profile-card" aria-labelledby="profile-title">
    <div class="avatar" aria-hidden="true">{username.slice(0, 1).toUpperCase()}</div>
    <div>
      <h2 id="profile-title">{username}</h2>
      <p>Your personal account</p>
    </div>
    <a class="icon-button" href="/@me/preferences" aria-label="Account settings">
      <Icon name="settings" />
    </a>
  </section>

  <nav class="side-nav" aria-label="Dashboard sections">
    <a class="side-nav__link side-nav__link--active" href="/dashboard" aria-current="page">
      <Icon name="home" />
      <span>Home</span>
    </a>
    <a class="side-nav__link" href="/explore">
      <Icon name="folder" />
      <span>Repositories</span>
    </a>
  </nav>

  <section class="repository-list" aria-labelledby="repositories-title">
    <div class="section-label">
      <h2 id="repositories-title">Top repositories</h2>
      <button
        class="icon-button"
        type="button"
        aria-label={searchOpen ? 'Close repository search' : 'Search repositories'}
        aria-expanded={searchOpen}
        aria-controls="repository-search"
        onclick={toggleSearch}
      >
        <Icon name={searchOpen ? 'close' : 'search'} />
      </button>
    </div>
    {#if searchOpen}
      <div class="repository-search" id="repository-search">
        <label class="visually-hidden" for="repository-filter">Filter repositories</label>
        <input
          bind:this={searchInput}
          bind:value={query}
          id="repository-filter"
          type="search"
          placeholder="Filter repositories"
          autocomplete="off"
        />
      </div>
    {/if}
    {#if loading}
      <p class="repository-state" aria-live="polite">Loading repositories…</p>
    {:else if error}
      <p class="repository-state repository-state--error" role="alert">{error}</p>
    {:else if repositories.length === 0}
      <p class="repository-state">No repositories yet.</p>
    {:else if filteredRepositories.length === 0}
      <p class="repository-state" role="status">No repositories match “{query}”.</p>
    {:else}
      <ul>
        {#each filteredRepositories as repository (repository.id)}
          <li>
            <a class="repository-link" href={repositoryPath(repository)}>
              <span class="repository-mark" aria-hidden="true"><Icon name="folder" /></span>
              <span class="repository-copy">
                <strong>{repository.slug}</strong>
                <small>{repository.visibility}</small>
              </span>
            </a>
          </li>
        {/each}
      </ul>
    {/if}
    <a class="view-link" href="/explore">View all repositories <Icon name="arrow-right" /></a>
  </section>
</aside>

<style>
  .dashboard-sidebar { display: grid; align-self: start; gap: var(--space-6); }
  .profile-card { display: grid; grid-template-columns: 40px minmax(0, 1fr) auto; gap: var(--space-3); align-items: center; padding-bottom: var(--space-5); border-bottom: 1px solid var(--color-line-1); }
  .avatar { display: grid; width: 40px; height: 40px; place-items: center; border: 1px solid var(--color-signal-1); border-radius: var(--radius-control); color: var(--color-signal-1); background: var(--color-signal-subtle); font: 600 var(--type-subheading) var(--font-ui); }
  .profile-card h2, .profile-card p { margin: 0; }
  .profile-card h2 { overflow: hidden; color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
  .profile-card p { margin-top: var(--space-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .icon-button { display: inline-grid; width: 32px; height: 32px; padding: 0; place-items: center; border: 1px solid transparent; border-radius: var(--radius-control); color: var(--color-ink-3); background: transparent; cursor: pointer; }
  .icon-button:hover { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .side-nav { display: grid; gap: var(--space-1); }
  .side-nav__link { display: flex; align-items: center; gap: var(--space-3); min-height: 40px; padding: var(--space-2) var(--space-3); border-radius: var(--radius-control); color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
  .side-nav__link:hover, .side-nav__link--active { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .section-label { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); }
  .section-label h2 { color: var(--color-ink-1); font: 600 var(--type-caption) var(--font-ui); letter-spacing: 0.04em; text-transform: uppercase; }
  .repository-search { margin-top: var(--space-3); }
  .repository-search input { width: 100%; min-height: 36px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-meta) var(--font-ui); }
  .repository-list ul { display: grid; gap: var(--space-2); margin: var(--space-3) 0 0; padding: 0; list-style: none; }
  .repository-state { margin: var(--space-3) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .repository-state--error { color: var(--color-status-error); }
  .repository-link { display: flex; align-items: center; gap: var(--space-2); padding: var(--space-2); border-radius: var(--radius-control); text-decoration: none; }
  .repository-link:hover { background: var(--color-surface-2); }
  .repository-mark { display: grid; width: 24px; height: 24px; place-items: center; color: var(--color-signal-1); }
  .repository-copy { display: grid; min-width: 0; gap: var(--space-1); }
  .repository-copy strong { overflow: hidden; color: var(--color-ink-2); font: 500 var(--type-meta) var(--font-mono); text-overflow: ellipsis; white-space: nowrap; }
  .repository-copy small { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .view-link { display: inline-flex; align-items: center; gap: var(--space-2); margin-top: var(--space-4); color: var(--color-signal-1); font: 500 var(--type-meta) var(--font-ui); text-decoration: none; }
  .view-link:hover { color: var(--color-signal-2); text-decoration: underline; text-underline-offset: var(--space-1); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

  @media (max-width: 768px) {
    .dashboard-sidebar { grid-template-columns: 1fr 1fr; gap: var(--space-4); }
    .profile-card, .repository-list { grid-column: 1 / -1; }
    .side-nav { grid-column: 1 / -1; grid-row: 2; grid-template-columns: 1fr 1fr; }
  }
</style>
