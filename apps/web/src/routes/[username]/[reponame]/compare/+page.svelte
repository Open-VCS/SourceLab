<script lang="ts">
import { page } from '$app/state';
import {
  type CompareResponse,
  fetchBranchCatalog,
  fetchCompare,
  fetchHistory,
  type HistoryEntry,
  type RepositoryBranch,
} from '$lib/api/lore';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import DiffView from '$lib/components/DiffView.svelte';
import Icon from '$lib/components/Icon.svelte';

import { recordViewedWork } from '$lib/dashboard/record-work-visit';

import { branchName, newBranchPullHref } from '$lib/repositories/branches';
import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

initialiseAuth();
const workspace = useRepositoryWorkspace();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
const repoHref = $derived(`/${encodeURIComponent(username ?? '')}/${encodeURIComponent(reponame ?? '')}`);

let mode = $state<'branches' | 'revisions'>('revisions');
let branches = $state<RepositoryBranch[]>([]);
let canCreatePull = $state(false);
let loading = $state(true);
let error = $state<string | null>(null);
let repoId = $state<string | null>(null);
let commits = $state<HistoryEntry[]>([]);
let base = $state('');
let head = $state('');
let comparison = $state<CompareResponse | null>(null);
let comparing = $state(false);
let compareError = $state<string | null>(null);

// Keep branch IDs as the selection, even when two branches share a revision.
const baseRevision = $derived(mode === 'branches' ? branches.find((branch) => branch.id === base)?.revision ?? '' : base);
const headRevision = $derived(mode === 'branches' ? branches.find((branch) => branch.id === head)?.revision ?? '' : head);
const pullHref = $derived(mode === 'branches' && canCreatePull && baseRevision && headRevision && baseRevision !== headRevision
  ? newBranchPullHref(repoHref, head, base) : '');


const shortRevision = (revision: string): string => revision.slice(0, 8);

const commitLabel = (entry: HistoryEntry): string =>
  `${shortRevision(entry.revision)} · ${entry.summary}`;

const swapSides = (): void => {
  const previousBase = base;
  base = head;
  head = previousBase;
};

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame) return;
  loading = true;
  error = null;
  mode = 'revisions';
  commits = [];
  branches = [];
  canCreatePull = false;
  repoId = null;
  base = '';
  head = '';
  comparison = null;
  compareError = null;
  comparing = false;

  let current = true;
  const requestedBase = page.url.searchParams.get('base') ?? '';
  const requestedHead = page.url.searchParams.get('head') ?? '';
  const pin = page.url.searchParams.get('pinned') === '1';
  const requestedMode = page.url.searchParams.get('mode');
  const explicitBranches = requestedMode === 'branches';
  const tryBranches = explicitBranches || (!requestedMode && !pin && !requestedBase && !requestedHead);
  const signedIn = authState.isAuthenticated;
  const requestedOwner = username;
  const requestedSlug = reponame;
  workspace.repository(username, reponame)
    .then(async (data) => {
      if (!current) return;
      if (username === requestedOwner && reponame === requestedSlug)
        recordViewedWork('repository', data.id);
      if (data.provisioning_state !== 'active') return;
      if (tryBranches) {
        const catalog = await fetchBranchCatalog(data.id).catch((cause: unknown) => {
          if (explicitBranches) throw cause;
          return null;
        });
        if (!current) return;
        if (catalog && (explicitBranches || catalog.branches.length >= 2)) {
          branches = catalog.branches;
          const target = requestedBase
            ? branches.find((branch) => branch.id === requestedBase)
            : branches.find((branch) => branch.id === catalog.default_id) ?? branches[0];
          const source = requestedHead
            ? branches.find((branch) => branch.id === requestedHead)
            : branches.find((branch) => branch.id !== target?.id && branch.revision !== target?.revision);
          mode = 'branches';
          repoId = data.id;
          base = target?.id ?? '';
          head = source?.id ?? '';
          if (signedIn && data.pulls_enabled && !data.archived) {
            void workspace.permissions(data.id).then((permissions) => {
              if (current) canCreatePull = permissions.can_write && permissions.pulls_enabled && !permissions.archived;
            }).catch(() => { /* The read-only comparison remains usable. */ });
          }
          return;
        }
      }
      mode = 'revisions';
      const history = await fetchHistory(data.id, 200);
      if (!current) return;
      const entries = new Map(history.entries.map((entry) => [entry.revision, entry]));
      if (pin) {
        for (const revision of new Set([requestedBase, requestedHead])) {
          if (!/^[a-f0-9]{64}$/i.test(revision)) throw new Error('A selected branch revision is invalid.');
          if (!entries.has(revision)) {
            const selected = await fetchHistory(data.id, 1, revision);
            const entry = selected.entries.find((item) => item.revision === revision);
            if (!entry) throw new Error('A selected branch revision is unavailable.');
            entries.set(revision, entry);
          }
        }
      }
      if (!current) return;
      repoId = data.id;
      commits = [...entries.values()];
      base = entries.has(requestedBase)
        ? requestedBase
        : (history.entries[1]?.revision ?? history.entries[0]?.revision ?? '');
      head = entries.has(requestedHead)
        ? requestedHead
        : (history.entries[0]?.revision ?? '');
    })
    .catch((cause: unknown) => {
      if (current) error = cause instanceof Error ? cause.message : 'Failed to load commits';
    })
    .finally(() => {
      if (current) loading = false;
    });
  return () => { current = false; };
});

$effect(() => {
  comparison = null;
  compareError = null;
  if (!repoId || !baseRevision || !headRevision || baseRevision === headRevision) {
    comparing = false;
    return;
  }
  const requestedRepo = repoId;
  const requestedBase = baseRevision;
  const requestedHead = headRevision;
  let current = true;
  comparing = true;
  compareError = null;

  fetchCompare(requestedRepo, requestedBase, requestedHead)
    .then((result) => {
      if (current)
        comparison = result;
    })
    .catch((cause: unknown) => {
      if (current)
        compareError =
          cause instanceof Error ? cause.message : 'Failed to compare revisions';
    })
    .finally(() => {
      if (current)
        comparing = false;
    });
  return () => { current = false; };
});
</script>

<svelte:head>
  <title>Compare · {username}/{reponame} — SourceLab</title>
</svelte:head>

{#snippet comparisonOptions()}
  {#if mode === 'branches'}
    {#each branches as branch (branch.id)}
      <option value={branch.id}>{branchName(branch)}</option>
    {/each}
  {:else}
    {#each commits as entry (entry.revision)}
      <option value={entry.revision}>{commitLabel(entry)}</option>
    {/each}
  {/if}
{/snippet}

{#if authState.status === 'loading' || loading}
  <div class="compare-status" role="status">Loading comparison…</div>
{:else if error}
  <div class="compare-status compare-status--error" role="alert">
    <h1>Comparison unavailable</h1>
    <p>{error}</p>
    <a href={repoHref}>Back to repository</a>
    <a href={`${repoHref}/compare?mode=revisions`}>Compare revisions</a>
  </div>
{:else}
  <div>
    <header class="compare-header">
      <h1><Icon name="arrow-right" /> Compare</h1>
      {#if pullHref}<a class="compare-primary" href={pullHref}><Icon name="plus" /> New pull request</a>{/if}
    </header>

    <nav class="compare-modes" aria-label="Comparison type">
      <a href={`${repoHref}/compare?mode=branches`} aria-current={mode === 'branches' ? 'page' : undefined}>Branches</a>
      <a href={`${repoHref}/compare?mode=revisions`} aria-current={mode === 'revisions' ? 'page' : undefined}>Revisions</a>
    </nav>
    {#if mode === 'revisions' && authState.isAuthenticated}
      <p class="compare-hint">Pull requests are opened between branches. Choose Branches to compare live branch tips and open a pull request.</p>
    {/if}

    {#if (mode === 'branches' ? branches.length : commits.length) < 2}
      <p class="compare-empty" role="status">
        {mode === 'branches' ? 'At least two branches are needed before branches can be compared.' : 'At least two commits are needed before revisions can be compared.'}
      </p>
    {:else}
      <div class="compare-controls">
        <label class="compare-field">
          <span>{mode === 'branches' ? 'Base (target branch)' : 'Base'}</span>
          <select bind:value={base}>
            <option value="">Choose base</option>
            {@render comparisonOptions()}
          </select>
        </label>
        <button class="compare-swap" type="button" onclick={swapSides} aria-label="Swap base and head">
          ⇄
        </button>
        <label class="compare-field">
          <span>{mode === 'branches' ? 'Head (source branch)' : 'Head'}</span>
          <select bind:value={head}>
            <option value="">Choose head</option>
            {@render comparisonOptions()}
          </select>
        </label>
      </div>

      {#if !baseRevision || !headRevision}
        <p class="compare-empty" role="status">Choose a base and head to compare.</p>
      {:else if baseRevision === headRevision}
        <p class="compare-empty" role="status">{mode === 'branches' && base !== head ? 'These branches point to the same revision.' : `Choose two different ${mode} to compare.`}</p>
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
        <DiffView files={comparison.files} assetComparison={comparison} />
      {/if}
    {/if}
  </div>
{/if}

<style>
  .compare-status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .compare-status--error { align-content: center; gap: var(--space-3); text-align: center; }
  .compare-status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .compare-status a { color: var(--color-signal-1); }
  .compare-header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-top: var(--space-4); padding-bottom: var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  .compare-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .compare-modes { display: flex; gap: var(--space-4); margin-top: var(--space-4); }
  .compare-modes a, .compare-hint { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .compare-modes a[aria-current] { color: var(--color-signal-1); font-weight: 650; }
  .compare-hint { margin: var(--space-3) 0 0; }
  .compare-primary { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 36px; padding: 0 var(--space-3); border-radius: var(--radius-control); text-decoration: none; color: var(--color-surface-1); background: var(--color-signal-1); font: 650 var(--type-caption) var(--font-ui); }
  .compare-primary:hover { background: var(--color-signal-2); }
  .compare-controls { display: flex; align-items: end; gap: var(--space-3); margin-top: var(--space-5); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .compare-field { display: grid; flex: 1; min-width: 0; gap: var(--space-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .compare-field select { width: 100%; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); }
  .compare-swap { border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; font: var(--type-body) var(--font-ui); }
  .compare-swap:hover { background: var(--color-surface-3); }
  .compare-summary { display: flex; flex-wrap: wrap; gap: var(--space-3); margin-top: var(--space-5); padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .compare-summary a { color: var(--color-signal-1); font-family: var(--font-mono); text-decoration: none; }
  .compare-summary a:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .compare-additions { color: var(--color-diff-add); margin-left: auto; font-family: var(--font-mono); }
  .compare-deletions { color: var(--color-status-error); font-family: var(--font-mono); }
  .compare-empty { margin-top: var(--space-5); padding: var(--space-8); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .compare-empty--error { color: var(--color-status-error); }
  .compare-primary:focus-visible, .compare-modes a:focus-visible, .compare-status a:focus-visible, .compare-swap:focus-visible, .compare-field select:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  @media (max-width: 720px) { .compare-header { align-items: flex-start; flex-direction: column; } .compare-controls { align-items: stretch; flex-direction: column; } .compare-swap { align-self: flex-start; } }
</style>
