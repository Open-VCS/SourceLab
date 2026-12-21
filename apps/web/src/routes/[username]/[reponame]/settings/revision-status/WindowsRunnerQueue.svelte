<script lang="ts">
  import { fetchBranchActions } from '$lib/api/branch-actions';
  import { queueWindowsPipeline } from '$lib/api/ci-runners';
  import { fetchBranchCatalog, type RepositoryBranch } from '$lib/api/lore';

  let { repoId, runnerId, branchId, onqueued }: {
    repoId: string; runnerId: string; branchId: string; onqueued: () => Promise<void>;
  } = $props();
  let selected = $state<RepositoryBranch>();
  let protectedBranch = $state<boolean | null>(null);
  let loading = $state(true);
  let busy = $state(false);
  let error = $state('');
  let notice = $state('');
  let controller: AbortController | undefined;
  function reset() {
    controller?.abort();
    controller = new AbortController();
    return controller;
  }
  async function review(repo: string, branch: string) {
    const { signal } = reset();
    selected = undefined; protectedBranch = null; error = ''; notice = ''; loading = true;
    try {
      const { branches } = await fetchBranchCatalog(repo, '', signal);
      const found = branches.find(b => b.id === branch);
      if (!found) throw Error('This branch no longer exists in this repository.');
      const actions = await fetchBranchActions({ repositoryId: repo, branch: found, signal });
      if (!signal.aborted) { selected = found; protectedBranch = actions.protected; }
    } catch (e) {
      if (!signal.aborted) error = e instanceof Error ? e.message : 'Could not verify this branch.';
    } finally {
      if (!signal.aborted) loading = false;
    }
  }
  $effect(() => {
    const repo = repoId, branch = branchId;
    void review(repo, branch);
    return () => controller?.abort();
  });

  async function queue() {
    if (busy || loading || protectedBranch !== true || !selected) return;
    const reviewed = selected;
    const { signal } = reset();
    busy = true; error = ''; notice = '';
    try {
      await queueWindowsPipeline({ repositoryId: repoId, runnerId, branchId: reviewed.id, revision: reviewed.revision, signal });
      if (!signal.aborted) {
        notice = 'Revision submitted. See its current status in the job list below.';
        await onqueued();
      }
    } catch (e) {
      if (!signal.aborted) error = e instanceof Error ? e.message : 'The revision could not be queued.';
    } finally {
      // Never silently choose a new head after an error, or submit twice.
      if (!signal.aborted) { busy = false; selected = undefined; protectedBranch = null; }
    }
  }
</script>

<section aria-label="Manual Windows pipeline" class="queue">
  <h3>Queue a protected revision</h3>
  {#if loading}<p role="status">Checking branch protection…</p>
  {:else if selected}
    <div class="pin"><strong>{selected.name}</strong><code>{selected.revision}</code></div>
    {#if protectedBranch === false}<p>Protect this branch before queuing a Windows pipeline.</p>
    {:else if protectedBranch === null}<p>Branch protection could not be verified. No job can be queued.</p>{/if}
  {/if}
  {#if error}<p role="alert">{error} Refresh the branch to review its current revision.</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  <div class="queue-actions">
    <button class="button button--primary" type="button" disabled={loading || busy || !selected || protectedBranch !== true} onclick={queue}>{busy ? 'Queuing…' : 'Queue this revision'}</button>
    <button class="button" type="button" disabled={busy || loading} onclick={() => void review(repoId, branchId)}>Refresh branch</button>
  </div>
</section>

<style>
  .queue { display: grid; gap: var(--space-2); margin-block-end: var(--space-3); padding-block-end: var(--space-3); border-block-end: var(--border-width) solid var(--color-line-1); }
  h3, p { margin: 0; }
  h3 { font: 600 var(--type-body) var(--font-ui); }
  .pin, .queue-actions { display: flex; gap: var(--space-2); align-items: baseline; flex-wrap: wrap; }
  .pin code { overflow-wrap: anywhere; min-width: 0; color: var(--color-ink-2); }
  [role='alert'] { color: var(--color-status-error); }
</style>
