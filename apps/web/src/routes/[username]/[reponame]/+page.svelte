<script lang="ts">
import { page } from '$app/state';
import {
  fetchHistory,
  fetchReadme,
  fetchRepositoryBranches,
  fetchRepositoryStar,
  type HistoryEntry,
  type ReadmeResponse,
} from '$lib/api/lore';
import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import { fetchRepositoryPermissions, type RepositoryPermissions } from '$lib/api/settings';
import { setWorkStar } from '$lib/api/work';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import Icon from '$lib/components/Icon.svelte';
import MarkdownView from '$lib/components/MarkdownView.svelte';
import RepositoryNav from '$lib/components/RepositoryNav.svelte';
import { recordViewedWork } from '$lib/dashboard/record-work-visit';
import CodeDropdown from './CodeDropdown.svelte';
import RepositoryBrowser from './RepositoryBrowser.svelte';
import RepositoryPulls from './RepositoryPulls.svelte';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
const revision = $derived(page.url.searchParams.get('revision') ?? undefined);
const selectedBranch = $derived(page.url.searchParams.get('branch'));
const showingPulls = $derived(page.url.searchParams.get('view') === 'pulls');
let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let latestCommit = $state<HistoryEntry | null>(null);
let historyTotal = $state<number | null>(null);
let readme = $state<ReadmeResponse | null>(null);
let fileSelected = $state(false);
let contentWarning = $state<string | null>(null);
let permissions = $state<RepositoryPermissions | null>(null);
let branches = $state<Awaited<ReturnType<typeof fetchRepositoryBranches>>['branches']>([]);
let star = $state<Awaited<ReturnType<typeof fetchRepositoryStar>> | null>(null);
let starPending = $state(false);
let starError = $state(false);
let branchMenuOpen = $state(false);
let branchMenu = $state<HTMLDetailsElement>();

const repositoryHref = $derived(`/${encodeURIComponent(repository?.owner ?? username ?? '')}/${encodeURIComponent(repository?.slug ?? reponame ?? '')}`);
const commitsHref = $derived(`${repositoryHref}/commits`);

const issuesEnabled = $derived(permissions?.issues_enabled ?? repository?.issues_enabled ?? true);
const canAdmin = $derived(permissions?.can_admin === true);
const isArchived = $derived(repository?.archived === true || permissions?.archived === true);
const formatCount = new Intl.NumberFormat();
const formatDate = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
const createdDate = $derived(repository && !Number.isNaN(Date.parse(repository.created_at)) ? formatDate.format(new Date(repository.created_at)) : null);
const branchLabel = $derived(
  branches.find((branch) => revision && branch.revision === revision && (!selectedBranch || branch.id === selectedBranch))?.name
    ?? (revision ? revision.slice(0, 8) : branches.find((branch) => branch.current || branch.revision === latestCommit?.revision)?.name ?? 'Current revision'),
);

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame) return;
  const signedIn = authState.isAuthenticated;
  let current = true;
  loading = true;
  error = null;
  repository = null;
  permissions = null;
  branches = [];
  star = null;
  starError = false;
  starPending = false;
  fetchRepositoryByOwnerAndSlug(username, reponame)
    .then(async (data) => {
      if (!current) return;
      if (signedIn) {
        recordViewedWork('repository', data.id);
        void fetchRepositoryPermissions(data.id).then((result) => {
          if (current) permissions = result;
        }).catch(() => { /* Code remains readable if permissions fail to load. */ });
      }
      void fetchRepositoryStar(data.id).then((result) => {
        if (current) star = result;
      }).catch(() => { /* Do not present unknown star counts. */ });
      if (data.provisioning_state === 'active') {
        void fetchRepositoryBranches(data.id).then((result) => {
          if (current) branches = result.branches;
        }).catch(() => { /* Revision and content browsing remain available. */ });
      }
      repository = data;
    })
    .catch((cause: unknown) => {
      if (current) error = cause instanceof Error ? cause.message : 'Failed to load repository';
    })
    .finally(() => {
      if (current) loading = false;
    });
  return () => { current = false; };
});

$effect(() => {
  if (repository?.provisioning_state !== 'active' || showingPulls) return;
  const repoId = repository.id;
  const ref = revision;
  let current = true;
  contentWarning = null;
  latestCommit = null;
  historyTotal = null;
  readme = null;
  fileSelected = false;
  const historyRequest = ref ? fetchHistory(repoId, 1, ref) : fetchHistory(repoId, 1);
  const readmeRequest = ref ? fetchReadme(repoId, ref) : fetchReadme(repoId);
  void Promise.allSettled([historyRequest, readmeRequest]).then(([historyResult, readmeResult]) => {
    if (!current) return;
    const warnings: string[] = [];
    if (historyResult.status === 'fulfilled') {
      latestCommit = historyResult.value.entries[0] ?? null;
      historyTotal = historyResult.value.total ?? historyResult.value.entries.length;
    } else {
      warnings.push('Repository history could not be loaded.');
    }
    if (readmeResult.status === 'fulfilled') readme = readmeResult.value;
    else if (!isExpectedReadmeAbsence(readmeResult.reason)) warnings.push('README could not be loaded.');
    contentWarning = warnings.length > 0 ? warnings.join(' ') : null;
  });
  return () => { current = false; };
});

const isExpectedReadmeAbsence = (cause: unknown): boolean =>
  cause instanceof Error && /\b404\b|not found/i.test(cause.message);

function dismissBranchMenu(event: PointerEvent): void {
  if (branchMenuOpen && event.target instanceof Node && !branchMenu?.contains(event.target))
    branchMenuOpen = false;
}

function dismissBranchMenuByKey(event: KeyboardEvent): void {
  if (event.key !== 'Escape' || !branchMenuOpen) return;
  branchMenuOpen = false;
  branchMenu?.querySelector('summary')?.focus();
}

function branchHref(branch: { id: string; revision: string }): string {
  return `${repositoryHref}?${new URLSearchParams({ branch: branch.id, revision: branch.revision })}`;
}

function readmeHref(path: string): string {
  const params = new URLSearchParams({ file: path });
  if (revision) params.set('revision', revision);
  if (selectedBranch) params.set('branch', selectedBranch);
  return `${repositoryHref}?${params}`;
}

async function toggleStar(): Promise<void> {
  if (!repository || !star || starPending) return;
  const repoId = repository.id;
  const enabled = !star.starred;
  starPending = true;
  starError = false;
  try {
    await setWorkStar(repoId, enabled);
    const refreshed = await fetchRepositoryStar(repoId).catch(() => ({
      starred: enabled, count: Math.max(0, (star?.count ?? 0) + (enabled ? 1 : -1)),
    }));
    if (repository?.id === repoId) star = refreshed;
  } catch {
    if (repository?.id === repoId) starError = true;
  } finally {
    if (repository?.id === repoId) starPending = false;
  }
}
</script>

<svelte:window onpointerdown={dismissBranchMenu} onkeydown={dismissBranchMenuByKey} />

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
  <div class="repo-workbench">
    <aside class="repo-navigation" aria-label="Project">
      <RepositoryNav owner={repository.owner} repo={repository.slug} active={showingPulls ? 'pulls' : 'code'} {issuesEnabled} pullsEnabled={repository.pulls_enabled} {canAdmin} variant="sidebar" />
    </aside>

    <section class="repo-workspace" aria-labelledby="repo-title">
      <nav class="breadcrumbs" aria-label="Breadcrumb">
        <a href={`/explore?owner=${encodeURIComponent(repository.owner)}`}>{repository.owner}</a>
        <span aria-hidden="true">/</span>
        <a href={repositoryHref} aria-current="page">{repository.slug}</a>
      </nav>
      <header class="repo-header">
        <div class="project-title">
          <div class="project-avatar" aria-hidden="true">{repository.slug.slice(0, 2).toUpperCase()}</div>
          <div class="project-title-text">
            <h1 id="repo-title">{repository.slug}</h1>
            <span class="visibility">{repository.visibility}</span>
          </div>
        </div>
        {#if star && authState.isAuthenticated}
          <div class="star-area">
            <button class="star-button" type="button" aria-label={star.starred ? 'Unstar repository' : 'Star repository'} aria-pressed={star.starred} disabled={starPending} onclick={toggleStar}>
              <Icon name="star" /> {star.starred ? 'Starred' : 'Star'}
              <span class="star-count">{formatCount.format(star.count)}</span>
            </button>
            {#if starError}<span class="star-error" role="alert">Could not update star.</span>{/if}
          </div>
        {/if}
      </header>

      {#if isArchived}
        <p class="repo-notice"><strong>This repository is archived.</strong> It remains readable, but new changes are rejected until an administrator unarchives it.</p>
      {/if}

      <div class="repo-layout">
        <div class="repo-main">
          {#if contentWarning}
            <div class="repo-notice" role="alert">{contentWarning}</div>
          {/if}

          {#if showingPulls}
            {#if repository.pulls_enabled}
              {#key repository.id}<RepositoryPulls repoId={repository.id} />{/key}
            {:else}
              <section class="repo-availability"><h2>Pull requests</h2><p>Pull requests are disabled for this repository.</p></section>
            {/if}
          {:else if repository.provisioning_state === 'active'}
            {#key `${repository.id}:${revision ?? ''}`}
              <RepositoryBrowser
                repoId={repository.id}
                repoSlug={repository.slug}
                commitsHref={commitsHref}
                {latestCommit}
                {revision}
                branch={selectedBranch}
                locationHref={`${page.url.pathname}${page.url.search}`}
                onFileSelection={(selected) => fileSelected = selected}
              >
                {#snippet reference()}
                  {#if branches.length > 0 || revision}
                    <details class="branch-picker" bind:this={branchMenu} bind:open={branchMenuOpen}>
                      <summary class="revision-control"><Icon name="branch" /> {branchLabel} <Icon name="chevron-down" /></summary>
                      <div class="branch-menu overlay-glass">
                        <a href={repositoryHref} aria-current={!revision ? 'true' : undefined} onclick={() => { branchMenuOpen = false; }}>Current revision</a>
                        {#each branches as branch (branch.id)}
                          <a href={branchHref(branch)} aria-current={selectedBranch === branch.id ? 'true' : undefined} onclick={() => { branchMenuOpen = false; }}>
                            <strong>{branch.name}</strong><small>{branch.category || branch.revision.slice(0, 8)}</small>
                          </a>
                        {/each}
                        <a class="all-branches" href={`${repositoryHref}/branches`}>View all branches</a>
                      </div>
                    </details>
                  {:else}
                    <span class="current-reference"><Icon name="branch" /> Current revision</span>
                  {/if}
                {/snippet}
                {#snippet actions()}
                  <CodeDropdown loreRemoteUrl={repository?.lore_remote_url ?? null} />
                {/snippet}
              </RepositoryBrowser>
            {/key}

            {#if readme && !fileSelected}
              <section class="readme" aria-labelledby="readme-heading">
                <header>
                  <h2 id="readme-heading"><Icon name="file-text" /> {readme.path.split('/').at(-1) ?? readme.path}</h2>
                  <a href={readmeHref(readme.path)} aria-label={`Open ${readme.path}`}>Open file</a>
                </header>
                <div class="readme__content"><MarkdownView source={readme.content} /></div>
              </section>
            {/if}
          {:else}
            <section class="repo-availability" role="status">
              <h2>{repository.provisioning_state === 'failed' ? 'Repository unavailable' : 'Repository pending'}</h2>
              <p>{repository.provisioning_state === 'failed' ? 'Lore content is unavailable because repository provisioning failed.' : 'Lore content will be available after repository setup is active.'}</p>
            </section>
          {/if}
        </div>

        <aside class="project-info" aria-labelledby="project-info-title">
          <section>
            <h2 id="project-info-title">Project information</h2>
            {#if repository.description}<p>{repository.description}</p>{/if}
          </section>
          {#if historyTotal !== null || branches.length > 0 || (readme && !fileSelected)}
            <section class="project-links" aria-label="Project resources">
              {#if historyTotal !== null}
                <a href={commitsHref}><Icon name="commit" /><span><strong>{formatCount.format(historyTotal)}</strong> {historyTotal === 1 ? 'Commit' : 'Commits'}</span></a>
              {/if}
              {#if branches.length > 0}
                <a href={`${repositoryHref}/branches`}><Icon name="branch" /><span><strong>{formatCount.format(branches.length)}</strong> {branches.length === 1 ? 'Branch' : 'Branches'}</span></a>
              {/if}
              {#if readme && !fileSelected}
                <a href="#readme-heading"><Icon name="file-text" /><span>README</span></a>
              {/if}
            </section>
          {/if}
          {#if createdDate}
            <section><h3>Created on</h3><time datetime={repository.created_at}>{createdDate}</time></section>
          {/if}
        </aside>
      </div>
    </section>
  </div>
{/if}

<style>
  .repo-workbench { --repo-border: var(--color-line-1); display: grid; grid-template-columns: clamp(160px, 10vw, 218px) minmax(0, 1fr); gap: var(--space-3); min-height: 82vh; padding: var(--space-3); }
  .repo-navigation { align-self: start; position: sticky; top: var(--space-4); padding: var(--space-2) 0; min-width: 0; }
  .repo-workspace { min-width: 0; border: 1px solid var(--repo-border); border-radius: var(--radius-panel); background: var(--color-surface-1); padding: var(--space-3); }
  .breadcrumbs { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; min-width: 0; font: var(--type-caption) var(--font-ui); color: var(--color-ink-3); overflow-wrap: anywhere; }
  .breadcrumbs a:not([aria-current]) { color: var(--color-ink-2); }
  .breadcrumbs a[aria-current] { color: var(--color-ink-1); }
  .repo-header, .project-title, .project-title-text { display: flex; align-items: center; gap: var(--space-3); min-width: 0; }
  .repo-header { justify-content: space-between; flex-wrap: wrap; margin: var(--space-3) 0; }
  .project-title-text { flex-wrap: wrap; gap: var(--space-2); }
  .project-avatar { display: grid; place-items: center; flex: none; width: 46px; height: 46px; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-signal-1); background: var(--color-surface-selected); font: 750 var(--type-subheading) var(--font-ui); }
  .repo-header h1 { margin: 0; color: var(--color-ink-1); font: 700 var(--type-title) var(--font-ui); overflow-wrap: anywhere; }
  .visibility { padding: 1px var(--space-2); border: 1px solid var(--repo-border); border-radius: var(--radius-pill); color: var(--color-ink-3); font: 600 var(--type-caption) var(--font-ui); text-transform: capitalize; }
  .repo-layout { display: grid; grid-template-columns: minmax(0, 1fr) clamp(180px, 13vw, 250px); gap: var(--space-5); }
  .repo-main { min-width: 0; }
  .project-info { position: sticky; top: var(--space-5); align-self: start; min-width: 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .project-info section { padding: var(--space-3) 0; border-bottom: 1px solid var(--repo-border); }
  .project-info section:first-child { padding-top: var(--space-2); }
  .project-info section:last-child { border-bottom: 0; }
  .project-info h2, .project-info h3 { margin: 0 0 var(--space-1); color: var(--color-ink-1); font: 650 var(--type-meta) var(--font-ui); }
  .project-info p { margin: 0; overflow-wrap: anywhere; }
  .project-links { display: grid; gap: var(--space-3); }
  .project-links > a { display: flex; align-items: center; gap: var(--space-2); text-decoration: none; }
  .project-links a:hover { text-decoration: underline; }
  .project-links strong { color: var(--color-ink-1); }
  .star-area { display: grid; gap: var(--space-1); }
  .star-button, .revision-control, .current-reference { display: inline-flex; gap: var(--space-2); align-items: center; min-height: 31px; padding: var(--space-1) var(--space-2); border: 1px solid var(--repo-border); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); }
  .star-button, .revision-control { cursor: pointer; }
  .star-button[aria-pressed='true'] :global(svg) { fill: currentColor; }
  .star-button[aria-pressed='true'], .star-button:hover, .revision-control:hover { color: var(--color-signal-1); }
  .star-count { padding-inline-start: var(--space-2); border-inline-start: 1px solid var(--repo-border); color: var(--color-ink-3); }
  .star-error { color: var(--color-status-error); font: var(--type-caption) var(--font-ui); }
  .branch-picker { position: relative; max-width: 100%; }
  .revision-control { list-style: none; overflow-wrap: anywhere; }
  .revision-control::-webkit-details-marker { display: none; }
  .branch-menu { position: absolute; z-index: 10; inset-block-start: calc(100% + var(--space-1)); inset-inline-start: 0; width: min(260px, 75vw); max-height: 16rem; overflow: auto; padding: var(--space-1); border: 1px solid var(--repo-border); border-radius: var(--radius-control); }
  .branch-menu a { display: flex; justify-content: space-between; gap: var(--space-2); padding: var(--space-2); border-radius: var(--radius-control); font: var(--type-meta) var(--font-ui); text-decoration: none; overflow-wrap: anywhere; }
  .branch-menu a:hover, .branch-menu a[aria-current] { background: var(--color-surface-selected); }
  .branch-menu .all-branches { border-top: 1px solid var(--repo-border); color: var(--color-signal-1); }
  .branch-menu small { color: var(--color-ink-3); }
  .readme, .repo-availability { margin-top: var(--space-4); border: 1px solid var(--repo-border); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .repo-availability { padding: var(--space-4); }
  .readme header { display: flex; gap: var(--space-2); align-items: center; justify-content: space-between; padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--repo-border); background: var(--color-surface-3); border-radius: var(--radius-panel) var(--radius-panel) 0 0; }
  .readme h2 { scroll-margin-top: var(--space-4); display: flex; gap: var(--space-2); align-items: center; margin: 0; font: 650 var(--type-meta) var(--font-ui); }
  .readme header a { flex: none; color: var(--color-signal-1); font: var(--type-caption) var(--font-ui); }
  .readme__content { padding: var(--space-5); overflow-wrap: anywhere; }
  .repo-notice { margin: 0 0 var(--space-3); padding: var(--space-3); border: 1px solid var(--color-status-attention); border-radius: var(--radius-control); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .repo-error, .repo-loading { margin: var(--space-8) auto; padding: var(--space-6); text-align: center; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repo-error h1 { color: var(--color-ink-1); }
  .repo-workbench :is(a, button, summary):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  @media (max-width: 1050px) {
    .repo-layout { gap: var(--space-3); grid-template-columns: minmax(0, 1fr) 165px; }
  }
  @media (max-width: 840px) {
    .repo-workbench { display: block; padding: var(--space-2); }
    .repo-navigation { position: static; }
    .repo-workspace { padding: var(--space-2); }
  }
  @media (max-width: 620px) {
    .repo-layout { display: block; }
    .project-info { position: static; margin-top: var(--space-4); padding: var(--space-3); border: 1px solid var(--repo-border); border-radius: var(--radius-control); }
    .repo-header h1 { font-size: 1.45rem; }
    .project-avatar { width: 36px; height: 36px; }
    .readme__content { padding: var(--space-3); }
  }
</style>
