<script lang="ts">
import { page } from '$app/state';

import {
  closeRepositoryIssue,
  createIssueComment,
  getRepositoryIssue,
  type Issue,
  type IssueComment,
  listIssueComments,
  reopenRepositoryIssue,
} from '$lib/api/issues';
import {
  type AssigneeCandidate,
  type AssigneeSummary,
  type Label,
  listRepositoryLabels,
  listRepositoryMilestones,
  type Milestone,
  replaceIssueAssignees,
  replaceIssueLabels,
  searchAssigneeCandidates,
  setIssueMilestone,
} from '$lib/api/labels';
import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import {
  fetchRepositoryPermissions,
  type RepositoryPermissions,
} from '$lib/api/settings';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import MarkdownView from '$lib/components/MarkdownView.svelte';
import RepositoryNav from '$lib/components/RepositoryNav.svelte';
import TodoAction from '$lib/dashboard/TodoAction.svelte';
import { recordViewedWork } from '$lib/dashboard/record-work-visit';
import { repositorySectionFromPath } from '$lib/repositories/navigation';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
const issueId = $derived(page.params.issue_id);

let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let permissions = $state<RepositoryPermissions | null>(null);
let issue = $state<Issue | null>(null);
let comments = $state<IssueComment[]>([]);
let repositoryLabels = $state<Label[]>([]);
let repositoryMilestones = $state<Milestone[]>([]);

let commentBody = $state('');
let commentSubmitting = $state(false);
let commentError = $state<string | null>(null);

let actionBusy = $state(false);
let actionError = $state<string | null>(null);
let relationBusy = $state(false);
let relationError = $state<string | null>(null);

let assigneeQuery = $state('');
let assigneeResults = $state<AssigneeCandidate[]>([]);
let assigneeSearching = $state(false);
let assigneeSearchAttempted = $state(false);

const isClosed = $derived(issue?.state === 'closed');
const issuesHref = $derived(`/${username}/${reponame}/issues`);
const activeSection = $derived(repositorySectionFromPath(page.url.pathname));
const canAdmin = $derived(repository?.owner === authState.user?.username);
const isAuthenticated = $derived(authState.isAuthenticated);
const canEdit = $derived(
  isAuthenticated && permissions?.can_write === true,
);
const selectedLabelIds = $derived(
  new Set((issue?.labels ?? []).map((label) => label.id)),
);
const currentAssigneeIds = $derived(
  new Set((issue?.assignees ?? []).map((assignee) => assignee.id)),
);

const formatDate = (value: string): string => {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
};

// Older payloads and test fixtures may omit the additive relation fields; the
// API always sends them, but normalising keeps the detail page renderable.
const normaliseIssue = (value: Issue): Issue => ({
  ...value,
  labels: value.labels ?? [],
  assignees: value.assignees ?? [],
  milestone: value.milestone ?? null,
  comments_count: value.comments_count ?? 0,
});

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame || !issueId) {
    return;
  }
  void load();
});

const load = async (): Promise<void> => {
  const requestedIssue = issueId;
  loading = true;
  error = null;
  try {
    const repositoryData = await fetchRepositoryByOwnerAndSlug(
      username ?? '',
      reponame ?? '',
    );
    repository = repositoryData;
    if (!repositoryData.issues_enabled) {
      throw new Error('Issues are disabled for this repository.');
    }
    const [permissionData, issueData, commentData, labelData, milestoneData] =
      await Promise.all([
        isAuthenticated
          ? fetchRepositoryPermissions(repositoryData.id).catch(() => null)
          : Promise.resolve(null),
        getRepositoryIssue(repositoryData.id, requestedIssue ?? ''),
        listIssueComments(requestedIssue ?? '', { perPage: 100 }),
        listRepositoryLabels(repositoryData.id).catch(() => []),
        listRepositoryMilestones(repositoryData.id).catch(() => []),
      ]);
    permissions = permissionData;
    issue = normaliseIssue(issueData);
    if (issueId === requestedIssue) recordViewedWork('issue', issueData.id);
    comments = commentData.items;
    repositoryLabels = labelData;
    repositoryMilestones = milestoneData;
  } catch (cause: unknown) {
    error = cause instanceof Error ? cause.message : 'Failed to load issue';
  } finally {
    loading = false;
  }
};

const submitComment = async (): Promise<void> => {
  if (!isAuthenticated || !issue || commentSubmitting) return;
  const body = commentBody.trim();
  if (body.length === 0) {
    commentError = 'A comment cannot be empty.';
    return;
  }
  commentSubmitting = true;
  commentError = null;
  try {
    const comment = await createIssueComment(issue.id, { body });
    comments = [...comments, comment];
    commentBody = '';
  } catch (cause: unknown) {
    commentError =
      cause instanceof Error ? cause.message : 'Failed to add comment';
  } finally {
    commentSubmitting = false;
  }
};

const toggleState = async (): Promise<void> => {
  if (!isAuthenticated || !repository || !issue || actionBusy) return;
  const previous = issue;
  actionBusy = true;
  actionError = null;
  // Reflect the intended state immediately; restore the server state on failure.
  issue =
    issue.state === 'open'
      ? { ...issue, state: 'closed', closed_at: new Date().toISOString() }
      : { ...issue, state: 'open', closed_at: null };
  try {
    issue =
      previous.state === 'open'
        ? normaliseIssue(await closeRepositoryIssue(repository.id, previous.id))
        : normaliseIssue(await reopenRepositoryIssue(repository.id, previous.id));
  } catch (cause: unknown) {
    issue = previous;
    actionError =
      cause instanceof Error ? cause.message : 'Failed to update issue';
  } finally {
    actionBusy = false;
  }
};

const toggleLabel = async (labelId: string): Promise<void> => {
  if (!canEdit || !repository || !issue) return;
  const nextIds = nextLabelIds(labelId);
  relationBusy = true;
  relationError = null;
  try {
    const updated = await replaceIssueLabels(
      repository.id,
      issue.id,
      nextIds,
    );
    issue = { ...issue, labels: updated };
  } catch (cause: unknown) {
    relationError =
      cause instanceof Error ? cause.message : 'Failed to update labels';
  } finally {
    relationBusy = false;
  }
};

const nextLabelIds = (labelId: string): string[] => {
  const ids = (issue?.labels ?? []).map((label) => label.id);
  return ids.includes(labelId)
    ? ids.filter((candidate) => candidate !== labelId)
    : [...ids, labelId];
};

const removeAssignee = async (assignee: AssigneeSummary): Promise<void> => {
  if (!canEdit || !repository || !issue) return;
  const nextIds = (issue.assignees ?? [])
    .filter((candidate) => candidate.id !== assignee.id)
    .map((candidate) => candidate.id);
  relationBusy = true;
  relationError = null;
  try {
    const updated = await replaceIssueAssignees(
      repository.id,
      issue.id,
      nextIds,
    );
    issue = { ...issue, assignees: updated };
  } catch (cause: unknown) {
    relationError =
      cause instanceof Error ? cause.message : 'Failed to update assignees';
  } finally {
    relationBusy = false;
  }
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
  } catch (cause: unknown) {
    relationError =
      cause instanceof Error ? cause.message : 'Failed to search users';
    assigneeResults = [];
  } finally {
    assigneeSearching = false;
  }
};

const addAssignee = async (candidate: AssigneeCandidate): Promise<void> => {
  if (!canEdit || !repository || !issue) return;
  const nextIds = [...(issue.assignees ?? []).map((item) => item.id), candidate.id];
  relationBusy = true;
  relationError = null;
  try {
    const updated = await replaceIssueAssignees(
      repository.id,
      issue.id,
      nextIds,
    );
    issue = { ...issue, assignees: updated };
    assigneeQuery = '';
    assigneeResults = [];
    assigneeSearchAttempted = false;
  } catch (cause: unknown) {
    relationError =
      cause instanceof Error ? cause.message : 'Failed to update assignees';
  } finally {
    relationBusy = false;
  }
};

const changeMilestone = async (value: string): Promise<void> => {
  if (!canEdit || !repository || !issue) return;
  relationBusy = true;
  relationError = null;
  try {
    const milestone = await setIssueMilestone(
      repository.id,
      issue.id,
      value === '' ? null : value,
    );
    issue = {
      ...issue,
      milestone: milestone
        ? { id: milestone.id, title: milestone.title, state: milestone.state }
        : null,
    };
  } catch (cause: unknown) {
    relationError =
      cause instanceof Error ? cause.message : 'Failed to update milestone';
  } finally {
    relationBusy = false;
  }
};
</script>

<svelte:head>
  <title>{issue ? issue.title : 'Issue'} · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="issue-status" role="status">Loading issue…</div>
{:else if error}
  <div class="issue-status issue-status--error" role="alert">
    <h1>Issue unavailable</h1>
    <p>{error}</p>
    <a href={issuesHref}>Back to issues</a>
  </div>
{:else if issue && repository}
  <div class="issue-page">
    <RepositoryNav
      owner={repository.owner}
      repo={repository.slug}
      active={activeSection}
      issuesEnabled={repository.issues_enabled}
      canAdmin={canAdmin}
    />

    <article class="issue-detail" aria-labelledby="issue-title">
      <header class="issue-detail__header">
        <div>
          <h1 id="issue-title">{issue.title}</h1>
          <p class="issue-detail__meta">
            <span
              class="state-badge state-badge--{issue.state}"
            >
              <span class="visually-hidden">State: </span>{issue.state}
            </span>
            #{issue.id.slice(0, 7)} opened {formatDate(issue.created_at)}
          </p>
        </div>
        <div class="issue-detail__actions">
          {#if isAuthenticated}
            {#key issue.id}<TodoAction kind="issue" id={issue.id} />{/key}
            <button
              type="button"
              class="button"
              disabled={actionBusy}
              onclick={() => void toggleState()}
            >
              {actionBusy
                ? 'Updating…'
                : isClosed
                  ? 'Reopen issue'
                  : 'Close issue'}
            </button>
          {:else}
            <a class="button" href="/sign-in">Sign in to update this issue</a>
          {/if}
          <a class="button" href={issuesHref}>Back to issues</a>
        </div>
      </header>

      {#if actionError}
        <p class="message message--error" role="alert">{actionError}</p>
      {/if}

      <section class="issue-relations" aria-label="Issue metadata">
        <div class="relation">
          <h2>Labels</h2>
          {#if canEdit && repositoryLabels.length > 0}
            <fieldset class="label-editor">
              <legend class="visually-hidden">Edit labels</legend>
              {#each repositoryLabels as label (label.id)}
                <label class="label-option">
                  <input
                    type="checkbox"
                    checked={selectedLabelIds.has(label.id)}
                    disabled={relationBusy}
                    onchange={() => void toggleLabel(label.id)}
                  />
                  <span
                    class="label-chip"
                    style="border-color: {label.color}; color: {label.color};"
                  >
                    {label.name}
                  </span>
                </label>
              {/each}
            </fieldset>
          {:else if issue.labels.length > 0}
            <div class="chip-list">
              {#each issue.labels as label (label.id)}
                <span
                  class="label-chip"
                  style="border-color: {label.color}; color: {label.color};"
                >
                  {label.name}
                </span>
              {/each}
            </div>
          {:else}
            <p class="relation-empty">No labels</p>
          {/if}
        </div>

        <div class="relation">
          <h2>Assignees</h2>
          {#if issue.assignees.length > 0}
            <div class="chip-list">
              {#each issue.assignees as assignee (assignee.id)}
                <span class="assignee-chip">
                  {assignee.username}
                  {#if canEdit}
                    <button
                      type="button"
                      class="chip-remove"
                      aria-label={`Remove assignee ${assignee.username}`}
                      disabled={relationBusy}
                      onclick={() => void removeAssignee(assignee)}
                    >
                      ×
                    </button>
                  {/if}
                </span>
              {/each}
            </div>
          {:else}
            <p class="relation-empty">Unassigned</p>
          {/if}
          {#if canEdit}
            <form
              class="assignee-search"
              onsubmit={(event) => {
                event.preventDefault();
                void findAssignees();
              }}
            >
              <label class="visually-hidden" for="assignee-search">
                Search users to assign
              </label>
              <input
                id="assignee-search"
                type="search"
                bind:value={assigneeQuery}
                placeholder="Add assignee by username"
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
                      disabled={relationBusy || currentAssigneeIds.has(candidate.id)}
                      onclick={() => void addAssignee(candidate)}
                    >
                      {currentAssigneeIds.has(candidate.id)
                        ? `${candidate.username} (assigned)`
                        : candidate.username}
                    </button>
                  </li>
                {/each}
              </ul>
            {:else if assigneeSearchAttempted && !assigneeSearching}
              <p class="relation-empty" role="status">No user matched.</p>
            {/if}
          {/if}
        </div>

        <div class="relation">
          <h2>Milestone</h2>
          {#if canEdit && repositoryMilestones.length > 0}
            <label class="milestone-editor">
              <span class="visually-hidden">Change milestone</span>
              <select
                value={issue.milestone?.id ?? ''}
                disabled={relationBusy}
                onchange={(event) => void changeMilestone(event.currentTarget.value)}
              >
                <option value="">No milestone</option>
                {#each repositoryMilestones as milestone (milestone.id)}
                  <option value={milestone.id}>{milestone.title}</option>
                {/each}
              </select>
            </label>
          {:else if issue.milestone}
            <p class="milestone-value">
              {issue.milestone.title}
              <span class="milestone-state">{issue.milestone.state}</span>
            </p>
          {:else}
            <p class="relation-empty">No milestone</p>
          {/if}
        </div>

        {#if relationError}
          <p class="message message--error" role="alert">{relationError}</p>
        {/if}
      </section>

      <section class="issue-body" aria-label="Issue description">
        {#if issue.body.trim().length > 0}
          <MarkdownView source={issue.body} />
        {:else}
          <p class="issue-body__empty">No description provided.</p>
        {/if}
      </section>
    </article>

    <section class="comments" aria-labelledby="comments-heading">
      <h2 id="comments-heading">
        Comments <span class="comment-count">{comments.length}</span>
      </h2>

      {#if comments.length === 0}
        <p class="comment-empty" role="status">No comments yet.</p>
      {:else}
        <ol class="comment-list">
          {#each comments as comment (comment.id)}
            <li class="comment">
              <p class="comment__meta">
                {comment.id.slice(0, 7)} commented {formatDate(comment.created_at)}
              </p>
              <p class="comment__body">{comment.body}</p>
            </li>
          {/each}
        </ol>
      {/if}

      {#if isAuthenticated}
        <form
          class="comment-form"
          onsubmit={(event) => {
            event.preventDefault();
            void submitComment();
          }}
        >
          <label class="field">
            <span>Add a comment</span>
            <textarea
              bind:value={commentBody}
              rows="4"
              placeholder="Leave a comment"
            ></textarea>
          </label>
          {#if commentError}
            <p class="message message--error" role="alert">{commentError}</p>
          {/if}
          <div class="actions">
            <button
              type="submit"
              class="button button--primary"
              disabled={commentSubmitting || commentBody.trim().length === 0}
            >
              {commentSubmitting ? 'Commenting…' : 'Comment'}
            </button>
          </div>
        </form>
      {:else}
        <p class="comment-signin">
          <a href="/sign-in">Sign in</a> to join the conversation.
        </p>
      {/if}
    </section>
  </div>
{/if}

<style>
  .issue-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .issue-status--error { gap: var(--space-3); text-align: center; }
  .issue-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issue-status--error a { color: var(--color-signal-1); }
  .issue-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .issue-detail { margin-top: var(--space-4); overflow: hidden; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .issue-detail__header { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--space-4); flex-wrap: wrap; padding: var(--space-5); border-bottom: 1px solid var(--color-line-1); background: var(--color-surface-1); }
  .issue-detail__header h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issue-detail__meta { display: flex; align-items: center; gap: var(--space-2); margin: var(--space-2) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .issue-detail__actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  .state-badge { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); font: 600 var(--type-caption) var(--font-ui); text-transform: capitalize; }
  .state-badge--open { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .state-badge--closed { color: var(--color-ink-3); }
  .issue-relations { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-4); padding: var(--space-4) var(--space-5); border-bottom: 1px solid var(--color-line-1); background: var(--color-surface-1); }
  .relation { display: grid; align-content: start; gap: var(--space-2); min-width: 0; }
  .relation h2 { margin: 0; color: var(--color-ink-3); font: 500 var(--type-caption) var(--font-ui); text-transform: uppercase; letter-spacing: 0.04em; }
  .chip-list { display: flex; gap: var(--space-1); flex-wrap: wrap; }
  .label-chip { display: inline-flex; align-items: center; padding: 1px var(--space-2); border: 1px solid currentcolor; border-radius: var(--radius-pill); font: 500 var(--type-caption) var(--font-ui); line-height: 1.6; }
  .label-editor { display: flex; gap: var(--space-2); flex-wrap: wrap; margin: 0; padding: 0; border: 0; }
  .label-option { display: inline-flex; align-items: center; gap: var(--space-1); cursor: pointer; }
  .label-option input { width: 14px; height: 14px; }
  .assignee-chip { display: inline-flex; align-items: center; gap: var(--space-1); padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-1); background: var(--color-surface-2); font: 500 var(--type-caption) var(--font-ui); }
  .chip-remove { padding: 0 var(--space-1); border: none; color: var(--color-ink-3); background: transparent; font: var(--type-caption) var(--font-ui); cursor: pointer; }
  .chip-remove:hover { color: var(--color-status-error); }
  .assignee-search { display: flex; gap: var(--space-1); }
  .assignee-search input { min-height: 30px; min-width: 0; flex: 1; padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  .assignee-results { display: flex; gap: var(--space-1); margin: 0; padding: 0; list-style: none; flex-wrap: wrap; }
  .milestone-editor select { width: 100%; min-height: 32px; padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  .milestone-value { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 500 var(--type-caption) var(--font-ui); }
  .milestone-state { padding: 0 var(--space-1); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-3); text-transform: capitalize; }
  .relation-empty { margin: 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .issue-body { background: var(--color-surface-2); }
  .issue-body__empty { margin: 0; padding: var(--space-6); color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .comments { margin-top: var(--space-6); }
  .comments h2 { margin: 0 0 var(--space-3); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .comment-count { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); background: var(--color-surface-3); color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); }
  .comment-empty { margin: 0 0 var(--space-4); padding: var(--space-6); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); text-align: center; color: var(--color-ink-3); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .comment-list { display: grid; gap: var(--space-2); margin: 0 0 var(--space-4); padding: 0; list-style: none; }
  .comment { padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  .comment__meta { margin: 0 0 var(--space-2); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .comment__body { margin: 0; color: var(--color-ink-1); font: var(--type-body) var(--font-ui); line-height: 1.7; overflow-wrap: anywhere; white-space: pre-wrap; }
  .comment-form { display: grid; gap: var(--space-3); padding: var(--space-5); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .comment-signin { margin: 0; padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .comment-signin a { color: var(--color-signal-1); font-weight: 600; }
  .field { display: grid; gap: var(--space-2); color: var(--color-ink-2); font: 500 var(--type-caption) var(--font-ui); }
  .field textarea { min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); resize: vertical; }
  .field textarea:focus-visible, .button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .actions { display: flex; justify-content: flex-end; }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 38px; padding: var(--space-2) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); text-decoration: none; cursor: pointer; }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-surface-1); background: var(--color-signal-1); }
  .button--small { min-height: 30px; padding: var(--space-1) var(--space-3); font-size: var(--type-caption); }
  .button:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .message { margin: 0; font: var(--type-caption) var(--font-ui); }
  .message--error { color: var(--color-status-error); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  @media (max-width: 900px) { .issue-relations { grid-template-columns: 1fr; } }
  @media (max-width: 640px) { .issue-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } }
</style>
