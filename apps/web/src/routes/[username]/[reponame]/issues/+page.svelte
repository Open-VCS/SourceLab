<script lang="ts">
import IssuePageStatus from './IssuePageStatus.svelte';
import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
import { tick } from 'svelte';
import { page } from '$app/state';

import {
  type Issue,
  type IssueListOptions,
  type IssueOrder,
  type IssueSort,
  type IssueState,
  listRepositoryIssues,
} from '$lib/api/issues';
import {
  type AssigneeCandidate,
  type Label,
  listRepositoryLabels,
  listRepositoryMilestones,
  type Milestone,
  searchAssigneeCandidates,
} from '$lib/api/labels';
import type { Repository } from '$lib/api/repos';
import type { RepositoryPermissions } from '$lib/api/settings';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import Icon from '$lib/components/Icon.svelte';
import PageNavigation from '$lib/components/PageNavigation.svelte';
import IssueComposer from '$lib/components/IssueComposer.svelte';

import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

initialiseAuth();
const workspace = useRepositoryWorkspace();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);

type StateFilter = IssueState | 'all';
type SortMode = 'created-desc' | 'created-asc' | 'title-asc' | 'title-desc';

let loading = $state(true);
let composerDialog = $state<HTMLDialogElement>();
let composerMounted = $state(false);
let composerSubmitting = $state(false);

async function openComposer(event: MouseEvent): Promise<void> {
  if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || !composerDialog) return;
  event.preventDefault();
  if (composerDialog.open) return;
  composerMounted = true;
  await tick();
  if (!composerDialog?.open) composerDialog?.showModal();
  composerDialog?.querySelector<HTMLElement>('[data-issue-title]')?.focus();
}

function closeComposer(): void {
  composerDialog?.close();
}
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let permissions = $state<RepositoryPermissions | null>(null);
let issues = $state<Issue[]>([]);
let total = $state(0);
let listLoading = $state(true);
let listError = $state<string | null>(null);
let issuePage = $state(1);
let visiblePage = $state(1);
let totalPages = $state(0);
let retryList = $state(0);
function initialState(value: string | null): StateFilter {
  return value === 'all' || value === 'closed' ? value : 'open';
}
let stateFilter = $state(initialState(page.url.searchParams.get('state')));

let labels = $state<Label[]>([]);
let milestones = $state<Milestone[]>([]);
let searchDraft = $state('');
let searchQuery = $state('');
let labelFilters = $state<string[]>([]);
function initialMilestone(value: string | null): string {
  return value && /^[a-f0-9-]{36}$/i.test(value) ? value : '';
}

let milestoneFilter = $state(initialMilestone(page.url.searchParams.get('milestone')));

$effect(() => {
  const query = page.url.searchParams;
  stateFilter = initialState(query.get('state'));
  milestoneFilter = initialMilestone(query.get('milestone'));
  issuePage = 1;
});

let assigneeFilter = $state<AssigneeCandidate | null>(null);
let sortMode = $state<SortMode>('created-desc');
let assigneeQuery = $state('');
let assigneeResults = $state<AssigneeCandidate[]>([]);
let assigneeSearching = $state(false);
let assigneeSearchAttempted = $state(false);

const stateLabel = $derived(
  stateFilter === 'all' ? 'all issues' : `${stateFilter} issues`,
);

const isAuthenticated = $derived(authState.isAuthenticated);
const canCreateIssue = $derived(
  isAuthenticated && permissions?.can_create_issue === true,
);
const newIssueHref = $derived(`/${username}/${reponame}/issues/new`);
const signInHref = $derived(
  `/sign-in?return_to=${encodeURIComponent(`/${username}/${reponame}/issues/new`)}`,
);
const hasActiveFilters = $derived(
  searchQuery.length > 0 ||
    labelFilters.length > 0 ||
    milestoneFilter.length > 0 ||
    assigneeFilter !== null,
);
const emptyMessage = $derived(
  hasActiveFilters
    ? 'No issues match the selected filters.'
    : `No ${stateLabel} yet.`,
);

const issueHref = (issue: Issue): string =>
  `/${username}/${reponame}/issues/${issue.id}`;

const formatDate = (value: string): string => {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
};

// Older payloads and test fixtures may omit the additive relation fields; the
// API always sends them, but normalising keeps every row renderable.
const normaliseIssue = (value: Issue): Issue => ({
  ...value,
  labels: value.labels ?? [],
  assignees: value.assignees ?? [],
  milestone: value.milestone ?? null,
  comments_count: value.comments_count ?? 0,
});

const sortFromMode = (mode: SortMode): { sort: IssueSort; order: IssueOrder } =>
  mode.startsWith('title')
    ? { sort: 'title', order: mode.endsWith('asc') ? 'asc' : 'desc' }
    : { sort: 'created', order: mode.endsWith('asc') ? 'asc' : 'desc' };

const buildOptions = (): IssueListOptions => {
  const options: IssueListOptions = {};
  if (issuePage > 1) options.page = issuePage;
  if (stateFilter !== 'all') options.state = stateFilter;
  if (searchQuery.length > 0) options.q = searchQuery;
  if (labelFilters.length > 0) options.labels = [...labelFilters];
  if (milestoneFilter.length > 0) options.milestone = milestoneFilter;
  if (assigneeFilter) options.assignee = assigneeFilter.id;
  const { sort, order } = sortFromMode(sortMode);
  if (sort !== 'created') options.sort = sort;
  if (order !== 'desc') options.order = order;
  return options;
};

$effect(() => {
  const owner = username;
  const slug = reponame;
  const signedIn = isAuthenticated;
  void authState.user?.id;
  if (authState.status === 'loading' || !owner || !slug) return;

  let active = true;
  loading = true;
  error = null;
  repository = null;
  permissions = null;
  labels = [];
  milestones = [];
  issues = [];
  total = 0;
  totalPages = 0;
  visiblePage = 1;
  listLoading = true;
  listError = null;
  void workspace.repository(owner, slug).then(async (data) => {
    if (!active) return;
    repository = data;
    loading = false;
    if (!data.issues_enabled) return;
    const [access, labelData, milestoneData] = await Promise.all([
      signedIn ? workspace.permissions(data.id).catch(() => null) : Promise.resolve(null),
      listRepositoryLabels(data.id).catch(() => []),
      listRepositoryMilestones(data.id).catch(() => []),
    ]);
    if (!active) return;
    permissions = access;
    labels = labelData;
    milestones = milestoneData;
  }).catch((cause: unknown) => {
    if (active) error = cause instanceof Error ? cause.message : 'Failed to load issues';
  }).finally(() => {
    if (active) loading = false;
  });
  return () => { active = false; };
});

$effect(() => {
  const data = repository;
  if (!data?.issues_enabled) return;
  const options = buildOptions();
  void retryList;
  const request = new AbortController();

  listLoading = true;
  listError = null;
  void listRepositoryIssues(data.id, options, request.signal).then((result) => {
    if (request.signal.aborted) return;
    const lastPage = Math.max(1, result.total_pages);
    if ((options.page ?? 1) > lastPage) {
      issuePage = lastPage;
      return;
    }
    issues = result.items.map(normaliseIssue);
    total = result.total;
    visiblePage = result.page;
    totalPages = result.total_pages;
  }).catch((cause: unknown) => {
    if (!request.signal.aborted) listError = cause instanceof Error ? cause.message : 'Failed to load issues';
  }).finally(() => {
    if (!request.signal.aborted) listLoading = false;
  });
  return () => request.abort();
});

const selectFilter = (filter: StateFilter): void => {
  if (stateFilter === filter) return;
  stateFilter = filter;
  issuePage = 1;
};

const submitSearch = (): void => {
  searchQuery = searchDraft.trim();
  issuePage = 1;
};

const clearSearch = (): void => {
  searchDraft = '';
  searchQuery = '';
  issuePage = 1;
};

const toggleLabel = (labelId: string): void => {
  issuePage = 1;
  labelFilters = labelFilters.includes(labelId)
    ? labelFilters.filter((candidate) => candidate !== labelId)
    : [...labelFilters, labelId];
};

const clearFilters = (): void => {
  searchDraft = '';
  searchQuery = '';
  issuePage = 1;
  labelFilters = [];
  milestoneFilter = '';
  assigneeFilter = null;
};

const findAssignees = async (): Promise<void> => {
  const query = assigneeQuery.trim();
  if (query.length === 0) {
    assigneeResults = [];
    return;
  }
  assigneeSearching = true;
  assigneeSearchAttempted = true;
  try {
    assigneeResults = await searchAssigneeCandidates(query);
  } catch {
    assigneeResults = [];
  } finally {
    assigneeSearching = false;
  }
};

const selectAssignee = (candidate: AssigneeCandidate): void => {
  assigneeFilter = candidate;
  issuePage = 1;
  assigneeQuery = '';
  assigneeResults = [];
  assigneeSearchAttempted = false;
};

const clearAssignee = (): void => {
  assigneeFilter = null;
  issuePage = 1;
};
</script>

<svelte:head>
  <title>Issues · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <IssuePageStatus loadingText="Loading issues…" />
{:else if error}
  <IssuePageStatus {error} heading="Issues unavailable" backHref="/{username}/{reponame}" backLabel="Back to repository" />
{:else if repository}
  <div>
    <header class="issues-header">
      <div class="issues-header__titles">
        <h1><Icon name="file-text" /> Issues</h1>
        <p class="issues-subtitle">
          {#if repository.issues_enabled}
            {total} {total === 1 ? 'issue' : 'issues'} tracked in this repository.
            {#if permissions?.issue_creation_restriction}{permissions.issue_creation_restriction}{/if}
          {:else}
            Issues are disabled for this repository.
          {/if}
        </p>
      </div>
      {#if repository.issues_enabled}
        <div class="issues-header__actions">
          <a class="button" href={`/${username}/${reponame}/issues/board`}>Issue board</a>
          {#if canCreateIssue}
            <a class="button button--primary" href={newIssueHref} aria-haspopup="dialog" onclick={(event) => { void openComposer(event); }}>
              <Icon name="plus" /> New issue
            </a>
          {:else if !isAuthenticated}
            <a class="button" href={signInHref}>Sign in to create an issue</a>
          {/if}
        </div>
      {/if}
    </header>

    {#if canCreateIssue && repository.issues_enabled}
      <dialog use:dismissOnBackdrop bind:this={composerDialog} aria-labelledby="new-issue-title"
        oncancel={(event) => { if (composerSubmitting) event.preventDefault(); }}>
        <div class="composer-header">
          <h2 id="new-issue-title">New issue</h2>
          <button type="button" class="button composer-close" aria-label="Close new issue" disabled={composerSubmitting} onclick={closeComposer}>
            <Icon name="close" />
          </button>
        </div>
        {#if composerMounted}
          {#key repository.id}
            <IssueComposer repositoryId={repository.id} issuesHref={`/${username}/${reponame}/issues`}
              canManage={permissions?.can_write === true} bind:submitting={composerSubmitting}
              onCancel={closeComposer} onSaved={closeComposer} />
          {/key}
        {/if}
      </dialog>
    {/if}

    {#if !repository.issues_enabled}
      <section class="issues-notice" role="status">
        <h2>Issues are disabled</h2>
        <p>
          An administrator can enable issue tracking from the repository
          settings.
        </p>
      </section>
    {:else}
      <section class="issue-list" aria-labelledby="list-heading">
        <div class="issue-list__header">
          <h2 id="list-heading">{stateLabel}</h2>
          <!-- biome-ignore lint/a11y/useSemanticElements: role="group" with an accessible name is valid ARIA for these toggle buttons; <fieldset> implies form-control grouping. -->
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

        <div class="issue-toolbar">
          <form
            class="issue-search"
            onsubmit={(event) => {
              event.preventDefault();
              submitSearch();
            }}
          >
            <label class="field field--inline">
              <span class="visually-hidden">Search issues by title or body</span>
              <input
                type="search"
                bind:value={searchDraft}
                placeholder="Search issues"
                aria-label="Search issues"
              />
            </label>
            <button type="submit" class="button button--small">Search</button>
            {#if searchQuery.length > 0}
              <button
                type="button"
                class="button button--small"
                onclick={clearSearch}>Clear search</button
              >
            {/if}
          </form>

          <label class="field field--inline">
            <span>Sort</span>
            <select bind:value={sortMode} onchange={() => { issuePage = 1; }} aria-label="Sort issues">
              <option value="created-desc">Newest first</option>
              <option value="created-asc">Oldest first</option>
              <option value="title-asc">Title A–Z</option>
              <option value="title-desc">Title Z–A</option>
            </select>
          </label>
        </div>

        {#if labels.length > 0 || milestones.length > 0}
          <section class="filter-panel" aria-label="Issue filters">
            {#if labels.length > 0}
              <div class="filter-group">
                <span class="filter-group__label">Labels</span>
                <div class="label-filters">
                  {#each labels as label (label.id)}
                    <button
                      type="button"
                      class="label-chip label-chip--button"
                      class:label-chip--active={labelFilters.includes(label.id)}
                      aria-pressed={labelFilters.includes(label.id)}
                      style="border-color: {label.color}; color: {label.color};"
                      onclick={() => toggleLabel(label.id)}
                    >
                      {label.name}
                    </button>
                  {/each}
                </div>
              </div>
            {/if}

            {#if milestones.length > 0}
              <label class="field field--inline">
                <span>Milestone</span>
                <select bind:value={milestoneFilter} onchange={() => { issuePage = 1; }} aria-label="Filter by milestone">
                  <option value="">Any milestone</option>
                  <option value="none">No milestone</option>
                  {#each milestones as milestone (milestone.id)}
                    <option value={milestone.id}>{milestone.title}</option>
                  {/each}
                </select>
              </label>
            {/if}

            <div class="filter-group">
              <span class="filter-group__label">Assignee</span>
              {#if assigneeFilter}
                <span class="assignee-chip">
                  {assigneeFilter.username}
                  <button
                    type="button"
                    class="chip-remove"
                    aria-label={`Clear assignee filter ${assigneeFilter.username}`}
                    onclick={clearAssignee}>×</button
                  >
                </span>
              {:else}
                <form
                  class="assignee-search"
                  onsubmit={(event) => {
                    event.preventDefault();
                    void findAssignees();
                  }}
                >
                  <input
                    type="search"
                    bind:value={assigneeQuery}
                    placeholder="Username"
                    aria-label="Filter by assignee username"
                  />
                  <button
                    type="submit"
                    class="button button--small"
                    disabled={assigneeSearching}
                  >
                    {assigneeSearching ? 'Finding…' : 'Find'}
                  </button>
                </form>
                {#if assigneeResults.length > 0}
                  <ul class="assignee-results" aria-label="Matching users">
                    {#each assigneeResults as candidate (candidate.id)}
                      <li>
                        <button
                          type="button"
                          class="button button--small"
                          onclick={() => selectAssignee(candidate)}
                        >
                          {candidate.username}
                        </button>
                      </li>
                    {/each}
                  </ul>
                {:else if assigneeSearchAttempted && !assigneeSearching}
                  <p class="filter-hint" role="status">No user matched.</p>
                {/if}
              {/if}
            </div>
          </section>
        {/if}

        {#if hasActiveFilters}
          <div class="active-filters">
            <button type="button" class="button button--small" onclick={clearFilters}>
              Clear all filters
            </button>
          </div>
        {/if}

        {#if listLoading}
          <p class="issue-empty" role="status">Loading issues…</p>
        {:else if listError}
          <div class="issue-empty" role="alert">{listError}
            <button type="button" class="button button--small" onclick={() => { retryList++; }}>Retry</button>
          </div>
        {:else if issues.length === 0}
          <p class="issue-empty" role="status">{emptyMessage}</p>
        {:else}
          <ul class="issue-rows">
            {#each issues as issue (issue.id)}
              <li class="issue-row">
                <span
                  class="state-badge state-badge--{issue.state}"
                >
                  <span class="visually-hidden">State: </span>{issue.state}
                </span>
                <div class="issue-row__body">
                  <a class="issue-row__title" href={issueHref(issue)}>
                    {issue.title}
                  </a>
                  <p class="issue-row__meta">
                    #{issue.id.slice(0, 7)} opened {formatDate(issue.created_at)}
                    {#if issue.assignees.length > 0}
                      · Assigned to {issue.assignees
                        .map((assignee) => assignee.username)
                        .join(', ')}
                    {/if}
                    {#if issue.milestone}
                      · Milestone: {issue.milestone.title}
                    {/if}
                  </p>
                  {#if issue.labels.length > 0}
                    <span class="issue-row__labels">
                      {#each issue.labels as label (label.id)}
                        <span
                          class="label-chip"
                          style="border-color: {label.color}; color: {label.color};"
                        >
                          {label.name}
                        </span>
                      {/each}
                    </span>
                  {/if}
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
        <PageNavigation label="Issue pages" page={visiblePage} {totalPages}
          busy={listLoading || listError !== null} onPage={(value) => { issuePage = value; }} />
      </section>
    {/if}
  </div>
{/if}

<style>
  dialog { position: fixed; inset: 0; box-sizing: border-box; width: min(60rem, calc(100% - var(--space-6) * 2)); max-height: calc(100dvh - var(--space-6) * 2); overflow: auto; overscroll-behavior: contain; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); padding: var(--space-5); }
  dialog::backdrop { background: rgb(0 0 0 / 55%); }
  .composer-header { display: flex; gap: var(--space-3); align-items: center; justify-content: space-between; padding-bottom: var(--space-3); margin-bottom: var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  .composer-header h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  .composer-close { min-width: 36px; padding: var(--space-1); }
  @media (max-width: 640px) { dialog { width: calc(100% - var(--space-2) * 2); max-height: calc(100dvh - var(--space-2) * 2); padding: var(--space-3); } }

  .issues-header { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--space-4); flex-wrap: wrap; margin-top: var(--space-4); padding-bottom: var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  .issues-header__titles { display: grid; gap: var(--space-1); }
  .issues-header__actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  .issues-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issues-subtitle { margin: 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .issues-notice { margin-top: var(--space-6); padding: var(--space-6); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .issues-notice h2 { margin: 0 0 var(--space-2); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .issues-notice p { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .issue-list { margin-top: var(--space-6); }
  .issue-list h2 { margin: 0 0 var(--space-3); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .button { display: inline-flex; align-items: center; gap: var(--space-2); justify-content: center; min-height: 38px; padding: var(--space-2) var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); text-decoration: none; cursor: pointer; }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-surface-1); background: var(--color-signal-1); }
  .button--small { min-height: 30px; padding: var(--space-1) var(--space-3); font-size: var(--type-caption); }
  .button:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .button:focus-visible, .filter:focus-visible, .issue-row__title:focus-visible, .issue-row__link:focus-visible, .label-chip--button:focus-visible, .chip-remove:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .issue-list__header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); flex-wrap: wrap; }
  .issue-filters { display: inline-flex; gap: var(--space-1); padding: var(--space-1); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-pill); background: var(--color-surface-1); }
  .filter { min-height: 30px; padding: var(--space-1) var(--space-3); border: none; border-radius: var(--radius-pill); color: var(--color-ink-2); background: transparent; font: 500 var(--type-caption) var(--font-ui); cursor: pointer; }
  .filter--active { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .issue-toolbar { display: flex; align-items: flex-end; gap: var(--space-3); flex-wrap: wrap; margin: var(--space-4) 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  .issue-search { display: flex; align-items: flex-end; gap: var(--space-2); flex: 1; min-width: 240px; }
  .field { display: grid; gap: var(--space-1); color: var(--color-ink-3); font: 500 var(--type-caption) var(--font-ui); }
  .field--inline { flex: 1; }
  .field input, .field select { min-height: 34px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .field input:focus-visible, .field select:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .filter-panel { display: flex; align-items: flex-start; gap: var(--space-5); flex-wrap: wrap; margin-bottom: var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  .filter-group { display: grid; gap: var(--space-2); }
  .filter-group__label { color: var(--color-ink-3); font: 500 var(--type-caption) var(--font-ui); }
  .label-filters { display: flex; gap: var(--space-1); flex-wrap: wrap; }
  .label-chip { display: inline-flex; align-items: center; padding: 1px var(--space-2); border: var(--border-width) solid currentcolor; border-radius: var(--radius-pill); font: 500 var(--type-caption) var(--font-ui); line-height: 1.6; }
  .label-chip--button { background: transparent; cursor: pointer; opacity: 0.75; }
  .label-chip--button:hover { opacity: 1; }
  .label-chip--active { background: var(--color-surface-selected); opacity: 1; }
  .assignee-search { display: flex; gap: var(--space-1); }
  .assignee-search input { min-height: 30px; width: 140px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .assignee-results { display: flex; gap: var(--space-1); margin: 0; padding: 0; list-style: none; flex-wrap: wrap; }
  .assignee-chip { display: inline-flex; align-items: center; gap: var(--space-1); padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-1); background: var(--color-surface-1); font: 500 var(--type-caption) var(--font-ui); }
  .chip-remove { padding: 0 var(--space-1); border: none; color: var(--color-ink-3); background: transparent; font: var(--type-caption) var(--font-ui); cursor: pointer; }
  .chip-remove:hover { color: var(--color-status-error); }
  .filter-hint { margin: 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .active-filters { display: flex; justify-content: flex-end; margin-bottom: var(--space-3); }
  .issue-empty { margin: 0; padding: var(--space-8); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); text-align: center; color: var(--color-ink-3); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .issue-rows { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); display: grid; margin: 0; padding: 0; list-style: none; }
  .issue-row + .issue-row { border-top: var(--border-width) solid var(--color-line-1); }
  .issue-row:hover { background: var(--color-surface-2); }
  .issue-row { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: var(--space-3); padding: var(--space-4); }
  .state-badge { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); font: 600 var(--type-caption) var(--font-ui); text-transform: capitalize; }
  .state-badge--open { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .state-badge--closed { color: var(--color-ink-3); }
  .issue-row__title { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-decoration: none; }
  .issue-row__title:hover { color: var(--color-signal-1); }
  .issue-row__meta { margin: var(--space-1) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .issue-row__labels { display: flex; gap: var(--space-1); flex-wrap: wrap; margin-top: var(--space-2); }
  .issue-row__link { display: inline-flex; color: var(--color-ink-3); text-decoration: none; }
  .issue-row__link:hover { color: var(--color-signal-1); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  @media (max-width: 640px) { .issue-row { grid-template-columns: auto minmax(0, 1fr); } .issue-row__link { display: none; } .issue-toolbar, .issue-search { flex-direction: column; align-items: stretch; } }
</style>
