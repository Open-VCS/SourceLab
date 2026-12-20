<script lang="ts">
import { page } from '$app/state';
import { fetchHistory, type HistoryEntry } from '$lib/api/lore';
import type { Repository } from '$lib/api/repos';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import RevisionStatuses from '$lib/components/RevisionStatuses.svelte';
import Icon from '$lib/components/Icon.svelte';

import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';
import { publicCodeBranch, supportsSharedPublicCode } from '$lib/repositories/public-code';

initialiseAuth();
const workspace = useRepositoryWorkspace();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
const historyHref = $derived(`/${encodeURIComponent(username ?? '')}/${encodeURIComponent(reponame ?? '')}/commits`);
const detailHref = (revision: string) => {
  const branch = publicCodeBranch(repository, explicitRevision, selectedBranch);
  const query = branch && branch !== 'default' ? `?${new URLSearchParams({ branch })}` : '';
  return `${historyHref}/${encodeURIComponent(revision.toLowerCase())}${query}`;
};
const isExact = (revision: string) => /^[a-f0-9]{64}$/i.test(revision);
const selectedRevision = $derived(
  page.url.searchParams.get('revision') ?? '',
);
const selectedBranch = $derived(page.url.searchParams.get('branch'));
const explicitRevision = $derived(page.url.searchParams.get('revision'));
let retry = $state(0);
let loading = $state(true);
let error = $state<string | null>(null);
let repository = $state<Repository | null>(null);
let commits = $state<HistoryEntry[]>([]);
let total = $state(0);

const isSelected = (revision: string): boolean =>
  selectedRevision !== '' &&
  (revision === selectedRevision || revision.startsWith(selectedRevision));

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame) return;
  void retry;
  let stale = false;
  const selected = /^[a-f\d]{64}$/i.test(selectedRevision) ? selectedRevision : undefined;
  const branch = selectedBranch;
  const revisionParam = explicitRevision;
  loading = true;
  error = null;
  commits = [];
  total = 0;

  workspace.repository(username, reponame)
    .then(async (data) => {
      if (stale) return;
      repository = data;
      if (data.provisioning_state !== 'active') return;
      const sharedBranch = publicCodeBranch(data, revisionParam, branch);
      if (supportsSharedPublicCode(data, revisionParam) && !sharedBranch) throw new Error('This branch is unavailable.');
      const history = sharedBranch ? await fetchHistory(data.id, 200, selected, sharedBranch)
        : selected ? await fetchHistory(data.id, 200, selected) : await fetchHistory(data.id, 200);
      if (stale) return;
      commits = history.entries;
      total = history.total ?? history.entries.length;
    })
    .catch((cause: unknown) => {
      if (stale) return;
      error =
        cause instanceof Error ? cause.message : 'Failed to load commits';
    })
    .finally(() => {
      if (!stale) loading = false;
    });
  return () => { stale = true; };
});
</script>

<svelte:head>
  <title>Commits · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="commits-status" role="status">Loading commits…</div>
{:else if error}
  <div class="commits-status commits-status--error" role="alert">
    <h1>Commits unavailable</h1>
    <p>{error}</p>
    {#if publicCodeBranch(repository, explicitRevision, selectedBranch)}<button class="button button--secondary" type="button" onclick={() => retry++}>Retry</button>{/if}
    <a href="/{username}/{reponame}">Back to repository</a>
  </div>
{:else}
  <div>
    <header class="commits-header">
      <h1><Icon name="check" /> Commits</h1>
    </header>

    {#if repository?.provisioning_state !== 'active'}
      <p class="commits-empty" role="status">
        Repository content is unavailable until provisioning is active.
      </p>
    {:else if commits.length === 0}
      <p class="commits-empty">No commits yet.</p>
    {:else}
      <div class="commits-summary">
        <span>{total} commit{total !== 1 ? 's' : ''}</span>
        {#if commits.length < total}
          <span>Showing the latest {commits.length} cached revisions.</span>
        {/if}
      </div>
      {#if selectedRevision.length === 64 && commits.some(({ revision }) => revision.toLowerCase() === selectedRevision.toLowerCase())}
        <RevisionStatuses repoId={repository.id} revision={selectedRevision} />
      {/if}
      <ol class="commit-list">
        {#each commits as commit}
          <li class="commit-row" class:commit-row--selected={isSelected(commit.revision)}>
            <a
              class="commit-revision"
              href={isExact(commit.revision) ? detailHref(commit.revision) : `?revision=${encodeURIComponent(commit.revision)}`}
              aria-current={isSelected(commit.revision) ? 'true' : undefined}
            >{commit.revision.slice(0, 8)}</a>
            {#if isExact(commit.revision)}
              <a class="commit-summary" href={detailHref(commit.revision)}>{commit.summary}</a>
            {:else}
              <span class="commit-summary">{commit.summary}</span>
            {/if}
          </li>
        {/each}
      </ol>
    {/if}
  </div>
{/if}

<style>
  .commits-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .commits-status--error { align-content: center; gap: var(--space-3); text-align: center; }
  .commits-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .commits-status a { color: var(--color-signal-1); }
  .commits-header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-top: var(--space-4); padding-bottom: var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  .commits-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .commits-summary { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-2); margin-top: var(--space-5); padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-line-1); border-bottom: 0; border-radius: var(--radius-panel) var(--radius-panel) 0 0; color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .commit-list { margin: 0; padding: 0; overflow: hidden; border: var(--border-width) solid var(--color-line-1); border-radius: 0 0 var(--radius-panel) var(--radius-panel); background: var(--color-surface-2); list-style: none; }
  .commit-row { display: grid; grid-template-columns: 96px minmax(0, 1fr); gap: var(--space-4); padding: var(--space-3) var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  .commit-row:last-child { border-bottom: 0; }
  .commit-row--selected { background: var(--color-surface-selected); }
  .commit-revision { color: var(--color-signal-1); font: var(--type-caption) var(--font-mono); text-decoration: none; }
  .commit-revision:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .commit-summary { text-decoration: none; overflow-wrap: anywhere; color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  a.commit-summary:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .commits-empty { margin-top: var(--space-5); padding: var(--space-8); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  @media (max-width: 640px) { .commits-header { align-items: flex-start; flex-direction: column; } .commit-row { grid-template-columns: 1fr; gap: var(--space-1); } }
</style>
