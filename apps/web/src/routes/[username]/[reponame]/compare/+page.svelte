<script lang="ts">
import { goto } from '$app/navigation';
import { page } from '$app/state';
import {
  fetchCompare,
  fetchHistory,
  type CompareResponse,
  type HistoryEntry,
} from '$lib/api/lore';
import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import { authState, initialiseAuth } from '$lib/auth.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import DiffView from '$lib/components/DiffView.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import Icon from '$lib/components/Icon.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import RepositoryNav from '$lib/components/RepositoryNav.svelte';
import { repositorySectionFromPath } from '$lib/repositories/navigation';

initialiseAuth();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let loading = $state(true);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let error = $state<string | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let repository = $state<Repository | null>(null);
let repoId = $state<string | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let commits = $state<HistoryEntry[]>([]);
let base = $state('');
let head = $state('');
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let comparison = $state<CompareResponse | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let comparing = $state(false);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let compareError = $state<string | null>(null);

const shortRevision = (revision: string): string => revision.slice(0, 8);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const activeSection = $derived(repositorySectionFromPath(page.url.pathname));
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const issuesEnabled = $derived(repository?.issues_enabled ?? true);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const canAdmin = $derived(repository?.owner === authState.user?.username);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const commitLabel = (entry: HistoryEntry): string =>
  `${shortRevision(entry.revision)} · ${entry.summary}`;

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const swapSides = (): void => {
  const previousBase = base;
  base = head;
  head = previousBase;
};

$effect(() => {
  if (authState.status === 'anonymous')
    void goto('/sign-in', { replaceState: true });
});

$effect(() => {
  if (!authState.isAuthenticated || !username || !reponame) return;
  loading = true;
  error = null;
  commits = [];
  repoId = null;
  repository = null;
  base = '';
  head = '';
  comparison = null;
  compareError = null;

  fetchRepositoryByOwnerAndSlug(username, reponame)
    .then(async (data) => {
      repository = data;
      if (data.provisioning_state !== 'active') return;
      const history = await fetchHistory(data.id, 200);
      const revisions = new Set(history.entries.map((entry) => entry.revision));
      const requestedBase = page.url.searchParams.get('base') ?? '';
      const requestedHead = page.url.searchParams.get('head') ?? '';

      repoId = data.id;
      commits = history.entries;
      base = revisions.has(requestedBase)
        ? requestedBase
        : (history.entries[1]?.revision ?? history.entries[0]?.revision ?? '');
      head = revisions.has(requestedHead)
        ? requestedHead
        : (history.entries[0]?.revision ?? '');
    })
    .catch((cause: unknown) => {
      error =
        cause instanceof Error ? cause.message : 'Failed to load commits';
    })
    .finally(() => {
      loading = false;
    });
});

$effect(() => {
  if (!repoId || !base || !head) {
    comparison = null;
    return;
  }
  if (base === head) {
    comparison = null;
    compareError = null;
    return;
  }
  const requestedRepo = repoId;
  const requestedBase = base;
  const requestedHead = head;
  comparing = true;
  compareError = null;

  fetchCompare(requestedRepo, requestedBase, requestedHead)
    .then((result) => {
      if (repoId === requestedRepo && base === requestedBase && head === requestedHead)
        comparison = result;
    })
    .catch((cause: unknown) => {
      if (repoId === requestedRepo && base === requestedBase && head === requestedHead)
        compareError =
          cause instanceof Error ? cause.message : 'Failed to compare revisions';
    })
    .finally(() => {
      if (repoId === requestedRepo && base === requestedBase && head === requestedHead)
        comparing = false;
    });
});
</script>

<svelte:head>
  <title>Compare · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="compare-status" role="status">Loading comparison…</div>
{:else if error}
  <div class="compare-status compare-status--error" role="alert">
    <h1>Comparison unavailable</h1>
    <p>{error}</p>
    <a href="/{username}/{reponame}">Back to repository</a>
  </div>
{:else}
  <div class="compare-page">
    <RepositoryNav
      owner={repository?.owner ?? username ?? ''}
      repo={repository?.slug ?? reponame ?? ''}
      active={activeSection}
      issuesEnabled={issuesEnabled}
      canAdmin={canAdmin}
    />

    <header class="compare-header">
      <h1><Icon name="arrow-right" /> Compare</h1>
    </header>

    {#if commits.length < 2}
      <p class="compare-empty" role="status">
        At least two commits are needed before revisions can be compared.
      </p>
    {:else}
      <div class="compare-controls">
        <label class="compare-field">
          <span>Base</span>
          <select bind:value={base}>
            {#each commits as entry (entry.revision)}
              <option value={entry.revision}>{commitLabel(entry)}</option>
            {/each}
          </select>
        </label>
        <button class="compare-swap" type="button" onclick={swapSides} aria-label="Swap base and head">
          ⇄
        </button>
        <label class="compare-field">
          <span>Head</span>
          <select bind:value={head}>
            {#each commits as entry (entry.revision)}
              <option value={entry.revision}>{commitLabel(entry)}</option>
            {/each}
          </select>
        </label>
      </div>

      {#if base === head}
        <p class="compare-empty" role="status">Choose two different revisions to compare.</p>
      {:else if comparing}
        <p class="compare-empty" role="status">Building diff…</p>
      {:else if compareError}
        <p class="compare-empty compare-empty--error" role="alert">{compareError}</p>
      {:else if comparison}
        <div class="compare-summary">
          <span>
            <a href="/{username}/{reponame}/commits?revision={encodeURIComponent(comparison.base)}">{shortRevision(comparison.base)}</a>
            →
            <a href="/{username}/{reponame}/commits?revision={encodeURIComponent(comparison.head)}">{shortRevision(comparison.head)}</a>
          </span>
          <span>{comparison.files_changed} file{comparison.files_changed !== 1 ? 's' : ''} changed</span>
          <span class="compare-additions">+{comparison.additions}</span>
          <span class="compare-deletions">−{comparison.deletions}</span>
        </div>
        <DiffView files={comparison.files} />
      {/if}
    {/if}
  </div>
{/if}

<style>
  .compare-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .compare-status--error { align-content: center; gap: var(--space-3); text-align: center; }
  .compare-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .compare-status a { color: var(--color-signal-1); }
  .compare-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .compare-header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-top: var(--space-4); padding-bottom: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  .compare-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .compare-controls { display: flex; align-items: end; gap: var(--space-3); margin-top: var(--space-5); padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .compare-field { display: grid; flex: 1; gap: var(--space-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .compare-field select { width: 100%; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); }
  .compare-swap { border: 1px solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; font: var(--type-body) var(--font-ui); }
  .compare-swap:hover { background: var(--color-surface-3); }
  .compare-summary { display: flex; flex-wrap: wrap; gap: var(--space-3); margin-top: var(--space-5); padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .compare-summary a { color: var(--color-signal-1); font-family: var(--font-mono); text-decoration: none; }
  .compare-summary a:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .compare-additions { color: var(--color-status-info); margin-left: auto; font-family: var(--font-mono); }
  .compare-deletions { color: var(--color-status-error); font-family: var(--font-mono); }
  .compare-empty { margin-top: var(--space-5); padding: var(--space-8); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .compare-empty--error { color: var(--color-status-error); }
  .compare-status a:focus-visible, .compare-swap:focus-visible, .compare-field select:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  @media (max-width: 720px) { .compare-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } .compare-header { align-items: flex-start; flex-direction: column; } .compare-controls { align-items: stretch; flex-direction: column; } .compare-swap { align-self: flex-start; } }
</style>
