<script lang="ts">
import { onMount } from 'svelte';
import { goto } from '$app/navigation';
import {
  closeRepositoryIssue,
  createIssueComment,
  deleteRepositoryIssue,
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
import type { Repository } from '$lib/api/repos';
import type { RepositoryPermissions } from '$lib/api/settings';
import { authState } from '$lib/auth.svelte';
import CommentForm from '$lib/components/CommentForm.svelte';
import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
import Icon from '$lib/components/Icon.svelte';
import MarkdownView from '$lib/components/MarkdownView.svelte';
import { recordViewedWork } from '$lib/dashboard/record-work-visit';
import TodoAction from '$lib/dashboard/TodoAction.svelte';
import { formatDateTime, formatRelativeTime } from '$lib/format-date';
import { instanceInfo } from '$lib/instance-info.svelte';
import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';
import IssuePageStatus from '../IssuePageStatus.svelte';
import NewIssueDialog from '../NewIssueDialog.svelte';
import IssueHierarchy from './IssueHierarchy.svelte';
import IssueFieldPanel from './IssueFieldPanel.svelte';

const workspace = useRepositoryWorkspace();

const { username, reponame, issueId }: { username: string; reponame: string; issueId: string } = $props();

let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let permissions = $state<RepositoryPermissions | null>(null);
let issue = $state<Issue | null>(null);
const commentPageSize = 100;
let comments = $state<IssueComment[]>([]);
let commentCount = $state(0);
let nextCommentPage = $state<number | null>(null);
let loadingComments = $state(false);
let commentsError = $state<string | null>(null);
let repositoryLabels = $state<Label[]>([]);
let repositoryMilestones = $state<Milestone[]>([]);

let commentBody = $state('');
let commentSubmitting = $state(false);
let commentError = $state<string | null>(null);

let actionBusy = $state(false);
let actionError = $state<string | null>(null);
let deleteDialog = $state<HTMLDialogElement>();
let deleteBusy = $state(false);
let deleteError = $state<string | null>(null);
let duplicateCount = $state(0);
let relationBusy = $state(false);
let relationError = $state<string | null>(null);

let assigneeQuery = $state('');
let assigneeResults = $state<AssigneeCandidate[]>([]);
let assigneeSearching = $state(false);
let assigneeSearchAttempted = $state(false);

const isClosed = $derived(issue?.state === 'closed');
const issuesHref = $derived(`/${username}/${reponame}/issues`);

const isAuthenticated = $derived(authState.isAuthenticated);
const roleAllowsIssueActions = $derived(
  isAuthenticated && !repository?.archived && !permissions?.archived && permissions?.issues_enabled === true,
);
const canAct = $derived(roleAllowsIssueActions && instanceInfo.repositoryWritesEnabled);
const canEdit = $derived(canAct && permissions?.can_write === true);
const canDiscuss = $derived(
  canAct && (permissions?.can_comment_on_issue ?? (permissions?.can_create_issue || permissions?.can_write)),
);
const canManageLifecycle = $derived(isAuthenticated && repository?.issues_enabled === true && !repository.archived &&
  !permissions?.archived && instanceInfo.repositoryWritesEnabled);
const canClose = $derived(canManageLifecycle && (issue?.can_close ?? canDiscuss));
const canDelete = $derived(canManageLifecycle && issue?.can_delete === true);
const selectedLabelIds = $derived(
  new Set((issue?.labels ?? []).map((label) => label.id)),
);
const viewedIssueId = $derived(issue?.id);
$effect(() => {
  if (viewedIssueId && instanceInfo.repositoryWritesEnabled) recordViewedWork('issue', viewedIssueId);
});

const currentAssigneeIds = $derived(
  new Set((issue?.assignees ?? []).map((assignee) => assignee.id)),
);

// Only show the current recorded close, never invent a history of prior transitions.
const closedAt = $derived(isClosed && !actionBusy ? issue?.closed_at : null);
const firstAfterClose = $derived(
  closedAt ? comments.findIndex((comment) => Date.parse(comment.created_at) > Date.parse(closedAt)) : -1,
);
const participants = $derived(
  [...new Set([issue?.author_username, ...comments.map((comment) => comment.author_username)]
    .filter((name): name is string => Boolean(name)))],
);

// Older payloads and test fixtures may omit the additive relation fields; the
// API always sends them, but normalising keeps the detail page renderable.
const normaliseIssue = (value: Issue): Issue => ({
  ...value,
  labels: value.labels ?? [],
  assignees: value.assignees ?? [],
  milestone: value.milestone ?? null,
  comments_count: value.comments_count ?? 0,
});

onMount(() => {
  let active = true;
  void load(() => active);
  return () => { active = false; };
});

async function load(isCurrent: () => boolean): Promise<void> {
  const signedIn = authState.isAuthenticated;
  try {
    const repositoryData = await workspace.repository(username, reponame);
    if (!isCurrent()) return;
    if (!repositoryData.issues_enabled) {
      throw new Error('Issues are disabled for this repository.');
    }
    const [permissionData, issueData, commentData, labelData, milestoneData] =
      await Promise.all([
        signedIn
          ? workspace.permissions(repositoryData.id).catch(() => null)
          : Promise.resolve(null),
        getRepositoryIssue(repositoryData.id, issueId),
        listIssueComments(issueId, { perPage: commentPageSize }),
        listRepositoryLabels(repositoryData.id).catch(() => []),
        listRepositoryMilestones(repositoryData.id).catch(() => []),
      ]);
    if (!isCurrent()) return;
    repository = repositoryData;
    permissions = permissionData;
    issue = normaliseIssue(issueData);
    comments = commentData.items;
    commentCount = commentData.total;
    nextCommentPage = commentData.page < commentData.total_pages ? commentData.page + 1 : null;
    repositoryLabels = labelData;
    repositoryMilestones = milestoneData;
  } catch (cause: unknown) {
    if (isCurrent()) error = cause instanceof Error ? cause.message : 'Failed to load issue';
  } finally {
    if (isCurrent()) loading = false;
  }
}

async function loadMoreComments(): Promise<void> {
  if (!nextCommentPage || loadingComments) return;
  loadingComments = true;
  commentsError = null;
  try {
    const page = await listIssueComments(issueId, { page: nextCommentPage, perPage: commentPageSize });
    // A just-posted comment may also arrive on the next page.
    const merged = new Map(comments.map((comment) => [comment.id, comment]));
    for (const item of page.items) merged.set(item.id, item);
    comments = [...merged.values()].sort((a, b) =>
      Date.parse(a.created_at) - Date.parse(b.created_at) || a.id.localeCompare(b.id),
    );
    commentCount = Math.max(page.total, comments.length);
    nextCommentPage = page.page < page.total_pages ? page.page + 1 : null;
  } catch (cause: unknown) {
    commentsError = cause instanceof Error ? cause.message : 'Failed to load more comments';
  } finally {
    loadingComments = false;
  }
}

const submitComment = async (): Promise<void> => {
  if (!canDiscuss || !issue || commentSubmitting) return;
  const body = commentBody.trim();
  if (body.length === 0) {
    commentError = 'A comment cannot be empty.';
    return;
  }
  commentSubmitting = true;
  commentError = null;
  try {
    const comment = await createIssueComment(issue.id, { body });
    if (!comments.some((item) => item.id === comment.id)) {
      comments = [...comments, comment];
      commentCount++;
    }
    commentBody = '';
  } catch (cause: unknown) {
    commentError =
      cause instanceof Error ? cause.message : 'Failed to add comment';
  } finally {
    commentSubmitting = false;
  }
};

const toggleState = async (): Promise<void> => {
  if (!canClose || !repository || !issue || actionBusy || relationBusy || deleteBusy) return;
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
    workspace.invalidateOpenCounts();
  } catch (cause: unknown) {
    issue = previous;
    actionError =
      cause instanceof Error ? cause.message : 'Failed to update issue';
  } finally {
    actionBusy = false;
  }
};

function openDelete(): void {
  if (!canDelete || deleteBusy || actionBusy || relationBusy || commentSubmitting) return;
  deleteError = null;
  deleteDialog?.showModal();
}

async function removeIssue(): Promise<void> {
  const dialog = deleteDialog;
  if (!canDelete || !repository || !issue || !dialog?.open || deleteBusy || actionBusy || relationBusy || commentSubmitting) return;
  deleteBusy = true;
  deleteError = null;
  try {
    await deleteRepositoryIssue(repository.id, issue.id);
  } catch (cause: unknown) {
    deleteError = cause instanceof Error ? cause.message : 'Could not delete the issue. Try again.';
    deleteBusy = false;
    return;
  }
  if (!dialog.isConnected) return;
  dialog.close();
  workspace.invalidateOpenCounts();
  try {
    await goto(issuesHref, { replaceState: true });
  } catch {
    issue = null;
    error = 'Issue deleted. Return to the issue list.';
  } finally {
    deleteBusy = false;
  }
}

const toggleLabel = async (labelId: string): Promise<void> => {
  if (!canEdit || !repository || !issue || actionBusy || relationBusy) return;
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
  if (!canEdit || !repository || !issue || actionBusy || relationBusy) return;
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
  if (!canEdit || !repository || !issue || actionBusy || relationBusy) return;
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
  if (!canEdit || !repository || !issue || actionBusy || relationBusy) return;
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

{#snippet avatar(name: string)}
  <span class="avatar" aria-hidden="true">{name.slice(0, 1).toUpperCase()}</span>
{/snippet}

{#snippet timestamp(value: string)}
  <time datetime={value} title={formatDateTime(value)}>{formatRelativeTime(value)}</time>
{/snippet}

{#snippet post(item: Issue | IssueComment, opening = false)}
  <div class="post" class:opening>
    <header class="byline">
      {#if item.author_username}
        {@render avatar(item.author_username)}
        <strong>{item.author_username}</strong>
      {/if}
      <span>{opening ? 'opened' : 'commented'} {@render timestamp(item.created_at)}</span>
    </header>
    <div class="post-body">
      {#if item.body.trim()}
        <MarkdownView source={item.body} compact />
      {:else}
        <p>No description provided.</p>
      {/if}
    </div>
  </div>
{/snippet}

{#snippet closure(date: string)}
  <li class="closed-event">
    <span class="closed-icon"><Icon name="check" /></span>
    <span>Issue closed {@render timestamp(date)}</span>
  </li>
{/snippet}

{#if loading}
  <IssuePageStatus loadingText="Loading issue…" />
{:else if error}
  <IssuePageStatus {error} heading="Issue unavailable" backHref={issuesHref} backLabel="Back to issues" />
{:else if issue && repository}
  <article class="issue-detail" aria-labelledby="issue-title">
    {#snippet closeAction()}
      <button type="button" class="button" disabled={actionBusy || relationBusy || deleteBusy} onclick={() => void toggleState()}>
        {actionBusy ? 'Updating…' : isClosed ? 'Reopen issue' : 'Close issue'}
      </button>
    {/snippet}
    <header class="issue-heading">
      <div>
        <h1 id="issue-title" aria-describedby={issue.number ? 'issue-number' : undefined}>{issue.title}{#if issue.number}{' '}<span id="issue-number" aria-hidden="true">#{issue.number}</span>{/if}</h1>
        <div class="summary">
          <span class="state-badge" class:closed={isClosed}>
            {#if isClosed}<Icon name="check" />{:else}<span class="open-icon"></span>{/if}
            <span class="visually-hidden">State: </span>{isClosed ? 'Closed' : 'Open'}
          </span>
          <span>{commentCount} {commentCount === 1 ? 'comment' : 'comments'}</span>
        </div>
      </div>
      <div class="issue-actions">
        <a class="back" href={issuesHref}><Icon name="arrow-left" /> Back to issues</a>
        {#if roleAllowsIssueActions && permissions?.can_create_issue}
          <NewIssueDialog repositoryId={repository.id} {issuesHref} canManage={permissions?.can_write === true} />
        {:else if !isAuthenticated && instanceInfo.repositoryWritesEnabled}
          <a class="button" href="/sign-in">Sign in to update this issue</a>
        {/if}
        {#if canDelete}
          {#if duplicateCount}
            <a class="button" href="#issue-duplicates">Remove duplicate links before deleting</a>
          {:else}
            <button type="button" class="button delete-issue" onclick={openDelete}
              disabled={deleteBusy || actionBusy || relationBusy || commentSubmitting}>Delete issue</button>
          {/if}
        {/if}
      </div>
    </header>

    <div class="issue-columns">
      <section class="issue-body" aria-label="Issue description">
        {@render post(issue, true)}
        {#key issue.id + ':' + (authState.user?.id ?? '')}
          <IssueHierarchy repositoryId={repository.id} issueId={issue.id} {issuesHref} bind:duplicateCount />
        {/key}
      </section>

      <aside class="issue-relations" aria-label="Issue metadata">
        {#key issue.id + ':' + (authState.user?.id ?? '')}
          <IssueFieldPanel repositoryId={repository.id} issueId={issue.id} />
        {/key}
        <div class="relation">
          <h2>Assignees</h2>
          {#if issue.assignees.length > 0}
            <div class="chip-list">
              {#each issue.assignees as assignee (assignee.id)}
                <span class="assignee-chip">
                  {@render avatar(assignee.username)}
                  <span>{assignee.username}</span>
                  {#if canEdit}
                    <button
                      type="button"
                      class="chip-remove"
                      aria-label={`Remove assignee ${assignee.username}`}
                      disabled={relationBusy || actionBusy}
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
                placeholder="Username"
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
                      disabled={relationBusy || actionBusy || currentAssigneeIds.has(candidate.id)}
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
          <h2>Labels</h2>
          {#if canEdit && repositoryLabels.length > 0}
            <fieldset class="label-editor">
              <legend class="visually-hidden">Edit labels</legend>
              {#each repositoryLabels as label (label.id)}
                <label class="label-option">
                  <input
                    type="checkbox"
                    checked={selectedLabelIds.has(label.id)}
                    disabled={relationBusy || actionBusy}
                    onchange={() => void toggleLabel(label.id)}
                  />
                  <span
                    class="label-chip"
                    style:--label-color={label.color}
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
                  style:--label-color={label.color}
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
          <h2>Milestone</h2>
          {#if canEdit && repositoryMilestones.length > 0}
            <label class="milestone-editor">
              <span class="visually-hidden">Change milestone</span>
              <select
                value={issue.milestone?.id ?? ''}
                disabled={relationBusy || actionBusy}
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
          <p class="message" role="alert">{relationError}</p>
        {/if}

        {#if participants.length && !nextCommentPage}
          <div class="relation">
            <h2>Participants</h2>
            <ul class="participants">
              {#each participants as name (name)}
                <li title={name} aria-label={name}>{@render avatar(name)}</li>
              {/each}
            </ul>
          </div>
        {/if}
        {#if isAuthenticated && instanceInfo.repositoryWritesEnabled}
          <div class="relation">
            {#key issue.id}<TodoAction kind="issue" id={issue.id} />{/key}
          </div>
        {/if}
      </aside>

      <section class="discussion" aria-label="Comments">
        {#if comments.length || closedAt}
          <ol class="timeline">
            {#each comments as comment, index (comment.id)}
              {#if closedAt && index === firstAfterClose}
                {@render closure(closedAt)}
              {/if}
              <li>{@render post(comment)}</li>
            {/each}
            {#if closedAt && firstAfterClose < 0 && !nextCommentPage}
              {@render closure(closedAt)}
            {/if}
          </ol>
        {/if}

        {#if nextCommentPage}
          <button type="button" class="button" disabled={loadingComments} onclick={() => void loadMoreComments()}>
            {loadingComments ? 'Loading comments…' : 'Load more comments'}
          </button>
          {#if commentsError}<p class="message" role="alert">{commentsError}</p>{/if}
        {/if}

        {#if actionError}<p class="message" role="alert">{actionError}</p>{/if}
        {#if canDiscuss}
          <CommentForm bind:value={commentBody} submitting={commentSubmitting} error={commentError} onsubmit={submitComment}>
            {#if canClose}{@render closeAction()}{/if}
          </CommentForm>
        {:else if canClose}
          {@render closeAction()}
        {:else if instanceInfo.readOnly}
          {#if commentBody}
            <div class="comment-draft">
              <p class="message" role="status">This instance is read-only. You can copy your unsent comment.</p>
              <label for="issue-comment-draft">Unsent comment</label>
              <textarea id="issue-comment-draft" value={commentBody} rows="4" readonly></textarea>
            </div>
          {/if}
        {:else if !isAuthenticated && instanceInfo.repositoryWritesEnabled}
          <p class="comment-signin"><a href="/sign-in">Sign in</a> to join the conversation.</p>
        {:else if isAuthenticated && !permissions}
          <p class="message" role="alert">Could not verify your access. Refresh to try again.</p>
        {/if}
      </section>
    </div>
    <dialog use:dismissOnBackdrop bind:this={deleteDialog} class="settings-dialog settings-controls overlay-glass"
      aria-labelledby="delete-issue-title" aria-describedby="delete-issue-copy"
      oncancel={(event) => { if (deleteBusy) event.preventDefault(); }}>
      <form onsubmit={(event) => { event.preventDefault(); void removeIssue(); }}>
        <h2 id="delete-issue-title">Delete issue?</h2>
        <p id="delete-issue-copy">Permanently delete <strong>{issue.title}</strong> and its discussion? This cannot be undone.</p>
        {#if deleteError}<p role="alert">{deleteError}</p>{/if}
        <div class="settings-actions">
          <button type="button" disabled={deleteBusy} onclick={() => deleteDialog?.close()}>Cancel</button>
          <button type="submit" class="settings-danger" aria-disabled={deleteBusy || !canDelete || undefined}>{deleteBusy ? 'Deleting…' : 'Delete issue'}</button>
        </div>
      </form>
    </dialog>
  </article>
{/if}

<style>
  .issue-detail {
    container-type: inline-size;
    max-width: var(--layout-forge);
    margin: var(--space-6) auto 0;
    color: var(--color-ink-1);
    overflow-wrap: anywhere;
  }
  .issue-heading, .issue-actions, .summary, .state-badge, .back, .button, .byline, .closed-event {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }
  .issue-heading { align-items: start; gap: var(--space-4); margin-bottom: var(--space-6); }
  .delete-issue { color: var(--color-status-error); }
  .settings-danger[aria-disabled='true'] { opacity: .65; cursor: wait; }
  .issue-heading > :first-child { flex: 1 1 26rem; min-width: 0; }
  h1 { margin: 0; font: 650 var(--type-title) var(--font-ui); letter-spacing: -0.025em; }
  #issue-number { font-weight: 400; color: var(--color-ink-3); }
  .summary, .byline, .closed-event, .back, .relation-empty, .post-body > p, .comment-signin {
    color: var(--color-ink-3);
    font: var(--type-meta) var(--font-ui);
  }
  .summary { margin-top: var(--space-3); gap: var(--space-3); }
  .state-badge {
    padding: var(--space-1) var(--space-3);
    border-radius: var(--radius-pill);
    background: var(--color-surface-selected);
    color: var(--color-signal-1);
    font-weight: 650;
  }
  .open-icon { width: .9em; aspect-ratio: 1; border: 2px solid currentColor; border-radius: 50%; }
  .state-badge.closed { background: var(--color-surface-3); color: var(--color-ink-2); }
  .issue-actions { gap: var(--space-4); }
  .back { text-decoration: none; min-height: 38px; }
  .back:hover, .comment-signin a { color: var(--color-signal-1); text-decoration: underline; }
  .issue-columns {
    display: grid;
    grid-template-columns: minmax(0, 1fr) clamp(15rem, 24%, 18rem);
    grid-template-rows: auto 1fr;
    grid-template-areas: "body metadata" "comments metadata";
    gap: var(--space-5) var(--space-8);
    align-items: start;
  }
  .issue-columns > *, .discussion > *, .timeline > *, .relation > * { min-width: 0; }
  .issue-body { grid-area: body; }
  .discussion { grid-area: comments; display: grid; gap: var(--space-5); }
  .comment-draft { display: grid; gap: var(--space-2); }
  .post {
    --edge: var(--color-line-1);
    border: var(--border-width) solid var(--edge);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }
  .byline {
    margin: 0;
    padding: var(--space-2) var(--space-4);
    background: var(--color-surface-2);
    border-radius: var(--radius-panel) var(--radius-panel) 0 0;
    border-bottom: var(--border-width) solid var(--edge);
  }
  .opening { --edge: color-mix(in srgb, var(--color-signal-1) 38%, var(--color-line-1)); }
  .opening .byline { background: color-mix(in srgb, var(--color-signal-1) 7%, var(--color-surface-1)); }
  .byline strong { color: var(--color-ink-1); }
  .byline span:last-child { color: var(--color-ink-2); }
  .byline span:only-child::first-letter { text-transform: uppercase; }
  .post-body { padding: var(--space-5); }
  .post-body :global(.markdown-body > :first-child) { margin-top: 0; }
  .timeline, .participants, .assignee-results { list-style: none; margin: 0; padding: 0; }
  .timeline { display: grid; gap: var(--space-5); }
  .timeline li { position: relative; }
  .timeline li::before {
    content: "";
    position: absolute;
    left: calc(var(--space-4) + var(--space-3));
    bottom: 100%;
    height: var(--space-5);
    border-left: 2px solid var(--color-line-1);
  }
  .closed-event { padding-left: var(--space-4); }
  .closed-icon, .avatar {
    display: inline-grid;
    place-items: center;
    width: var(--space-6);
    height: var(--space-6);
    flex: none;
    border-radius: 50%;
    background: var(--color-surface-3);
    color: var(--color-ink-2);
    font: 650 var(--type-caption) var(--font-ui);
  }
  .avatar { color: var(--color-signal-1); border: var(--border-width) solid var(--color-line-1); }
  .issue-relations { grid-area: metadata; }
  .relation { display: grid; gap: var(--space-2); padding: var(--space-4) 0; }
  .relation:first-child { padding-top: var(--space-2); }
  .relation + .relation { border-top: var(--border-width) solid var(--color-line-1); }
  .relation h2 { margin: 0; font: 650 var(--type-meta) var(--font-ui); }
  .relation-empty, .post-body > p, .comment-signin, .message { margin: 0; }
  .chip-list, .participants, .assignee-results, .label-editor, .assignee-search, .milestone-value {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .label-editor { margin: 0; padding: 0; border: 0; }
  .label-option, .assignee-chip, .milestone-value { display: flex; align-items: center; gap: var(--space-1); max-width: 100%; }
  .label-option { cursor: pointer; }
  .label-option input { margin: 0; width: 16px; height: 16px; accent-color: var(--color-signal-1); flex: none; }
  .label-chip, .milestone-state {
    padding: 2px var(--space-2);
    border: var(--border-width) solid var(--label-color, var(--color-line-2));
    border-radius: var(--radius-pill);
    background: color-mix(in srgb, var(--label-color, transparent) 12%, transparent);
    color: var(--color-ink-1);
    font: 500 var(--type-caption) var(--font-ui);
  }
  .assignee-chip, .milestone-value { margin: 0; font: 500 var(--type-meta) var(--font-ui); }
  .milestone-state { text-transform: capitalize; }
  .chip-remove { padding: var(--space-1); border: none; color: var(--color-ink-3); background: transparent; cursor: pointer; }
  .chip-remove:hover { color: var(--color-status-error); }
  .assignee-search { flex-wrap: nowrap; }
  .assignee-search input { flex: 1; }
  .assignee-search input, .milestone-editor select { width: 100%; min-height: 34px; font: var(--type-meta) var(--font-ui); }
  .button {
    justify-content: center;
    min-height: 38px;
    padding: var(--space-2) var(--space-4);
    border: var(--border-width) solid var(--color-line-2);
    border-radius: var(--radius-control);
    color: var(--color-ink-1);
    background: var(--color-surface-1);
    font: 500 var(--type-body) var(--font-ui);
    text-decoration: none;
    cursor: pointer;
  }
  .discussion > .button { justify-self: start; }
  .button:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .button:not(:disabled):hover { background: var(--color-surface-3); }
  .button--small { min-height: 34px; padding: var(--space-1) var(--space-3); font-size: 13px; }
  .message { color: var(--color-status-error); font: var(--type-meta) var(--font-ui); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  @container (max-width: 46rem) {
    .issue-columns { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto; grid-template-areas: "body" "metadata" "comments"; }
    .issue-relations { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); column-gap: var(--space-5); }
    .relation, .relation:first-child { align-content: start; min-width: 0; padding: var(--space-3) 0; }
    .relation:first-child { border-top: var(--border-width) solid var(--color-line-1); }
    .timeline li:first-child::before { display: none; }
    .issue-heading { margin-bottom: var(--space-4); gap: var(--space-3); }
    h1 { font: 650 var(--type-heading) var(--font-ui); }
    .post-body { padding: var(--space-4); }
    .button, .assignee-search input, .milestone-editor select { min-height: 42px; }
    .button { padding: var(--space-2) var(--space-3); }
  }
</style>
