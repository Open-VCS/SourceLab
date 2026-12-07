<script lang="ts">
import { page } from '$app/state';

import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import {
  fetchRepositoryPermissions,
  type RepositoryPermissions,
} from '$lib/api/settings';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import Icon from '$lib/components/Icon.svelte';
import IssueComposer from '$lib/components/IssueComposer.svelte';
import RepositoryNav from '$lib/components/RepositoryNav.svelte';
import { repositorySectionFromPath } from '$lib/repositories/navigation';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);

let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let permissions = $state<RepositoryPermissions | null>(null);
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
      pullsEnabled={repository.pulls_enabled}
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
      <section class="issue-form" aria-label="Issue composer">
        <IssueComposer repositoryId={repository.id} {issuesHref} canManage={permissions?.can_write === true} />
      </section>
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
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 38px; padding: var(--space-2) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); text-decoration: none; cursor: pointer; }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-surface-1); background: var(--color-signal-1); }
  @media (max-width: 640px) { .issue-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } }
</style>
