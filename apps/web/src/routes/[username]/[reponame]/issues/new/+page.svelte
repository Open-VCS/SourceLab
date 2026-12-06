<script lang="ts">
// biome-ignore-all lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
import { goto } from '$app/navigation';
import { page } from '$app/state';

import { createRepositoryIssue } from '$lib/api/issues';
import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import {
  fetchRepositoryPermissions,
  type RepositoryPermissions,
} from '$lib/api/settings';
import { authState, initialiseAuth } from '$lib/auth.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import Icon from '$lib/components/Icon.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import RepositoryNav from '$lib/components/RepositoryNav.svelte';
import { repositorySectionFromPath } from '$lib/repositories/navigation';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);

let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let permissions = $state<RepositoryPermissions | null>(null);
let title = $state('');
let body = $state('');
let submitting = $state(false);
let formError = $state<string | null>(null);

const issuesHref = $derived(`/${username}/${reponame}/issues`);
const activeSection = $derived(repositorySectionFromPath(page.url.pathname));
const canAdmin = $derived(permissions?.can_admin === true);
const issuesEnabled = $derived(
  permissions?.issues_enabled ?? repository?.issues_enabled ?? true,
);
const canCreateIssue = $derived(
  authState.isAuthenticated && permissions?.can_create_issue === true,
);
const signInHref = $derived(
  `/sign-in?return_to=${encodeURIComponent(`/${username}/${reponame}/issues/new`)}`,
);
const titleValid = $derived(
  title.trim().length > 0 && title.trim().length <= 255,
);

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame) return;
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
    if (authState.isAuthenticated) {
      permissions = await fetchRepositoryPermissions(repositoryData.id).catch(
        () => null,
      );
    } else {
      permissions = null;
    }
  } catch (cause: unknown) {
    error =
      cause instanceof Error ? cause.message : 'Failed to load repository';
  } finally {
    loading = false;
  }
};

const submit = async (): Promise<void> => {
  if (!repository || submitting) return;
  const trimmedTitle = title.trim();
  if (trimmedTitle.length === 0) {
    formError = 'A title is required.';
    return;
  }
  if (trimmedTitle.length > 255) {
    formError = 'A title must be 255 characters or fewer.';
    return;
  }
  submitting = true;
  formError = null;
  try {
    const issue = await createRepositoryIssue(repository.id, {
      title: trimmedTitle,
      body,
    });
    await goto(`/${username}/${reponame}/issues/${issue.id}`);
  } catch (cause: unknown) {
    formError =
      cause instanceof Error
        ? cause.message
        : 'Failed to create the issue. Try again.';
  } finally {
    submitting = false;
  }
};
</script>

<svelte:head>
  <title>New issue · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="issue-status" role="status">Loading…</div>
{:else if error}
  <div class="issue-status issue-status--error" role="alert">
    <h1>Repository unavailable</h1>
    <p>{error}</p>
    <a href={issuesHref}>Back to issues</a>
  </div>
{:else if repository}
  <div class="issue-page">
    <RepositoryNav
      owner={repository.owner}
      repo={repository.slug}
      active={activeSection}
      issuesEnabled={issuesEnabled}
      canAdmin={canAdmin}
    />

    <header class="issue-header">
      <h1><Icon name="file-text" /> New issue</h1>
      <a class="button" href={issuesHref}>Cancel</a>
    </header>

    {#if !issuesEnabled}
      <section class="issue-notice" role="status">
        <h2>Issues are disabled</h2>
        <p>
          An administrator can enable issue tracking from the repository
          settings.
        </p>
      </section>
    {:else if !authState.isAuthenticated}
      <section class="issue-notice" role="status">
        <h2>Sign in to create an issue</h2>
        <p>
          Issues in {repository.owner}/{repository.slug} are public to read, but
          creating one requires an account with write access.
        </p>
        <a class="button button--primary" href={signInHref}>Sign in</a>
      </section>
    {:else if !canCreateIssue}
      <section class="issue-notice" role="status">
        <h2>You cannot create issues here</h2>
        <p>
          Your account does not have permission to create issues in this
          repository.
        </p>
        <a class="button" href={issuesHref}>Back to issues</a>
      </section>
    {:else}
      <form
        class="issue-form"
        onsubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <label class="field">
          <span>Title</span>
          <input
            type="text"
            bind:value={title}
            maxlength="255"
            required
            aria-invalid={formError !== null && !titleValid}
            placeholder="Summarise the problem"
          />
        </label>
        <label class="field">
          <span>Description</span>
          <textarea
            bind:value={body}
            rows="8"
            placeholder="Add context, steps to reproduce, or expected behaviour"
          ></textarea>
        </label>
        {#if formError}
          <p class="message message--error" role="alert">{formError}</p>
        {/if}
        <div class="actions">
          <button
            type="submit"
            class="button button--primary"
            disabled={submitting || !titleValid}
          >
            {submitting ? 'Creating…' : 'Create issue'}
          </button>
        </div>
      </form>
    {/if}
  </div>
{/if}

<style>
  .issue-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .issue-status--error { gap: var(--space-3); text-align: center; }
  .issue-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issue-status--error a { color: var(--color-signal-1); }
  .issue-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .issue-header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-top: var(--space-4); padding-bottom: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  .issue-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .issue-notice { margin-top: var(--space-6); padding: var(--space-6); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .issue-notice h2 { margin: 0 0 var(--space-2); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .issue-notice p { margin: 0 0 var(--space-4); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .issue-form { display: grid; gap: var(--space-4); margin-top: var(--space-6); padding: var(--space-5); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .field { display: grid; gap: var(--space-2); color: var(--color-ink-2); font: 500 var(--type-caption) var(--font-ui); }
  .field input, .field textarea { min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  .field textarea { resize: vertical; }
  .field input:focus-visible, .field textarea:focus-visible, .button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .actions { display: flex; justify-content: flex-end; }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 38px; padding: var(--space-2) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); text-decoration: none; cursor: pointer; }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-surface-1); background: var(--color-signal-1); }
  .button:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .message { margin: 0; font: var(--type-caption) var(--font-ui); }
  .message--error { color: var(--color-status-error); }
  @media (max-width: 640px) { .issue-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } }
</style>
