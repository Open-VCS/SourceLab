<script lang="ts">
import { goto } from '$app/navigation';
import { page } from '$app/state';
import { fetchHistory, fetchReadme, type HistoryEntry } from '$lib/api/lore';
import { fetchRepositoryByOwnerAndSlug } from '$lib/api/repos';
import {
  fetchRepositoryPermissions,
  type RepositoryPermissions,
} from '$lib/api/settings';
import { authState, initialiseAuth } from '$lib/auth.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import Icon from '$lib/components/Icon.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import RepositoryBrowser from './RepositoryBrowser.svelte';
import CodeDropdown from './CodeDropdown.svelte';
import MarkdownView from '$lib/components/MarkdownView.svelte';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let loading = $state(true);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let error = $state<string | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let repository = $state<{
  id: string;
  slug: string;
  owner: string;
  description: string;
  visibility: string;
  archived: boolean;
  issues_enabled: boolean;
  pulls_enabled: boolean;
  provisioning_state: string;
  lore_remote_name: string;
  lore_remote_url: string | null;
  created_at: string;
} | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let latestCommit = $state<HistoryEntry | null>(null);
let historyTotal = $state(0);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let readme = $state<string | null>(null);
let fileSelected = $state(false);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let contentWarning = $state<string | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let permissions = $state<RepositoryPermissions | null>(null);

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const commitCount = $derived(historyTotal);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const showIssues = $derived(permissions?.issues_enabled !== false);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const showPulls = $derived(permissions?.pulls_enabled !== false);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const showSettings = $derived(permissions?.can_admin === true);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const isArchived = $derived(repository?.archived === true || permissions?.archived === true);

$effect(() => {
  if (authState.status === 'anonymous')
    void goto('/sign-in', { replaceState: true });
});

$effect(() => {
  if (!authState.isAuthenticated || !username || !reponame) return;
  loading = true;
  error = null;
  contentWarning = null;
  latestCommit = null;
  historyTotal = 0;
  permissions = null;

  // Fetch repository metadata by owner and slug
  fetchRepositoryByOwnerAndSlug(username, reponame)
    .then(async (data) => {
      repository = data;
      void fetchRepositoryPermissions(data.id)
        .then((result) => {
          permissions = result;
        })
        .catch(() => {
          // Permissions are an enhancement; the code view still works without them.
        });
      if (data.provisioning_state !== 'active') return;

      const repoId = data.id;

      // Load the latest commit and README in parallel; the browser owns its tree state.
      const [historyResult, readmeResult] = await Promise.allSettled([
        fetchHistory(repoId, 1).then((r) => {
          latestCommit = r.entries[0] ?? null;
          historyTotal = r.total ?? r.entries.length;
        }),
        fetchReadme(repoId).then((r) => {
          readme = r.content;
        }),
      ]);
      const warnings: string[] = [];
      if (historyResult.status === 'rejected')
        warnings.push('Repository history could not be loaded.');
      if (
        readmeResult.status === 'rejected' &&
        !isExpectedReadmeAbsence(readmeResult.reason)
      ) {
        warnings.push('README could not be loaded.');
      }
      contentWarning = warnings.length > 0 ? warnings.join(' ') : null;
    })
    .catch((cause: unknown) => {
      error =
        cause instanceof Error ? cause.message : 'Failed to load repository';
    })
    .finally(() => {
      loading = false;
    });
});

const isExpectedReadmeAbsence = (cause: unknown): boolean =>
  cause instanceof Error && /\b404\b|not found/i.test(cause.message);
</script>

<svelte:head>
  <title>{username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="repo-loading" role="status">Loading repository…</div>
{:else if error}
  <div class="repo-error" role="alert">
    <h1>Repository not found</h1>
    <p>{error}</p>
    <a href="/dashboard">Back to dashboard</a>
  </div>
{:else if repository}
  <div class="repo-page">
    <header class="repo-header">
      <div class="repo-header__main">
        <div class="repo-title">
          <Icon name="folder" />
          <a
            class="repo-owner"
            href={`/explore?owner=${encodeURIComponent(username ?? '')}`}
            title={`Show repositories owned by ${username}`}
          >{username}</a>
          <span class="repo-separator">/</span>
          <h1>{repository.slug}</h1>
          <span class="visibility-badge visibility-badge--{repository.visibility}">{repository.visibility}</span>
          {#if repository.provisioning_state !== 'active'}
            <span class="provisioning-badge">
              {repository.provisioning_state === 'failed' ? 'Provisioning failed' : 'Provisioning pending'}
            </span>
          {/if}
        </div>
        <div class="repo-actions">
          <CodeDropdown loreRemoteUrl={repository.lore_remote_url} />
          {#if showIssues}
            <a class="button" href="/{username}/{reponame}/issues"><Icon name="file-text" /> Issues</a>
          {/if}
        </div>
      </div>
      <p class="repo-description">
        {#if repository.description}
          {repository.description}
        {:else if repository.provisioning_state === 'active'}
          Managed Lore repository.
        {:else if repository.provisioning_state === 'failed'}
          Repository is unavailable because provisioning failed.
        {:else}
          Repository is waiting for setup to finish.
        {/if}
      </p>
    </header>

    <nav class="repo-tabs" aria-label="Repository navigation">
      <a class="repo-tab repo-tab--active" aria-current="page" href="/{username}/{reponame}"><Icon name="file-text" /> Code</a>
      <a class="repo-tab" href="/{username}/{reponame}/commits"><Icon name="arrow-right" /> Commits</a>
      {#if showIssues}
        <a class="repo-tab" href="/{username}/{reponame}/issues"><Icon name="file-text" /> Issues</a>
      {/if}
      {#if showPulls}
        <span
          class="repo-tab repo-tab--disabled"
          aria-disabled="true"
          title="Repository-level pull requests are not exposed by the current API. Account-level pull requests are listed on the dashboard."
        ><Icon name="arrow-right" /> Pull requests <span class="tab-count">Unavailable</span></span>
      {/if}
      {#if showSettings}
        <a class="repo-tab" href="/{username}/{reponame}/settings"><Icon name="settings" /> Settings</a>
      {/if}
    </nav>

    {#if isArchived}
      <div class="repo-archived" role="status">
        <strong>This repository is archived.</strong>
        It remains readable, but new changes are rejected until an administrator unarchives it.
      </div>
    {/if}

    <div class="repo-layout">
      <main class="repo-main">
        {#if contentWarning}
          <div class="repo-content-warning" role="alert">{contentWarning}</div>
        {/if}
        {#if repository.provisioning_state === 'active'}
          <RepositoryBrowser
            repoId={repository.id ?? ''}
            commitCount={commitCount}
            commitsHref={`/${username}/${reponame}/commits`}
            latestCommit={latestCommit}
            onFileSelection={(selected) => fileSelected = selected}
          />

          {#if readme && !fileSelected}
            <section class="readme" aria-labelledby="readme-heading">
              <h2 id="readme-heading"><Icon name="file-text" /> README</h2>
              <div class="readme__content"><MarkdownView source={readme} /></div>
            </section>
          {/if}
        {:else}
          <section class="repo-availability" role="status">
            <h2>{repository.provisioning_state === 'failed' ? 'Repository unavailable' : 'Repository pending'}</h2>
            <p>
              {repository.provisioning_state === 'failed'
                ? 'Lore content is unavailable because repository provisioning failed.'
                : 'Lore content will be available after repository setup is active.'}
            </p>
          </section>
        {/if}
      </main>

      <aside class="repo-sidebar">
        <section class="sidebar-section">
          <h2>About</h2>
          <p class="sidebar-description">
            {repository.provisioning_state === 'active'
              ? 'Managed Lore repository.'
              : 'Repository content is unavailable until provisioning is active.'}
          </p>
          <div class="sidebar-meta">
            <span>Provisioning: <strong>{repository.provisioning_state}</strong></span>
          </div>
        </section>
        <section class="sidebar-section">
          <h2>Lore Info</h2>
          <p class="sidebar-empty">
            {repository.provisioning_state === 'active'
              ? 'Available in managed Lore.'
              : 'Not available while repository provisioning is incomplete.'}
          </p>
        </section>
      </aside>
    </div>
  </div>
{/if}

<style>
  .repo-loading, .repo-error { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .repo-error { text-align: center; gap: var(--space-4); }
  .repo-error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .repo-error a, .repo-owner { color: var(--color-signal-1); }
  .repo-owner { text-decoration: none; }
  .repo-owner:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .repo-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .repo-header { padding-bottom: var(--space-5); border-bottom: 1px solid var(--color-line-1); }
  .repo-header__main, .repo-title, .repo-actions, .repo-tab, .file-browser__header, .readme h2 { display: flex; align-items: center; }
  .repo-header__main { justify-content: space-between; gap: var(--space-4); flex-wrap: wrap; }
  .repo-title { gap: var(--space-2); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repo-title h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .repo-separator { color: var(--color-ink-3); }
  .repo-description { margin: var(--space-3) 0 0 1.5rem; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .visibility-badge { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-pill); font: 500 var(--type-caption) var(--font-ui); }
  .visibility-badge--public { color: var(--color-signal-1); border-color: var(--color-signal-1); }
  .visibility-badge--private { color: var(--color-ink-2); }
  .provisioning-badge { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-status-attention); border-radius: var(--radius-pill); color: var(--color-status-attention); font: 500 var(--type-caption) var(--font-ui); }
  .repo-actions { gap: var(--space-2); }
  .button { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-caption) var(--font-ui); text-decoration: none; cursor: pointer; }
  .button:hover { border-color: var(--color-line-2); background: var(--color-surface-3); }
  .repo-tabs { display: flex; gap: var(--space-1); overflow-x: auto; padding: var(--space-4) 0; border-bottom: 1px solid var(--color-line-1); }
  .repo-tab { flex: 0 0 auto; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border-radius: var(--radius-control); color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
  .repo-tab:hover, .repo-tab--active { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .repo-tab--disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .repo-tab--disabled:hover { color: var(--color-ink-disabled); background: transparent; }
  .tab-count { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); background: var(--color-surface-3); font: var(--type-caption) var(--font-mono); }
  .repo-tab:focus-visible, .button:focus-visible, .repo-error a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  .repo-layout { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: var(--space-8); padding-top: var(--space-6); }
  .repo-main { min-width: 0; }
  .repo-content-warning { margin-bottom: var(--space-4); padding: var(--space-3) var(--space-4); border: 1px solid var(--color-status-attention); border-radius: var(--radius-control); color: var(--color-status-attention); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  .repo-archived { margin-top: var(--space-4); padding: var(--space-3) var(--space-4); border: 1px solid var(--color-status-attention); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  .repo-archived strong { color: var(--color-status-attention); }
  .repo-availability { padding: var(--space-8); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); }
  .repo-availability h2 { margin: 0 0 var(--space-3); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .repo-availability p { margin: 0; font: var(--type-body) var(--font-ui); }
  .file-browser, .readme { overflow: hidden; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  .file-browser__header { justify-content: space-between; padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .file-list, .readme__content { background: var(--color-surface-2); }
  .file-empty { padding: var(--space-8); text-align: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .file-row { display: grid; grid-template-columns: 24px minmax(120px, 1fr); gap: var(--space-3); align-items: center; min-height: 40px; padding: var(--space-2) var(--space-4); border: none; border-bottom: 1px solid var(--color-line-1); font: var(--type-meta) var(--font-ui); background: transparent; cursor: pointer; width: 100%; text-align: left; }
  .file-row:last-child { border-bottom: 0; }
  .file-row:hover { background: var(--color-surface-1); }
  .file-icon { color: var(--color-signal-1); }
  .file-name { color: var(--color-ink-1); font-family: var(--font-mono); }
  .readme { margin-top: var(--space-6); }
  .readme h2 { gap: var(--space-2); margin: 0; padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-1); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); }
  .readme__content { padding: var(--space-6); }
  .repo-sidebar { display: grid; align-self: start; gap: var(--space-6); }
  .sidebar-section h2 { margin: 0 0 var(--space-3); padding-bottom: var(--space-3); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .sidebar-description, .sidebar-empty { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .sidebar-empty { color: var(--color-ink-3); font-size: var(--type-caption); }
  .sidebar-meta { display: flex; gap: var(--space-4); margin-top: var(--space-3); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .sidebar-meta strong { color: var(--color-ink-1); }
  @media (max-width: 1024px) { .repo-layout { grid-template-columns: 1fr; } .repo-sidebar { order: -1; grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (max-width: 640px) { .repo-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } .repo-title h1 { font-size: 26px; } .repo-description { margin-left: 0; } .repo-sidebar { grid-template-columns: 1fr; gap: var(--space-5); } .file-row { grid-template-columns: 24px minmax(0, 1fr); min-height: 40px; } .readme__content { padding: var(--space-4); } .repo-tab { padding: var(--space-1) var(--space-2); } }
</style>
