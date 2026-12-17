<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import {
    fetchRepositorySearch,
    fetchWorkSearch,
    type WorkSearchKind,
    type WorkSearchResponse,
    repositorySearchQuerySchema,
  } from '$lib/api/search';
  import type { RepositoryResponse } from '$lib/api/repos';
  import Icon from '$lib/components/Icon.svelte';
  import PageNavigation from '$lib/components/PageNavigation.svelte';
  import WorkRow from '$lib/dashboard/WorkRow.svelte';
  import { RequestStatusError } from '$lib/api/request';

  type SearchStatus = 'idle' | 'loading' | 'ready' | 'sign-in' | 'error';
  type ResultKind = 'repository' | WorkSearchKind;

  const resultTypes = [
    { kind: 'repository', label: 'Repositories', singular: 'repository', plural: 'repositories' },
    { kind: 'issue', label: 'Issues', singular: 'issue', plural: 'issues' },
    { kind: 'pull', label: 'Pull requests', singular: 'pull request', plural: 'pull requests' },
  ] as const;

  function searchHref(term: string, kind: ResultKind, number = 1): string {
    const parts = [];
    if (term) parts.push(`q=${encodeURIComponent(term)}`);
    if (kind !== 'repository') parts.push(`kind=${kind}`);
    if (number > 1 && kind !== 'repository') parts.push(`page=${number}`);
    return parts.length ? `/search?${parts.join('&')}` : '/search';
  }

  function requestedPage(raw: string | null): number {
    if (!raw || !/^[0-9]+$/.test(raw)) return 1;
    const number = Number(raw);
    return Number.isSafeInteger(number) && number > 0 ? number : 1;
  }

  const query = $derived((page.url.searchParams.get('q') ?? '').trim());
  const selection = $derived(resultTypes.find(({ kind }) => kind === page.url.searchParams.get('kind')) ?? resultTypes[0]);
  const number = $derived(requestedPage(page.url.searchParams.get('page')));
  const label = $derived(`Search ${selection.plural}`);
  let draft = $state('');
  let results = $state<RepositoryResponse[]>([]);
  let work = $state<WorkSearchResponse | null>(null);
  let status = $state<SearchStatus>('idle');
  let errorMessage = $state<string | null>(null);
  let requestID = 0;

  $effect(() => {
    draft = query;
  });

  $effect(() => {
    const term = query;
    const { kind, plural } = selection;
    const targetPage = kind === 'repository' ? 1 : number;
    const currentRequest = ++requestID;
    results = [];
    work = null;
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
    const controller = new AbortController();
    const failed = (error: unknown) => {
      if (controller.signal.aborted || currentRequest !== requestID) return;
      status = kind === 'pull' && error instanceof RequestStatusError && error.status === 401 ? 'sign-in' : 'error';
      errorMessage = error instanceof Error ? error.message : `Unable to search ${plural}.`;
    };
    if (kind === 'repository') {
      fetchRepositorySearch({ q: validated.data }).then((payload) => {
        if (controller.signal.aborted || currentRequest !== requestID) return;
        results = payload;
        status = 'ready';
      }).catch(failed);
    } else {
      fetchWorkSearch(kind, validated.data, targetPage, controller.signal).then((payload) => {
        if (controller.signal.aborted || currentRequest !== requestID) return;
        work = payload;
        status = 'ready';
      }).catch(failed);
    }
    return () => controller.abort();
  });

  const submitSearch = (event: SubmitEvent): void => {
    event.preventDefault();
    const term = draft.trim();
    void goto(searchHref(term, selection.kind));
  };
</script>

<svelte:head>
  <title>Search — SourceLab</title>
</svelte:head>

<section class="search-page" aria-labelledby="search-title">
  <header class="search-page__header">
    <p class="eyebrow">Discover</p>
    <h1 id="search-title">{label}</h1>
    <p class="search-page__lede">
      Find repositories, issues, and pull requests you can access.
    </p>
  </header>

  <!-- biome-ignore lint/a11y/useSemanticElements: <form role="search"> is a valid search landmark; wrapping it in <search> would only duplicate the landmark. -->
  <form class="search-form" role="search" onsubmit={submitSearch}>
    <label class="sr-only" for="repository-search-input">{label}</label>
    <span class="search-form__icon" aria-hidden="true"><Icon name="search" /></span>
    <input
      id="repository-search-input"
      name="q"
      type="search"
      bind:value={draft}
      maxlength="100"
      placeholder={label}
      autocomplete="off"
    />
    <button type="submit">Search</button>
  </form>

  <nav class="search-types" aria-label="Search result type">
    {#each resultTypes as type (type.kind)}
      <a href={searchHref(query, type.kind)} aria-current={type.kind === selection.kind ? 'page' : undefined}>{type.label}</a>
    {/each}
  </nav>

  <div class="search-results" aria-live="polite">
    {#if status === 'idle'}
      <p class="search-hint">Enter a search term to find {selection.plural}.</p>
    {:else if status === 'loading'}
      <p class="search-hint" role="status">Searching {selection.plural}…</p>
    {:else if status === 'error'}
      <p class="search-error" role="alert">
        {errorMessage ?? `Unable to search ${selection.plural}.`}
      </p>
    {:else if status === 'sign-in'}
      <div class="search-empty">
        <h2>Sign in to search pull requests</h2>
        <a href={`/sign-in?return_to=${encodeURIComponent(searchHref(query, selection.kind, number))}`}>Sign in</a>
      </div>
    {:else if work}
      {#if work.items.length}
        <p class="search-count">{work.total} {work.total === 1 ? selection.singular : selection.plural} found</p>
        <ul class="result-list">
          {#each work.items as result (result.id)}
            <li class="result">
              <WorkRow kind={selection.kind} href={result.href} title={result.title} fullRowLink terminalStateColors
                state={result.draft && result.state === 'open' ? 'Draft' : result.state}
                context={result.number ? `${result.repository} · #${result.number}` : result.repository} />
            </li>
          {/each}
        </ul>
        <PageNavigation label="Search result pages" page={work.page} totalPages={work.total_pages}
          hrefForPage={(target) => searchHref(query, selection.kind, target)} />
      {:else if work.total > 0}
        <div class="search-empty">
          <h2>No results on this page</h2>
          <a href={searchHref(query, selection.kind)}>Go to the first page</a>
        </div>
      {:else}
        <div class="search-empty">
          <h2>No {selection.plural} found</h2>
          <p>No {selection.plural} match “{query}”. Try a different search term.</p>
        </div>
      {/if}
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
    border: var(--border-width) solid var(--color-line-1);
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
    border: var(--border-width) solid var(--color-signal-1);
    border-radius: var(--radius-control);
    color: var(--color-canvas);
    background: var(--color-signal-1);
    font: 500 var(--type-body) var(--font-ui);
    cursor: pointer;
  }

  .search-types { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-4); }
  .search-types a { display: inline-flex; align-items: center; min-height: 44px; padding-inline: var(--space-3); border-bottom: 2px solid transparent; color: var(--color-ink-2); font: 600 var(--type-meta) var(--font-ui); text-decoration: none; }
  .search-types a:hover { color: var(--color-ink-1); }
  .search-types a[aria-current='page'] { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .search-results { margin-top: var(--space-4); }

  .search-hint,
  .search-count {
    color: var(--color-ink-3);
    font: var(--type-caption) var(--font-ui);
  }

  .search-count { margin-bottom: var(--space-3); }

  .search-error {
    padding: var(--space-3);
    border: var(--border-width) solid var(--color-status-error);
    border-radius: var(--radius-control);
    color: var(--color-status-error);
  }

  .search-empty {
    padding: var(--space-6);
    border: var(--border-width) dashed var(--color-line-1);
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
    border: var(--border-width) solid var(--color-line-1);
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
    border: var(--border-width) solid var(--color-line-1);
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
