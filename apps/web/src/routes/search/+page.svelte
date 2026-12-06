<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import {
    fetchRepositorySearch,
    repositorySearchQuerySchema,
  } from '$lib/api/search';
  import type { RepositoryResponse } from '$lib/api/repos';
  // biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
  import Icon from '$lib/components/Icon.svelte';

  type SearchStatus = 'idle' | 'loading' | 'ready' | 'error';

  const query = $derived((page.url.searchParams.get('q') ?? '').trim());
  let draft = $state('');
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let results = $state<RepositoryResponse[]>([]);
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let status = $state<SearchStatus>('idle');
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let errorMessage = $state<string | null>(null);
  let requestID = 0;

  $effect(() => {
    draft = query;
  });

  $effect(() => {
    const term = query;
    const currentRequest = ++requestID;
    if (term === '') {
      results = [];
      status = 'idle';
      errorMessage = null;
      return;
    }

    const validated = repositorySearchQuerySchema.safeParse(term);
    if (!validated.success) {
      results = [];
      status = 'error';
      errorMessage =
        validated.error.issues[0]?.message ??
        'Search terms must be at most 100 characters';
      return;
    }

    status = 'loading';
    errorMessage = null;
    fetchRepositorySearch({ q: validated.data })
      .then((payload) => {
        if (currentRequest !== requestID) return;
        results = payload;
        status = 'ready';
      })
      .catch((error: unknown) => {
        if (currentRequest !== requestID) return;
        results = [];
        status = 'error';
        errorMessage =
          error instanceof Error ? error.message : 'Repository search failed';
      });
  });

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const submitSearch = (event: SubmitEvent): void => {
    event.preventDefault();
    const term = draft.trim();
    goto(term === '' ? '/search' : `/search?q=${encodeURIComponent(term)}`);
  };
</script>

<svelte:head>
  <title>Search — SourceLab</title>
</svelte:head>

<section class="search-page" aria-labelledby="search-title">
  <header class="search-page__header">
    <p class="eyebrow">Discover</p>
    <h1 id="search-title">Search repositories</h1>
    <p class="search-page__lede">
      Find repositories by name, description, or owner.
    </p>
  </header>

  <form class="search-form" role="search" onsubmit={submitSearch}>
    <label class="sr-only" for="repository-search-input">Search repositories</label>
    <span class="search-form__icon" aria-hidden="true"><Icon name="search" /></span>
    <input
      id="repository-search-input"
      name="q"
      type="search"
      bind:value={draft}
      maxlength="100"
      placeholder="Search repositories"
      autocomplete="off"
    />
    <button type="submit">Search</button>
  </form>

  <div class="search-results" aria-live="polite">
    {#if status === 'idle'}
      <p class="search-hint">Enter a search term to find repositories.</p>
    {:else if status === 'loading'}
      <p class="search-hint" role="status">Searching repositories…</p>
    {:else if status === 'error'}
      <p class="search-error" role="alert">
        {errorMessage ?? 'Repository search failed.'}
      </p>
    {:else if results.length === 0}
      <div class="search-empty">
        <h2>No repositories found</h2>
        <p>No repositories match “{query}”. Try a different search term.</p>
      </div>
    {:else}
      <p class="search-count">
        {results.length}
        {results.length === 1 ? 'repository' : 'repositories'} found
      </p>
      <ul class="result-list">
        {#each results as repository (repository.id)}
          <li class="result">
            <div class="result__heading">
              <a class="result__name" href="/{repository.owner}/{repository.slug}">
                <Icon name="folder" />
                <span>{repository.owner}/{repository.slug}</span>
              </a>
              <span class="result__visibility" data-visibility={repository.visibility}>
                {repository.visibility}
              </span>
            </div>
            {#if repository.description}
              <p class="result__description">{repository.description}</p>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </div>
</section>

<style>
  .search-page {
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: 0 auto;
    padding: var(--space-8) 0 var(--space-12);
  }

  .search-page__header { margin-bottom: var(--space-6); }

  .search-page__lede {
    margin-top: var(--space-2);
    color: var(--color-ink-2);
  }

  .search-form {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: var(--space-2);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }

  .search-form:focus-within { border-color: var(--color-signal-1); }

  .search-form__icon {
    display: inline-flex;
    padding-left: var(--space-2);
    color: var(--color-ink-3);
  }

  .search-form input {
    flex: 1;
    min-width: 0;
    min-height: 40px;
    border: 0;
    color: var(--color-ink-1);
    background: transparent;
    font: var(--type-body) var(--font-ui);
  }

  .search-form input:focus { outline: none; }

  .search-form button {
    min-height: 40px;
    padding: var(--space-2) var(--space-4);
    border: 1px solid var(--color-signal-1);
    border-radius: var(--radius-control);
    color: var(--color-canvas);
    background: var(--color-signal-1);
    font: 500 var(--type-body) var(--font-ui);
    cursor: pointer;
  }

  .search-results { margin-top: var(--space-6); }

  .search-hint,
  .search-count {
    color: var(--color-ink-3);
    font: var(--type-caption) var(--font-ui);
  }

  .search-count { margin-bottom: var(--space-3); }

  .search-error {
    padding: var(--space-3);
    border: 1px solid var(--color-status-error);
    border-radius: var(--radius-control);
    color: var(--color-status-error);
  }

  .search-empty {
    padding: var(--space-6);
    border: 1px dashed var(--color-line-1);
    border-radius: var(--radius-panel);
    text-align: center;
  }

  .search-empty p {
    margin-top: var(--space-2);
    color: var(--color-ink-2);
  }

  .result-list {
    display: grid;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .result {
    padding: var(--space-4);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }

  .result__heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .result__name {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    color: var(--color-signal-1);
    font-weight: 600;
    text-decoration: none;
  }

  .result__name:hover { text-decoration: underline; }

  .result__visibility {
    padding: 2px var(--space-2);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-pill);
    color: var(--color-ink-3);
    font: var(--type-caption) var(--font-ui);
    text-transform: capitalize;
  }

  .result__description {
    margin-top: var(--space-2);
    color: var(--color-ink-2);
  }

  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }
</style>
