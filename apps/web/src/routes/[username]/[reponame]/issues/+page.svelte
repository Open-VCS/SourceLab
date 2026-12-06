<script lang="ts">
// biome-ignore-all lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
import { page } from '$app/state';

import {
  createRepositoryIssue,
  listRepositoryIssues,
  type Issue,
  type IssueState,
} from '$lib/api/issues';
import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import { authState, initialiseAuth } from '$lib/auth.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import Icon from '$lib/components/Icon.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import RepositoryNav from '$lib/components/RepositoryNav.svelte';
import { repositorySectionFromPath } from '$lib/repositories/navigation';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);

type StateFilter = IssueState | 'all';

let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let issues = $state<Issue[]>([]);
let total = $state(0);
let stateFilter = $state<StateFilter>('open');

let formTitle = $state('');
let formBody = $state('');
let submitting = $state(false);
let formError = $state<string | null>(null);
let formMessage = $state<string | null>(null);

const stateLabel = $derived(
  stateFilter === 'all' ? 'all issues' : `${stateFilter} issues`,
);
const issueQueryState = $derived(
  stateFilter === 'all' ? undefined : stateFilter,
);
const activeSection = $derived(repositorySectionFromPath(page.url.pathname));
const issuesEnabled = $derived(repository?.issues_enabled ?? true);
const canAdmin = $derived(repository?.owner === authState.user?.username);
const isAuthenticated = $derived(authState.isAuthenticated);
const openIssuesCount = $derived(stateFilter === 'open' ? total : undefined);

const issueHref = (issue: Issue): string =>
  `/${username}/${reponame}/issues/${issue.id}`;

const formatDate = (value: string): string => {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
};

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame) return;
  const filter = issueQueryState;
  void load(filter);
});

const load = async (state: IssueState | undefined): Promise<void> => {
  loading = true;
  error = null;
  try {
    const repositoryData = await fetchRepositoryByOwnerAndSlug(
      username ?? '',
      reponame ?? '',
    );
    repository = repositoryData;
    if (!repositoryData.issues_enabled) {
      issues = [];
      total = 0;
      return;
    }
    const result = await listRepositoryIssues(repositoryData.id, {
      state,
    });
    issues = result.items;
    total = result.total;
  } catch (cause: unknown) {
    error = cause instanceof Error ? cause.message : 'Failed to load issues';
  } finally {
    loading = false;
  }
};

const selectFilter = (filter: StateFilter): void => {
  if (stateFilter === filter) return;
  stateFilter = filter;
};

const submitIssue = async (): Promise<void> => {
  if (!isAuthenticated || !repository || submitting) return;
  const title = formTitle.trim();
  if (title.length === 0) {
    formError = 'A title is required.';
    return;
  }
  submitting = true;
  formError = null;
  formMessage = null;
  try {
    await createRepositoryIssue(repository.id, {
      title,
      body: formBody,
    });
    formTitle = '';
    formBody = '';
    formMessage = 'Issue created.';
    await load(issueQueryState);
  } catch (cause: unknown) {
    formError =
      cause instanceof Error ? cause.message : 'Failed to create issue';
  } finally {
    submitting = false;
  }
};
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
{:else if repository}
  <div class="issues-page">
    <RepositoryNav
      owner={repository.owner}
      repo={repository.slug}
      active={activeSection}
      issuesEnabled={issuesEnabled}
      canAdmin={canAdmin}
      openIssuesCount={openIssuesCount}
    />

    <header class="issues-header">
      <h1><Icon name="file-text" /> Issues</h1>
      <p class="issues-subtitle">
        {#if repository.issues_enabled}
          {total} {total === 1 ? 'issue' : 'issues'} tracked in this repository.
        {:else}
          Issues are disabled for this repository.
        {/if}
      </p>
    </header>

    {#if !repository.issues_enabled}
      <section class="issues-notice" role="status">
        <h2>Issues are disabled</h2>
        <p>
          An administrator can enable issue tracking from the repository
          settings.
        </p>
      </section>
    {:else}
      {#if isAuthenticated}
        <section class="issue-compose" aria-labelledby="compose-heading">
          <h2 id="compose-heading">New issue</h2>
          <form
            class="issue-form"
            onsubmit={(event) => {
              event.preventDefault();
              void submitIssue();
            }}
          >
            <label class="field">
              <span>Title</span>
              <input
                type="text"
                bind:value={formTitle}
                maxlength="255"
                required
                placeholder="Summarise the problem"
              />
            </label>
            <label class="field">
              <span>Description</span>
              <textarea
                bind:value={formBody}
                rows="5"
                placeholder="Add context, steps to reproduce, or expected behaviour"
              ></textarea>
            </label>
            {#if formError}
              <p class="message message--error" role="alert">{formError}</p>
            {:else if formMessage}
              <p class="message message--ok" role="status">{formMessage}</p>
            {/if}
            <div class="actions">
              <button
                type="submit"
                class="button button--primary"
                disabled={submitting || formTitle.trim().length === 0}
              >
                {submitting ? 'Creating…' : 'Create issue'}
              </button>
            </div>
          </form>
        </section>
      {:else}
        <section
          class="issue-compose issue-compose--anonymous"
          aria-labelledby="compose-heading"
        >
          <h2 id="compose-heading">New issue</h2>
          <p class="issue-signin">
            Sign in to create an issue in this repository.
            <a href="/sign-in">Sign in</a>
          </p>
        </section>
      {/if}

      <section class="issue-list" aria-labelledby="list-heading">
        <div class="issue-list__header">
          <h2 id="list-heading">{stateLabel}</h2>
          <div class="issue-filters" role="group" aria-label="Filter issues by state">
            <button
              type="button"
              class="filter"
              class:filter--active={stateFilter === 'open'}
              aria-pressed={stateFilter === 'open'}
              onclick={() => selectFilter('open')}>Open</button
            >
            <button
              type="button"
              class="filter"
              class:filter--active={stateFilter === 'closed'}
              aria-pressed={stateFilter === 'closed'}
              onclick={() => selectFilter('closed')}>Closed</button
            >
            <button
              type="button"
              class="filter"
              class:filter--active={stateFilter === 'all'}
              aria-pressed={stateFilter === 'all'}
              onclick={() => selectFilter('all')}>All</button
            >
          </div>
        </div>

        {#if issues.length === 0}
          <p class="issue-empty" role="status">
            No {stateLabel} yet.
          </p>
        {:else}
          <ul class="issue-rows">
            {#each issues as issue (issue.id)}
              <li class="issue-row">
                <span
                  class="state-badge state-badge--{issue.state}"
                  aria-label={`State: ${issue.state}`}
                >
                  {issue.state}
                </span>
                <div class="issue-row__body">
                  <a class="issue-row__title" href={issueHref(issue)}>
                    {issue.title}
                  </a>
                  <p class="issue-row__meta">
                    #{issue.id.slice(0, 7)} opened {formatDate(issue.created_at)}
                  </p>
                </div>
                <a
                  class="issue-row__link"
                  href={issueHref(issue)}
                  aria-label={`Open issue ${issue.title}`}
                >
                  <Icon name="arrow-right" />
                </a>
              </li>
            {/each}
          </ul>
        {/if}
      </section>
    {/if}
  </div>
{/if}

<style>
  .issues-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .issues-status--error { gap: var(--space-3); text-align: center; }
  .issues-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issues-status--error a { color: var(--color-signal-1); }
  .issues-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .issues-header { display: flex; align-items: baseline; justify-content: space-between; gap: var(--space-4); flex-wrap: wrap; margin-top: var(--space-4); padding-bottom: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  .issues-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issues-subtitle { margin: 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .issues-notice { margin-top: var(--space-6); padding: var(--space-6); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .issues-notice h2 { margin: 0 0 var(--space-2); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .issues-notice p { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .issue-compose, .issue-list { margin-top: var(--space-6); }
  .issue-compose h2, .issue-list h2 { margin: 0 0 var(--space-3); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .issue-compose--anonymous { padding: var(--space-5); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .issue-signin { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .issue-signin a { color: var(--color-signal-1); font-weight: 600; }
  .issue-form { display: grid; gap: var(--space-4); padding: var(--space-5); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .field { display: grid; gap: var(--space-2); color: var(--color-ink-2); font: 500 var(--type-caption) var(--font-ui); }
  .field input, .field textarea { min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  .field textarea { resize: vertical; }
  .field input:focus-visible, .field textarea:focus-visible, .button:focus-visible, .filter:focus-visible, .issue-row__title:focus-visible, .issue-row__link:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .actions { display: flex; justify-content: flex-end; }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 38px; padding: var(--space-2) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); cursor: pointer; }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-surface-1); background: var(--color-signal-1); }
  .button:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .message { margin: 0; font: var(--type-caption) var(--font-ui); }
  .message--error { color: var(--color-status-error); }
  .message--ok { color: var(--color-signal-1); }
  .issue-list__header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); flex-wrap: wrap; }
  .issue-filters { display: inline-flex; gap: var(--space-1); padding: var(--space-1); border: 1px solid var(--color-line-1); border-radius: var(--radius-pill); background: var(--color-surface-1); }
  .filter { min-height: 30px; padding: var(--space-1) var(--space-3); border: none; border-radius: var(--radius-pill); color: var(--color-ink-2); background: transparent; font: 500 var(--type-caption) var(--font-ui); cursor: pointer; }
  .filter--active { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .issue-empty { margin: 0; padding: var(--space-8); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); text-align: center; color: var(--color-ink-3); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .issue-rows { display: grid; gap: var(--space-2); margin: 0; padding: 0; list-style: none; }
  .issue-row { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  .state-badge { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); font: 600 var(--type-caption) var(--font-ui); text-transform: capitalize; }
  .state-badge--open { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .state-badge--closed { color: var(--color-ink-3); }
  .issue-row__title { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-decoration: none; }
  .issue-row__title:hover { color: var(--color-signal-1); }
  .issue-row__meta { margin: var(--space-1) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .issue-row__link { display: inline-flex; color: var(--color-ink-3); text-decoration: none; }
  .issue-row__link:hover { color: var(--color-signal-1); }
  @media (max-width: 640px) { .issues-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } .issue-row { grid-template-columns: auto minmax(0, 1fr); } .issue-row__link { display: none; } }
</style>
