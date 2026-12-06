<script lang="ts">
  import { goto } from '$app/navigation';
  import { fetchReadiness } from '$lib/api/client';
  import type { ReadinessResponse } from '$lib/api/health';
  import { fetchUserIssues, type Issue } from '$lib/api/issues';
  import { fetchUserPulls, type PullRequest } from '$lib/api/pulls';
  import { fetchUserRepos, type Repository } from '$lib/api/repos';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import Icon from '$lib/components/Icon.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import DashboardSidebar from '$lib/dashboard/DashboardSidebar.svelte';
  import {
    computeDashboardStats,
    findRepositoryByQuery,
    // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
    formatRelativeTime,
    isOpenState,
    repositoryLabel,
    repositoryPath,
  } from '$lib/dashboard/format';

  export const prerender = false;

  initialiseAuth();

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const username = $derived(authState.user?.username ?? 'there');
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const greeting = $derived.by(() => {
    const hour = new Date().getHours();
    if (hour < 12) return 'Good morning';
    if (hour < 18) return 'Good afternoon';
    return 'Good evening';
  });

  let repos = $state<Repository[]>([]);
  let issues = $state<Issue[]>([]);
  let pullRequests = $state<PullRequest[]>([]);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let reposLoading = $state(false);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let issuesLoading = $state(false);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let pullsLoading = $state(false);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let reposError = $state<string | null>(null);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let issuesError = $state<string | null>(null);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let pullsError = $state<string | null>(null);

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let readiness = $state<ReadinessResponse | null>(null);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let readinessLoading = $state(false);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let readinessError = $state<string | null>(null);

  let promptQuery = $state('');
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let promptMessage = $state<string | null>(null);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let promptError = $state(false);
  let promptInput = $state<HTMLInputElement | null>(null);

  const errorMessage = (cause: unknown, fallback: string): string =>
    cause instanceof Error ? cause.message : fallback;

  const loadRepos = async (): Promise<void> => {
    reposLoading = true;
    reposError = null;
    try {
      repos = await fetchUserRepos();
    } catch (cause: unknown) {
      reposError = errorMessage(cause, 'Unable to load repositories');
    } finally {
      reposLoading = false;
    }
  };

  const loadIssues = async (): Promise<void> => {
    issuesLoading = true;
    issuesError = null;
    try {
      issues = await fetchUserIssues();
    } catch (cause: unknown) {
      issuesError = errorMessage(cause, 'Unable to load issues');
    } finally {
      issuesLoading = false;
    }
  };

  const loadPulls = async (): Promise<void> => {
    pullsLoading = true;
    pullsError = null;
    try {
      pullRequests = await fetchUserPulls();
    } catch (cause: unknown) {
      pullsError = errorMessage(cause, 'Unable to load pull requests');
    } finally {
      pullsLoading = false;
    }
  };

  const loadReadiness = async (): Promise<void> => {
    readinessLoading = true;
    readinessError = null;
    try {
      readiness = await fetchReadiness();
    } catch (cause: unknown) {
      readinessError = errorMessage(cause, 'Unable to load platform status');
    } finally {
      readinessLoading = false;
    }
  };

  $effect(() => {
    if (!authState.isAuthenticated) return;
    void loadRepos();
    void loadIssues();
    void loadPulls();
    void loadReadiness();
  });

  $effect(() => {
    if (authState.status === 'anonymous') {
      void goto('/sign-in', { replaceState: true });
    }
  });

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const stats = $derived(computeDashboardStats(repos, issues, pullRequests));
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const repositoryById = $derived(
    new Map(repos.map((repository) => [repository.id, repository])),
  );
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const newestRepository = $derived(
    [...repos].sort(
      (left, right) => Date.parse(right.created_at) - Date.parse(left.created_at),
    )[0] ?? null,
  );

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handlePromptInput = (): void => {
    promptMessage = null;
    promptError = false;
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handlePromptSubmit = (event: SubmitEvent): void => {
    event.preventDefault();
    if (promptQuery.trim().length === 0) {
      promptError = true;
      promptMessage =
        repos.length === 0
          ? 'You do not have any repositories to open yet.'
          : 'Type a repository name to open it.';
      return;
    }

    const repository = findRepositoryByQuery(repos, promptQuery);
    if (!repository) {
      promptError = true;
      promptMessage =
        repos.length === 0
          ? 'You do not have any repositories to open yet.'
          : `No repository matches “${promptQuery.trim()}”. Try another name.`;
      return;
    }

    promptError = false;
    promptMessage = null;
    void goto(repositoryPath(repository));
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handleShortcut = (event: KeyboardEvent): void => {
    if (
      (event.metaKey || event.ctrlKey) &&
      !event.altKey &&
      event.key.toLowerCase() === 'k'
    ) {
      event.preventDefault();
      promptInput?.focus();
    }
  };
</script>

<svelte:window onkeydown={handleShortcut} />

<svelte:head>
  <title>Dashboard — SourceLab</title>
  <meta name="description" content="Your SourceLab repository dashboard." />
</svelte:head>

{#if authState.status === 'loading'}
  <section class="dashboard-loading" aria-live="polite" aria-busy="true">
    <p>Loading your dashboard…</p>
  </section>
{:else if authState.isAuthenticated}
  <div class="dashboard-shell">
    <DashboardSidebar repositories={repos} {username} loading={reposLoading} error={reposError} />

    <div class="dashboard-main">
      <section class="welcome-section" aria-labelledby="dashboard-title">
        <p class="eyebrow">Your workspace</p>
        <h1 id="dashboard-title">{greeting}, {username}!</h1>
        <p class="welcome-copy">
          Jump straight to one of your repositories, or start a new thread of source work.
        </p>

        <form class="prompt-form" role="search" aria-label="Find a repository" onsubmit={handlePromptSubmit}>
          <label class="prompt-label" for="dashboard-prompt">Jump to a repository</label>
          <div class="prompt-field">
            <Icon name="search" />
            <input
              id="dashboard-prompt"
              bind:this={promptInput}
              bind:value={promptQuery}
              oninput={handlePromptInput}
              type="search"
              placeholder="Search by repository name"
              autocomplete="off"
              aria-describedby="dashboard-prompt-hint"
              list="dashboard-repositories"
            />
            <datalist id="dashboard-repositories">
              {#each repos as repository (repository.id)}
                <option value={repositoryLabel(repository)}>{repository.description || repository.visibility}</option>
              {/each}
            </datalist>
            <kbd aria-hidden="true">⌘K</kbd>
            <button class="prompt-submit" type="submit">Open</button>
          </div>
          <p id="dashboard-prompt-hint" class="prompt-hint">
            Enter a repository name such as owner/name. Press ⌘K or Ctrl K to focus this field.
          </p>
          {#if promptMessage}
            <p
              class="prompt-message"
              class:prompt-message--error={promptError}
              role={promptError ? 'alert' : 'status'}
            >
              {promptMessage}
            </p>
          {/if}
        </form>
      </section>

      <section class="stats-section" aria-labelledby="stats-title">
        <div class="section-heading">
          <h2 id="stats-title">At a glance</h2>
          <span>Live from your workspace</span>
        </div>
        <dl class="stat-grid">
          <div class="stat-card">
            <dt>Repositories</dt>
            <dd>{reposLoading || reposError ? '—' : stats.repositories}</dd>
            <p>{reposError ? 'Unavailable' : `${stats.publicRepositories} public · ${stats.privateRepositories} private`}</p>
          </div>
          <div class="stat-card">
            <dt>Open issues</dt>
            <dd>{issuesLoading || issuesError ? '—' : stats.openIssues}</dd>
            <p>{issuesError ? 'Unavailable' : `${issues.length} assigned in total`}</p>
          </div>
          <div class="stat-card">
            <dt>Open pull requests</dt>
            <dd>{pullsLoading || pullsError ? '—' : stats.openPullRequests}</dd>
            <p>{pullsError ? 'Unavailable' : `${pullRequests.length} assigned in total`}</p>
          </div>
        </dl>
      </section>

      <section class="quick-actions" aria-labelledby="quick-actions-title">
        <div class="section-heading">
          <h2 id="quick-actions-title">Quick actions</h2>
          <span>Start with an intention</span>
        </div>
        <div class="action-grid">
          <a class="action-button" href="/repositories/new">
            <Icon name="plus" /><span>New repository</span>
          </a>
          <a class="action-button" href="/explore">
            <Icon name="folder" /><span>Your repositories</span>
          </a>
          <a class="action-button" href="/@me/preferences">
            <Icon name="settings" /><span>Account settings</span>
          </a>
        </div>
      </section>

      <section class="activity-section" aria-labelledby="pull-requests-title" aria-busy={pullsLoading}>
        <div class="section-heading">
          <h2 id="pull-requests-title">Pull requests</h2>
          <span>{pullsLoading ? 'Loading' : `${pullRequests.length} assigned`}</span>
        </div>
        {#if pullsLoading}
          <p class="state-message" aria-live="polite">Loading pull requests…</p>
        {:else if pullsError}
          <div class="state-message state-message--error" role="alert">
            <p>{pullsError}</p>
            <button class="retry-button" type="button" onclick={loadPulls} aria-label="Retry loading pull requests">
              Retry
            </button>
          </div>
        {:else if pullRequests.length === 0}
          <p class="state-message">No pull requests assigned to you yet.</p>
        {:else}
          <ul class="activity-list">
            {#each pullRequests as pullRequest (pullRequest.id)}
              {@const repository = repositoryById.get(pullRequest.repository_id)}
              <li>
                <article class="activity-card">
                  <div class="activity-card__icon activity-card__icon--review" aria-hidden="true">↗</div>
                  <div class="activity-card__body">
                    <h3>
                      {#if repository}
                        <a class="activity-link" href={repositoryPath(repository)}>{pullRequest.title}</a>
                      {:else}
                        {pullRequest.title}
                      {/if}
                    </h3>
                    <p>
                      <span class="mono">{repository ? repositoryLabel(repository) : `repo ${pullRequest.repository_id.slice(0, 8)}`}</span>
                      ·
                      <time datetime={pullRequest.updated_at}>{formatRelativeTime(pullRequest.updated_at)}</time>
                    </p>
                  </div>
                  <div class="activity-card__meta">
                    <span
                      class="status"
                      class:status--open={isOpenState(pullRequest.state)}
                      class:status--closed={pullRequest.state.toLowerCase() === 'closed'}
                    >{pullRequest.state}</span>
                  </div>
                </article>
              </li>
            {/each}
          </ul>
        {/if}
      </section>

      <section class="activity-section" aria-labelledby="issues-title" aria-busy={issuesLoading}>
        <div class="section-heading">
          <h2 id="issues-title">Issues</h2>
          <span>{issuesLoading ? 'Loading' : `${issues.length} assigned`}</span>
        </div>
        {#if issuesLoading}
          <p class="state-message" aria-live="polite">Loading issues…</p>
        {:else if issuesError}
          <div class="state-message state-message--error" role="alert">
            <p>{issuesError}</p>
            <button class="retry-button" type="button" onclick={loadIssues} aria-label="Retry loading issues">
              Retry
            </button>
          </div>
        {:else if issues.length === 0}
          <p class="state-message">No issues assigned to you yet.</p>
        {:else}
          <ul class="activity-list">
            {#each issues as issue (issue.id)}
              {@const repository = repositoryById.get(issue.repository_id)}
              <li>
                <article class="activity-card">
                  <div class="activity-card__icon activity-card__icon--issue" aria-hidden="true">#</div>
                  <div class="activity-card__body">
                    <h3>
                      {#if repository}
                        <a class="activity-link" href={repositoryPath(repository)}>{issue.title}</a>
                      {:else}
                        {issue.title}
                      {/if}
                    </h3>
                    <p>
                      <span class="mono">{repository ? repositoryLabel(repository) : `repo ${issue.repository_id.slice(0, 8)}`}</span>
                      ·
                      <time datetime={issue.created_at}>{formatRelativeTime(issue.created_at)}</time>
                    </p>
                  </div>
                  <div class="activity-card__meta">
                    <span
                      class="status"
                      class:status--open={isOpenState(issue.state)}
                      class:status--closed={issue.state.toLowerCase() === 'closed'}
                    >{issue.state}</span>
                  </div>
                </article>
              </li>
            {/each}
          </ul>
        {/if}
      </section>
    </div>

    <aside class="dashboard-rail" aria-label="Workspace status">
      <section class="rail-card" aria-labelledby="platform-status-title">
        <div class="section-heading">
          <h2 id="platform-status-title">Platform status</h2>
          {#if readiness && !readinessLoading && !readinessError}
            <span class="readiness-badge readiness-badge--{readiness.status}">{readiness.status}</span>
          {/if}
        </div>
        {#if readinessLoading}
          <p class="rail-state" aria-live="polite">Checking platform status…</p>
        {:else if readinessError}
          <div class="rail-state rail-state--error" role="alert">
            <p>{readinessError}</p>
            <button class="retry-button" type="button" onclick={loadReadiness} aria-label="Retry loading platform status">
              Retry
            </button>
          </div>
        {:else if readiness}
          <p class="rail-copy">SourceLab {readiness.version} reports a {readiness.status} service.</p>
          {#if readiness.components.length > 0}
            <ul class="component-list">
              {#each readiness.components as component (component.name)}
                <li>
                  <span class="component-name">{component.name}</span>
                  <span class="component-state component-state--{component.status}">
                    {component.status === 'ready' ? 'Ready' : 'Not ready'}
                  </span>
                  {#if component.message}
                    <small>{component.message}</small>
                  {/if}
                </li>
              {/each}
            </ul>
          {:else}
            <p class="rail-copy">No component diagnostics were reported.</p>
          {/if}
        {:else}
          <p class="rail-state">No platform status is available.</p>
        {/if}
      </section>

      <section class="rail-card" aria-labelledby="workspace-title">
        <div class="section-heading">
          <h2 id="workspace-title">Workspace</h2>
        </div>
        {#if reposLoading}
          <p class="rail-state" aria-live="polite">Loading workspace summary…</p>
        {:else if reposError}
          <p class="rail-state rail-state--error">Repository summary unavailable.</p>
        {:else if repos.length === 0}
          <p class="rail-copy">You have not created a repository yet.</p>
          <a class="rail-link" href="/repositories/new">Create your first repository <Icon name="arrow-right" /></a>
        {:else}
          <dl class="workspace-list">
            <div>
              <dt>Public</dt>
              <dd>{stats.publicRepositories}</dd>
            </div>
            <div>
              <dt>Private</dt>
              <dd>{stats.privateRepositories}</dd>
            </div>
          </dl>
          {#if newestRepository}
            <p class="rail-copy">
              Newest: <a class="rail-link" href={repositoryPath(newestRepository)}>{newestRepository.slug}</a>
              <span class="rail-meta">created {formatRelativeTime(newestRepository.created_at)}</span>
            </p>
          {/if}
          <a class="rail-link" href="/explore">Browse all repositories <Icon name="arrow-right" /></a>
        {/if}
      </section>
    </aside>
  </div>
{/if}

<style>
  .dashboard-loading {
    display: grid;
    min-height: 50vh;
    place-items: center;
    color: var(--color-ink-3);
    font: var(--type-body) var(--font-ui);
  }

  .dashboard-shell {
    display: grid;
    grid-template-columns: 220px minmax(0, 1fr) 260px;
    gap: var(--space-8);
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: var(--space-8) auto var(--space-16);
  }

  .dashboard-main { min-width: 0; }
  .dashboard-rail { display: grid; align-self: start; gap: var(--space-6); }

  .section-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }
  .section-heading h2 {
    margin: 0;
    color: var(--color-ink-1);
    font: 600 var(--type-caption) var(--font-ui);
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }
  .section-heading span {
    margin: 0;
    color: var(--color-ink-3);
    font: var(--type-caption) var(--font-mono);
  }

  .welcome-section { padding: var(--space-6) 0 var(--space-8); border-bottom: 1px solid var(--color-line-1); }
  .eyebrow { margin: 0 0 var(--space-3); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: 0.12em; text-transform: uppercase; }
  h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); letter-spacing: -0.04em; }
  .welcome-copy { max-width: 620px; margin: var(--space-3) 0 var(--space-6); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }

  .prompt-form { display: grid; gap: var(--space-2); max-width: 640px; }
  .prompt-label { color: var(--color-ink-2); font: 600 var(--type-caption) var(--font-ui); }
  .prompt-field { display: flex; align-items: center; gap: var(--space-3); min-height: 48px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-3); background: var(--color-surface-2); }
  .prompt-field input { min-width: 0; flex: 1; border: 0; outline: 0; color: var(--color-ink-1); background: transparent; font: var(--type-body) var(--font-ui); }
  .prompt-field input::placeholder { color: var(--color-ink-3); }
  .prompt-field:focus-within { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }
  kbd { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .prompt-submit { min-height: 32px; padding: var(--space-1) var(--space-3); border: 1px solid var(--color-signal-1); border-radius: var(--radius-control); color: var(--color-signal-1); background: transparent; font: 600 var(--type-caption) var(--font-ui); cursor: pointer; }
  .prompt-submit:hover { color: var(--color-canvas); background: var(--color-signal-1); }
  .prompt-hint, .prompt-message { margin: 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .prompt-message--error { color: var(--color-status-error); }

  .stats-section, .quick-actions, .activity-section { padding-top: var(--space-8); }
  .stat-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-2); margin: var(--space-4) 0 0; }
  .stat-card { padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .stat-card dt { color: var(--color-ink-3); font: 600 var(--type-caption) var(--font-ui); letter-spacing: 0.04em; text-transform: uppercase; }
  .stat-card dd { margin: var(--space-2) 0 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .stat-card p { margin: var(--space-1) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }

  .action-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-2); margin-top: var(--space-4); }
  .action-button { display: grid; gap: var(--space-2); min-height: 72px; padding: var(--space-3); place-items: center; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-caption) var(--font-ui); cursor: pointer; text-decoration: none; text-align: center; }
  .action-button:hover { border-color: var(--color-signal-1); color: var(--color-signal-1); background: var(--color-surface-selected); }

  .activity-list { display: grid; gap: var(--space-2); margin: var(--space-4) 0 0; padding: 0; list-style: none; }
  .state-message { margin: var(--space-4) 0 0; padding: var(--space-4); border: 1px dashed var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .state-message p { margin: 0 0 var(--space-3); }
  .state-message--error { color: var(--color-status-error); }
  .retry-button { min-height: 32px; padding: var(--space-1) var(--space-3); border: 1px solid currentColor; border-radius: var(--radius-control); color: var(--color-ink-1); background: transparent; font: 600 var(--type-caption) var(--font-ui); cursor: pointer; }
  .retry-button:hover { background: var(--color-surface-3); }

  .activity-card { display: grid; grid-template-columns: 32px minmax(0, 1fr) auto; gap: var(--space-3); align-items: center; padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .activity-card:hover { border-color: var(--color-line-2); background: var(--color-surface-3); }
  .activity-card__icon { display: grid; width: 28px; height: 28px; place-items: center; border-radius: var(--radius-control); font: 600 var(--type-body) var(--font-mono); }
  .activity-card__icon--review { color: var(--color-signal-1); background: var(--color-signal-subtle); }
  .activity-card__icon--issue { color: var(--color-status-attention); background: var(--color-surface-selected); }
  .activity-card__body { min-width: 0; }
  .activity-card h3 { overflow: hidden; margin: 0; color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
  .activity-link { color: inherit; text-decoration: none; }
  .activity-link:hover { color: var(--color-signal-1); text-decoration: underline; text-underline-offset: var(--space-1); }
  .activity-card p { margin: var(--space-1) 0 0; overflow: hidden; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
  .mono { color: var(--color-ink-2); font-family: var(--font-mono); }
  .activity-card__meta { display: flex; align-items: center; gap: var(--space-3); }
  .status { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-ink-2); background: var(--color-surface-3); font: 500 var(--type-caption) var(--font-ui); white-space: nowrap; }
  .status--open { color: var(--color-signal-1); background: var(--color-signal-subtle); }
  .status--closed { color: var(--color-ink-2); background: var(--color-surface-3); }

  .rail-card { padding: var(--space-5); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-3); }
  .rail-state, .rail-copy { margin: var(--space-3) 0 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .rail-state--error { color: var(--color-status-error); }
  .rail-state p { margin: 0 0 var(--space-3); }
  .rail-link { display: inline-flex; align-items: center; gap: var(--space-2); margin-top: var(--space-3); color: var(--color-signal-1); font: 500 var(--type-meta) var(--font-ui); text-decoration: none; }
  .rail-link:hover { color: var(--color-signal-2); text-decoration: underline; text-underline-offset: var(--space-1); }
  .rail-meta { display: block; margin-top: var(--space-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .readiness-badge { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-ink-2); background: var(--color-surface-1); font: 600 var(--type-caption) var(--font-ui); text-transform: capitalize; }
  .readiness-badge--healthy { color: var(--color-signal-1); }
  .readiness-badge--degraded { color: var(--color-status-attention); }
  .readiness-badge--unhealthy { color: var(--color-status-error); }
  .component-list { display: grid; gap: var(--space-2); margin: var(--space-4) 0 0; padding: 0; list-style: none; }
  .component-list li { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: var(--space-1) var(--space-2); align-items: center; padding: var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  .component-name { color: var(--color-ink-2); font: 500 var(--type-caption) var(--font-mono); }
  .component-state { color: var(--color-signal-1); font: 600 var(--type-caption) var(--font-ui); }
  .component-state--not_ready { color: var(--color-status-error); }
  .component-list small { grid-column: 1 / -1; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .workspace-list { display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-2); margin: var(--space-3) 0 0; }
  .workspace-list div { padding: var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); }
  .workspace-list dt { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .workspace-list dd { margin: var(--space-1) 0 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); }

  :global(:focus-visible) { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }

  @media (max-width: 1100px) {
    .dashboard-shell { grid-template-columns: 200px minmax(0, 1fr); }
    .dashboard-rail { grid-column: 2; grid-template-columns: 1fr 1fr; }
  }

  @media (max-width: 820px) {
    .dashboard-shell { grid-template-columns: 1fr; width: calc(100% - var(--space-6) * 2); margin-top: var(--space-4); }
    .dashboard-rail { grid-column: auto; }
  }

  @media (max-width: 640px) {
    h1 { font-size: var(--type-heading); }
    .stat-grid, .action-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .dashboard-rail { grid-template-columns: 1fr; }
    .activity-card { grid-template-columns: 28px minmax(0, 1fr); }
    .activity-card__meta { grid-column: 2; justify-content: space-between; }
    .prompt-field kbd { display: none; }
  }

  @media (prefers-reduced-motion: reduce) {
    *, *::before, *::after { scroll-behavior: auto !important; transition-duration: 0.01ms !important; }
  }
</style>
