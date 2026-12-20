<script lang="ts">
  import { fetchPullConflictReport, type PullConflictReport } from '$lib/api/pull-conflicts';
  import { pullNativeCheckKey, type WorkPullDetail } from '$lib/api/work';

  import { instanceInfo } from '$lib/instance-info.svelte';
  import PullConflictResolver from './PullConflictResolver.svelte';

  let { pull, refresh, result = $bindable(), settledKey = $bindable() }: {
    pull: WorkPullDetail;
    refresh: () => Promise<void>;
    result?: PullConflictReport;
    settledKey?: string;
  } = $props();
  let notice = $state('');
  let refreshFailed = $state(false);

  async function reloadResolvedPull() {
    try {
      await refresh();
      refreshFailed = false;
      notice = 'Resolution saved to the source branch. The pull request is still open.';
    } catch {
      refreshFailed = true;
      notice = 'Resolution saved, but the updated pull request could not be loaded.';
    }
  }

  let checking = $state(false);
  let failed = $state(false);
  let attempt = $state(0);

  const fullPin = (pin?: string) => /^[a-f0-9]{64}$/i.test(pin ?? '');
  const repo = $derived(pull.repository_id);
  const id = $derived(pull.id);
  const pullState = $derived(pull.state);
  const base = $derived(pull.base_revision);
  const head = $derived(pull.head_revision);
  const supported = $derived(fullPin(base) && fullPin(head));
  const nativeCheckKey = $derived(pullNativeCheckKey(pull));

  function recheck(): void {
    if (checking) return;
    checking = true;
    attempt++;
  }

  $effect(() => {
    void attempt;
    result = undefined;
    failed = false;
    checking = false;
    const key = nativeCheckKey;
    settledKey = undefined;
    if (pullState !== 'open' || !supported) { settledKey = key; return; }
    const expectation = { base, head };
    const controller = new AbortController();
    checking = true;
    void fetchPullConflictReport(repo, id, AbortSignal.any([controller.signal, AbortSignal.timeout(15_000)])).then((report) => {
      if (controller.signal.aborted) return;
      if ((report.state === 'clean' || report.state === 'conflicting') &&
        (report.base_revision !== expectation.base || report.head_revision !== expectation.head)) {
        result = { ...report, state: 'stale', count: 0, paths: [], ancestor_revision: undefined, graph_paths: undefined, detail: 'Refresh the reviewed revisions before checking conflicts again.' };
      } else result = report;
    }).catch(() => {
      if (!controller.signal.aborted) failed = true;
    }).finally(() => {
      if (!controller.signal.aborted) { checking = false; settledKey = key; }
    });
    return () => controller.abort();
  });
</script>

{#if pullState === 'open'}
  <section class="merge-conflicts" class:has-conflicts={result?.state === 'conflicting'} aria-label="Lore merge conflicts">
    <div class="top">
      <div role="status" aria-atomic="true">
        {#if checking}
          <strong>Checking for merge conflicts…</strong>
          <p>SourceLab is asking Lore to check the reviewed revisions without changing either branch.</p>
        {:else if result?.state === 'conflicting'}
          <strong>{result.count} conflicted {result.count === 1 ? 'file' : 'files'}</strong>
          <p>{result.detail}</p>
        {:else if result?.state === 'clean'}
          <strong>No file conflicts found</strong>
          <p>{result.detail}</p>
        {:else if result?.state === 'stale'}
          <strong>Conflict check is out of date</strong>
          <p>{result.detail}</p>
        {:else}
          <strong>Merge conflicts not checked</strong>
          <p>{result?.detail ?? (failed ? 'SourceLab could not read the native Lore conflict check.' : 'This pull request does not have verified native revisions.')}</p>
        {/if}
      </div>
      {#if supported}
        <button type="button" onclick={recheck} aria-disabled={checking || undefined}>Recheck conflicts</button>
      {/if}
    </div>
    {#if result?.state === 'conflicting' && result.paths.length}
      <ul aria-label="Conflicted files">
        {#each result.paths as path (path)}<li><code>{path}</code></li>{/each}
      </ul>
      {#if result.count > result.paths.length}<p>Showing {result.paths.length} of {result.count} conflicted files.</p>{/if}
    {/if}
    {#if instanceInfo.repositoryWritesEnabled && result?.state === 'conflicting' && result.can_resolve && !refreshFailed}
      {#key nativeCheckKey}
        <PullConflictResolver {pull} report={result} onSaved={reloadResolvedPull} />
      {/key}
    {/if}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if refreshFailed}<button type="button" onclick={reloadResolvedPull}>Reload pull request</button>{/if}
  </section>
{/if}

<style>
  .merge-conflicts { margin-block: var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); overflow-wrap: anywhere; }
  .top { display: flex; align-items: start; flex-wrap: wrap; justify-content: space-between; gap: var(--space-2) var(--space-3); }
  strong { display: block; }
  .has-conflicts { border-color: var(--color-status-error); }
  .has-conflicts strong { color: var(--color-status-error); }
  p { margin: var(--space-1) 0 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  button { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); cursor: pointer; }
  button[aria-disabled='true'] { opacity: .65; cursor: wait; }
  ul { margin: var(--space-2) 0 0; padding-inline-start: var(--space-4); }
  code { overflow-wrap: anywhere; }
</style>
