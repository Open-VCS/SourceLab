<script lang="ts">
  import { onDestroy, type Snippet } from 'svelte';
  import { fetchCompare, type CompareResponse } from '$lib/api/lore';
  import { fetchPullComparisonVersions, type PullComparisonVersion } from '$lib/api/pull-comparison-versions';
  import DiffView from '$lib/components/DiffView.svelte';

  let { pullId, repoId, base, head, children }: {
    pullId: string; repoId: string; base: string; head: string; children: Snippet;
  } = $props();

  const labels = {
    opened: 'Pull request opened',
    baseline: 'Existing comparison captured',
    source_updated: 'Source refreshed',
    mirror_updated: 'Mirror resolution refreshed',
  } as const;

  let historyOpen = $state(false);
  let versions = $state<PullComparisonVersion[]>([]);
  let nextBefore = $state<number>();
  let loaded = $state(false);
  let listBusy = $state(false);
  let listError = $state('');
  let selected = $state<PullComparisonVersion>();
  let comparison = $state<CompareResponse>();
  let comparisonBusy = $state(false);
  let comparisonError = $state('');
  let listRequest = 0;
  let diffRequest = 0;

  const matchesCurrent = (version: PullComparisonVersion) =>
    version.base_revision === base && version.head_revision === head;
  const current = $derived(versions.find(matchesCurrent));
  const prior = $derived(versions.filter((version) => !matchesCurrent(version)));

  async function loadHistory(before?: number) {
    const request = ++listRequest;
    listBusy = true;
    listError = '';
    try {
      const response = await fetchPullComparisonVersions(pullId, before);
      if (request !== listRequest) return;
      versions = before ? [...versions, ...response.versions] : response.versions;
      nextBefore = response.next_before;
      loaded = true;
    } catch (error) {
      if (request === listRequest)
        listError = error instanceof Error ? error.message : 'Comparison history could not be loaded.';
    } finally {
      if (request === listRequest) listBusy = false;
    }
  }

  async function select(version?: PullComparisonVersion) {
    const request = ++diffRequest;
    selected = version;
    comparison = undefined;
    comparisonError = '';
    comparisonBusy = Boolean(version);
    if (!version) return;
    try {
      const result = await fetchCompare(repoId, version.base_revision, version.head_revision);
      if (request === diffRequest) comparison = result;
    } catch (error) {
      if (request === diffRequest)
        comparisonError = error instanceof Error ? error.message : 'This comparison could not be loaded.';
    } finally {
      if (request === diffRequest) comparisonBusy = false;
    }
  }

  onDestroy(() => { listRequest++; diffRequest++; });
</script>

<section class="history">
  <button type="button" class="secondary" aria-expanded={historyOpen} aria-controls={`pull-comparison-history-${pullId}`}
    onclick={() => { historyOpen = !historyOpen; if (historyOpen && !loaded && !listBusy) void loadHistory(); }}>
    Diff versions
  </button>
  <div class="history-options" id={`pull-comparison-history-${pullId}`} hidden={!historyOpen}>
    {#if listError}
      <p role="alert">{listError}</p>
      <button type="button" class="secondary" onclick={() => void loadHistory(loaded ? nextBefore : undefined)}>Retry history</button>
    {/if}
    {#if loaded}
      {#if prior.length}
        <label for={`pull-comparison-select-${pullId}`}>Compare revisions</label>
        <select id={`pull-comparison-select-${pullId}`} value={selected?.number ?? ''}
          onchange={(event) => void select(versions.find((version) => String(version.number) === event.currentTarget.value))}>
          <option value="">Current comparison{current ? ` · version ${current.number}` : ''}</option>
          {#each prior as version (version.number)}
            <option value={version.number}>Version {version.number} · {labels[version.reason]}</option>
          {/each}
        </select>
      {:else}
        <p>No earlier comparisons have been recorded.</p>
      {/if}
      {#if nextBefore}
        <button type="button" class="secondary" disabled={listBusy} onclick={() => void loadHistory(nextBefore)}>Load older versions</button>
      {/if}
    {/if}
    {#if listBusy}<p role="status">Loading diff versions…</p>{/if}
  </div>
</section>

{#if selected}
  <p class="historic" role="status">Showing comparison version {selected.number} (read-only).
    <button class="secondary" type="button" onclick={() => void select()}>Return to current comparison</button>
  </p>
  {#if comparisonBusy}<p role="status">Loading historical Lore changes…</p>
  {:else if comparisonError}
    <p role="alert">{comparisonError}</p>
    <button type="button" class="secondary" onclick={() => void select(selected)}>Retry comparison</button>
  {:else if comparison}
    <DiffView files={comparison.files} assetComparison={comparison} />
  {/if}
{/if}
<div hidden={Boolean(selected)}>{@render children()}</div>

<style>
  .history, .history-options { margin-block-end: var(--space-4); }
  .history-options:not([hidden]) { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-3); align-items: center; margin-block: var(--space-3); }
  .history-options p { flex-basis: 100%; margin: 0; }
  .historic { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .secondary, select { min-height: 40px; max-width: 100%; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2);
    border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: 600 var(--type-caption) var(--font-ui); }
  .secondary { cursor: pointer; }
  .secondary:disabled { cursor: default; opacity: .7; }
  .secondary:hover:not(:disabled) { border-color: var(--color-signal-1); }
</style>
