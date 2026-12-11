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
let repoId =…2125 tokens truncated…aseRevision || !headRevision}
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
  .compare-header { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-top: var(--space-4); padding-bottom: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  .compare-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .compare-modes { display: flex; gap: var(--space-4); margin-top: var(--space-4); }
  .compare-modes a, .compare-hint { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .compare-modes a[aria-current] { color: var(--color-signal-1); font-weight: 650; }
  .compare-hint { margin: var(--space-3) 0 0; }
  .compare-primary { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 36px; padding: 0 var(--space-3); border-radius: var(--radius-control); text-decoration: none; color: var(--color-surface-1); background: var(--color-signal-1); font: 650 var(--type-caption) var(--font-ui); }
  .compare-primary:hover { background: var(--color-signal-2); }
  .compare-controls { display: flex; align-items: end; gap: var(--space-3); margin-top: var(--space-5); padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .compare-field { display: grid; flex: 1; min-width: 0; gap: var(--space-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .compare-field select { width: 100%; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); }
  .compare-swap { border: 1px solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; font: var(--type-body) var(--font-ui); }
  .compare-swap:hover { background: var(--color-surface-3); }
  .compare-summary { display: flex; flex-wrap: wrap; gap: var(--space-3); margin-top: var(--space-5); padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .compare-summary a { color: var(--color-signal-1); font-family: var(--font-mono); text-decoration: none; }
  .compare-summary a:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .compare-additions { color: var(--color-diff-add); margin-left: auto; font-family: var(--font-mono); }
  .compare-deletions { color: var(--color-status-error); font-family: var(--font-mono); }
  .compare-empty { margin-top: var(--space-5); padding: var(--space-8); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .compare-empty--error { color: var(--color-status-error); }
  .compare-primary:focus-visible, .compare-modes a:focus-visible, .compare-status a:focus-visible, .compare-swap:focus-visible, .compare-field select:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  @media (max-width: 720px) { .compare-header { align-items: flex-start; flex-direction: column; } .compare-controls { align-items: stretch; flex-direction: column; } .compare-swap { align-self: flex-start; } }
</style>
