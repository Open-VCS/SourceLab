<script lang="ts">
  import { goto } from '$app/navigation';
  import { fetchUserIssues, type Issue } from '$lib/api/issues';
  import { fetchUserPulls, type PullRequest } from '$lib/api/pulls';
  import { fetchUserRepos, type Repository } from '$lib/api/repos';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import Icon from '$lib/components/Icon.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import DashboardSidebar from '$lib/dashboard/DashboardSidebar.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import { changelogEntries } from '$lib/dashboard/placeholder';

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

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let repos = $state<Repository[]>([]);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let issues = $state<Issue[]>([]);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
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

  $effect(() => {
    if (!authState.isAuthenticated) return;

    reposLoading = true;
    reposError = null;
    void fetchUserRepos()
      .then((data) => {
        repos = data;
      })
      .catch((error: unknown) => {
        reposError = error instanceof Error ? error.message : 'Unable to load repositories';
      })
      .finally(() => {
        reposLoading = false;
      });

    issuesLoading = true;
    issuesError = null;
    void fetchUserIssues()
      .then((data) => {
        issues = data;
      })
      .catch((error: unknown) => {
        issuesError = error instanceof Error ? error.message : 'Unable to load issues';
      })
      .finally(() => {
        issuesLoading = false;
      });

    pullsLoading = true;
    pullsError = null;
    void fetchUserPulls()
      .then((data) => {
        pullRequests = data;
      })
      .catch((error: unknown) => {
        pullsError = error instanceof Error ? error.message : 'Unable to load pull requests';
      })
      .finally(() => {
        pullsLoading = false;
      });
  });

  $effect(() => {
    if (authState.status === 'anonymous') {
      void goto('/sign-in', { replaceState: true });
    }
  });
</script>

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

    <main class="dashboard-main" aria-labelledby="dashboard-title">
      <section class="welcome-section">
        <p class="eyebrow">Your workspace</p>
        <h1 id="dashboard-title">{greeting}, {username}!</h1>
        <p class="welcome-copy">Pick up where you left off, or ask SourceLab to help you find the next thread in your source work.</p>
        <label class="prompt-field" for="dashboard-prompt">
          <Icon name="search" />
          <input id="dashboard-prompt" type="text" placeholder="Ask anything or type @ to add context" />
          <kbd>⌘ K</kbd>
        </label>
      </section>

      <section class="quick-actions" aria-labelledby="quick-actions-title">
        <div class="section-heading">
          <h2 id="quick-actions-title">Quick actions</h2>
          <span>Start with an intention</span>
        </div>
        <div class="action-grid">
          <button class="action-button" type="button"><span class="action-icon" aria-hidden="true">A</span><span>Agent</span></button>
          <button class="action-button" type="button"><Icon name="plus" /><span>Create issue</span></button>
          <button class="action-button" type="button"><Icon name="file-text" /><span>Write code</span></button>
          <button class="action-button" type="button"><Icon name="folder" /><span>Git</span></button>
          <button class="action-button" type="button"><Icon name="arrow-right" /><span>Pull requests</span></button>
        </div>
      </section>

      <section class="activity-section" aria-labelledby="pull-requests-title">
        <div class="section-heading">
          <h2 id="pull-requests-title">Pull requests</h2>
          <a class="view-link" href="/explore">View all <Icon name="arrow-right" /></a>
        </div>
        {#if pullsLoading}
          <p class="state-message" aria-live="polite">Loading pull requests…</p>
        {:else if pullsError}
          <p class="state-message state-message--error" role="alert">{pullsError}</p>
        {:else if pullRequests.length === 0}
          <p class="state-message">No pull requests assigned to you yet.</p>
        {:else}
          <div class="activity-list">
            {#each pullRequests as pullRequest}
              <article class="activity-card">
                <div class="activity-card__icon activity-card__icon--review" aria-hidden="true">↗</div>
                <div class="activity-card__body">
                  <h3>{pullRequest.title}</h3>
                  <p><span class="mono">{pullRequest.repository_id}</span> · {pullRequest.updated_at}</p>
                </div>
                <div class="activity-card__meta">
                  <span class="status status--{pullRequest.state === 'open' ? 'review' : 'draft'}">{pullRequest.state}</span>
                </div>
              </article>
            {/each}
          </div>
        {/if}
      </section>

      <section class="activity-section" aria-labelledby="issues-title">
        <div class="section-heading">
          <h2 id="issues-title">Issues</h2>
          <a class="view-link" href="/explore">View all <Icon name="arrow-right" /></a>
        </div>
        {#if issuesLoading}
          <p class="state-message" aria-live="polite">Loading issues…</p>
        {:else if issuesError}
          <p class="state-message state-message--error" role="alert">{issuesError}</p>
        {:else if issues.length === 0}
          <p class="state-message">No issues assigned to you yet.</p>
        {:else}
          <div class="activity-list">
          {#each issues as issue}
            <article class="activity-card">
              <div class="activity-card__icon activity-card__icon--issue" aria-hidden="true">#</div>
              <div class="activity-card__body">
                <h3>{issue.title}</h3>
                <p><span class="mono">{issue.repository_id}</span> · {issue.created_at}</p>
              </div>
              <div class="activity-card__meta">
                <span class="status status--{issue.state === 'open' ? 'open' : 'progress'}">{issue.state}</span>
              </div>
            </article>
          {/each}
          </div>
        {/if}
      </section>
    </main>

    <aside class="dashboard-rail" aria-label="SourceLab updates">
      <section class="promo-card" aria-labelledby="promo-title">
        <p class="eyebrow">SourceLab for teams</p>
        <h2 id="promo-title">Keep the whole source record in view.</h2>
        <p>Invite collaborators when a repository needs more than one perspective.</p>
        <a class="promo-link" href="/explore">Explore the forge <Icon name="arrow-right" /></a>
      </section>

      <section class="changelog" aria-labelledby="changelog-title">
        <div class="section-heading">
          <h2 id="changelog-title">Latest from our changelog</h2>
          <Icon name="arrow-right" />
        </div>
        <ol>
          {#each changelogEntries as entry}
            <li>
              <span class="changelog-date">{entry.date}</span>
              <h3>{entry.title}</h3>
              <p>{entry.summary}</p>
            </li>
          {/each}
        </ol>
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
    grid-template-columns: 220px minmax(0, 1fr) 240px;
    gap: var(--space-8);
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: var(--space-8) auto var(--space-16);
  }

  .dashboard-rail {
    align-self: start;
  }

  .section-heading h2,
  .section-heading span,
  .activity-card h3,
  .activity-card p,
  .promo-card h2,
  .promo-card p,
  .changelog h3,
  .changelog p {
    margin: 0;
  }

  .section-heading { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); }
  .section-heading h2 { color: var(--color-ink-1); font: 600 var(--type-caption) var(--font-ui); letter-spacing: .04em; text-transform: uppercase; }
  .section-heading span { color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .changelog ol { display: grid; gap: var(--space-6); margin: var(--space-6) 0 0; padding: 0; list-style: none; }
  .view-link, .promo-link { display: inline-flex; align-items: center; gap: var(--space-2); color: var(--color-signal-1); font: 500 var(--type-meta) var(--font-ui); text-decoration: none; }
  .view-link:hover, .promo-link:hover { color: var(--color-signal-2); text-decoration: underline; text-underline-offset: var(--space-1); }

  .dashboard-main { min-width: 0; }
  .welcome-section { padding: var(--space-6) 0 var(--space-8); border-bottom: 1px solid var(--color-line-1); }
  .eyebrow { margin: 0 0 var(--space-3); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: .12em; text-transform: uppercase; }
  h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); letter-spacing: -.04em; }
  .welcome-copy { max-width: 620px; margin: var(--space-3) 0 var(--space-6); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .prompt-field { display: flex; align-items: center; gap: var(--space-3); min-height: 48px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-3); background: var(--color-surface-2); }
  .prompt-field input { min-width: 0; flex: 1; border: 0; outline: 0; color: var(--color-ink-1); background: transparent; font: var(--type-body) var(--font-ui); }
  .prompt-field input::placeholder { color: var(--color-ink-3); }
  .prompt-field:focus-within { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }
  kbd { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }

  .quick-actions, .activity-section { padding-top: var(--space-8); }
  .action-grid { display: grid; grid-template-columns: repeat(5, 1fr); gap: var(--space-2); margin-top: var(--space-4); }
  .action-button { display: grid; gap: var(--space-2); min-height: 72px; padding: var(--space-3); place-items: center; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-caption) var(--font-ui); cursor: pointer; }
  .action-button:hover { border-color: var(--color-signal-1); color: var(--color-signal-1); background: var(--color-surface-selected); }
  .action-icon { color: var(--color-signal-1); font-size: 18px; }
  .activity-list { display: grid; gap: var(--space-2); margin-top: var(--space-4); }
  .state-message { margin: var(--space-4) 0 0; padding: var(--space-4); border: 1px dashed var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .state-message--error { color: var(--color-status-error); }
  .activity-card { display: grid; grid-template-columns: 32px minmax(0, 1fr) auto; gap: var(--space-3); align-items: center; padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .activity-card:hover { border-color: var(--color-line-2); background: var(--color-surface-3); }
  .activity-card__icon { display: grid; width: 28px; height: 28px; place-items: center; border-radius: var(--radius-control); font: 600 var(--type-body) var(--font-mono); }
  .activity-card__icon--review { color: var(--color-signal-1); background: var(--color-signal-subtle); }
  .activity-card__icon--issue { color: var(--color-status-attention); background: var(--color-surface-selected); }
  .activity-card__body { min-width: 0; }
  .activity-card h3 { overflow: hidden; color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
  .activity-card p { margin-top: var(--space-1); overflow: hidden; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
  .mono { color: var(--color-ink-2); font-family: var(--font-mono); }
  .activity-card__meta { display: flex; align-items: center; gap: var(--space-3); }
  .status { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); font: 500 var(--type-caption) var(--font-ui); white-space: nowrap; }
  .status--review, .status--open { color: var(--color-signal-1); background: var(--color-signal-subtle); }
  .status--draft { color: var(--color-ink-2); background: var(--color-surface-3); }
  .status--progress { color: var(--color-status-attention); background: var(--color-surface-selected); }

  .dashboard-rail { display: grid; gap: var(--space-8); }
  .promo-card { padding: var(--space-5); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-3); }
  .promo-card h2 { color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); letter-spacing: -.02em; }
  .promo-card p:not(.eyebrow) { margin: var(--space-3) 0 var(--space-5); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .changelog { padding-top: var(--space-2); }
  .changelog li { padding-left: var(--space-4); border-left: 1px solid var(--color-line-2); }
  .changelog-date { color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: .08em; }
  .changelog h3 { margin-top: var(--space-2); color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); }
  .changelog p { margin-top: var(--space-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }

  :global(:focus-visible) { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }

  @media (max-width: 1024px) {
    .dashboard-shell { grid-template-columns: 188px minmax(0, 1fr); }
    .dashboard-rail { grid-column: 2; display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-6); }
  }

  @media (max-width: 768px) {
    .dashboard-shell { grid-template-columns: 1fr; width: calc(100% - var(--space-6) * 2); margin-top: var(--space-4); }
    .dashboard-rail { grid-column: auto; grid-template-columns: 1fr; }
    .action-grid { grid-template-columns: repeat(3, 1fr); }
  }

  @media (max-width: 640px) {
    .dashboard-shell { width: calc(100% - var(--space-6) * 2); }
    h1 { font-size: var(--type-heading); }
    .action-grid { grid-template-columns: repeat(2, 1fr); }
    .activity-card { grid-template-columns: 28px minmax(0, 1fr); }
    .activity-card__meta { grid-column: 2; justify-content: space-between; }
    .prompt-field kbd { display: none; }
  }

  @media (prefers-reduced-motion: reduce) {
    *, *::before, *::after { scroll-behavior: auto !important; transition-duration: .01ms !important; }
  }
</style>
