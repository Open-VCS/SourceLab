<script lang="ts">
// biome-ignore-all lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
import { page } from '$app/state';

import {
  closeRepositoryIssue,
  createIssueComment,
  getRepositoryIssue,
  listIssueComments,
  reopenRepositoryIssue,
  type Issue,
  type IssueComment,
} from '$lib/api/issues';
import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import { authState, initialiseAuth } from '$lib/auth.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import MarkdownView from '$lib/components/MarkdownView.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import RepositoryNav from '$lib/components/RepositoryNav.svelte';
import { repositorySectionFromPath } from '$lib/repositories/navigation';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
const issueId = $derived(page.params.issue_id);

let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let issue = $state<Issue | null>(null);
let comments = $state<IssueComment[]>([]);

let commentBody = $state('');
let commentSubmitting = $state(false);
let commentError = $state<string | null>(null);

let actionBusy = $state(false);
let actionError = $state<string | null>(null);

const isClosed = $derived(issue?.state === 'closed');
const issuesHref = $derived(`/${username}/${reponame}/issues`);
const activeSection = $derived(repositorySectionFromPath(page.url.pathname));
const canAdmin = $derived(repository?.owner === authState.user?.username);
const isAuthenticated = $derived(authState.isAuthenticated);

const formatDate = (value: string): string => {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
};

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame || !issueId) {
    return;
  }
  void load();
});

const load = async (): Promise<void> => {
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
    const [issueData, commentData] = await Promise.all([
      getRepositoryIssue(repositoryData.id, issueId ?? ''),
      listIssueComments(issueId ?? '', { perPage: 100 }),
    ]);
    issue = issueData;
    comments = commentData.items;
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
        ? await closeRepositoryIssue(repository.id, previous.id)
        : await reopenRepositoryIssue(repository.id, previous.id);
  } catch (cause: unknown) {
    issue = previous;
    actionError =
      cause instanceof Error ? cause.message : 'Failed to update issue';
  } finally {
    actionBusy = false;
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
              aria-label={`State: ${issue.state}`}
            >
              {issue.state}
            </span>
            #{issue.id.slice(0, 7)} opened {formatDate(issue.created_at)}
          </p>
        </div>
        <div class="issue-detail__actions">
          {#if isAuthenticated}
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
  .button:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .message { margin: 0; font: var(--type-caption) var(--font-ui); }
  .message--error { color: var(--color-status-error); }
  @media (max-width: 640px) { .issue-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } }
</style>
