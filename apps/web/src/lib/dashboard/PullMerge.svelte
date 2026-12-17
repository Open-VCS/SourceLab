<script lang="ts">
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { onDestroy, tick, untrack } from 'svelte';
  import { archiveRepositoryBranch } from '$lib/api/branch-actions';
  import { checkPullMerge, mergeWorkPull, pullMergeJob, refreshMirrorResolution, refreshPullSource, type WorkPullDetail, type WorkPullMergeJob, type WorkPullMergeStatus } from '$lib/api/work';
  import type { PullConflictReport } from '$lib/api/pull-conflicts';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import WorkIcon from './WorkIcon.svelte';
  import PullMergeChecklist from './PullMergeChecklist.svelte';

  let { pull, refresh, busyChanged, externalBusy = false, nativeChecksReady, conflicts, statusVersion = 0 }: {
    pull: WorkPullDetail;
    refresh: () => Promise<void>;
    busyChanged: (busy: boolean) => void;
    externalBusy?: boolean;
    nativeChecksReady: boolean;
    statusVersion?: number;
    conflicts?: PullConflictReport;
  } = $props();

  let result = $state<WorkPullMergeStatus>();
  const operationCopy = {
    check: 'Checking merge status…',
    merge: 'Verifying and merging…',
    refresh: 'Refreshing the resolution branch…',
    'refresh-source': 'Refreshing the source revision…',
    queue: 'Queueing merge…',
    'cancel-job': 'Cancelling merge…',
    'delete-branch': 'Deleting source branch…',
  } as const;
  type Operation = keyof typeof operationCopy;
  let operation = $state<Operation>();
  let warning = $state('');
  let detailWarning = $state('');
  let refreshSuccess = $state('');
  let postedMerge = $state(false);
  let jobMergeRevision = $state<string>();
  let checkedFacts = $state('');
  let confirmationFacts = $state('');
  let confirmation = $state<HTMLDialogElement>();
  let cancelFocus = $state<HTMLButtonElement>();
  let deleteSourceBranch = $state(false);
  let branchDeleted = $state(false);
  let branchDeleteError = $state('');
  let deleteConfirmation = $state<HTMLDialogElement>();
  let cancelDeleteFocus = $state<HTMLButtonElement>();
  let attempt = 0;
  let attemptedFacts = '';
  let retryFacts = '';
  let retryTimer: ReturnType<typeof setTimeout> | undefined;

  let jobStatus = $state<WorkPullMergeJob>();
  let jobError = $state('');
  let jobChecking = $state(false);
  let jobSession: AbortController | undefined;
  let jobTimer: ReturnType<typeof setTimeout> | undefined;
  const job = $derived(jobStatus?.job);
  const jobActive = $derived(activeJobState(job?.state));
  const jobLocked = $derived(jobActive || job?.state === 'indeterminate');
  const jobAvailable = $derived(Boolean(jobStatus && !jobError && !jobLocked));
  const queueReady = $derived(jobStatus?.enabled === true && result?.state === 'ready');
  const queueWaiting = $derived(jobStatus?.enabled === true && result?.state === 'blocked' && result.can_wait_for_required_checks === true);
  const jobCopy = {
    waiting_checks: 'Waiting for required checks on this exact revision. You can cancel before publication starts.',
    queued: 'Merge queued. You can leave this page while SourceLab works.',
    preparing: 'SourceLab is preparing the merge and checking the pinned Lore revisions.',
    publishing: 'SourceLab is publishing or confirming the merge in Lore. It can no longer be cancelled.',
    merged: 'Background merge completed.',
    cancelled: 'Background merge cancelled.',
    failed: 'Background merge failed.',
    indeterminate: 'SourceLab could not confirm the outcome. Do not retry. Inspect the target branch in Lore before taking further action.',
  } as const;

  const merged = $derived(pull.state === 'merged' || postedMerge);
  const canCheck = $derived(Boolean(pull.can_merge && !merged));
  const facts = $derived(JSON.stringify([pull.id, pull.state, pull.draft, pull.source_branch, pull.target_branch, pull.head_revision, pull.base_revision, statusVersion]));
  const pinConflictState = $derived(conflicts && conflicts.base_revision === pull.base_revision &&
    conflicts.head_revision === pull.head_revision ? conflicts.state : undefined);
  const fileConflictBlocksNewMerge = $derived(pinConflictState === 'conflicting' &&
    (result?.state === 'ready' || queueWaiting));
  const canOfferAction = $derived(Boolean(canCheck && !jobLocked && !pull.draft && !fileConflictBlocksNewMerge &&
    result && (result.state !== 'blocked' || queueWaiting)));
  const readyToMerge = $derived(result?.state === 'ready' && checkedFacts === facts && jobAvailable &&
    pinConflictState === 'clean' && nativeChecksReady);
  const canProceed = $derived(Boolean(
    canOfferAction && pull.head_revision && jobAvailable && nativeChecksReady && checkedFacts === facts && result
      && (result.state !== 'ready' || (pull.state === 'open' && pull.base_revision && pull.head_revision))
      && !(operation || externalBusy || detailWarning),
  ));
  const canRefreshMirror = $derived(Boolean(
    canCheck && jobAvailable && pull.state === 'open' && checkedFacts === facts && result?.can_refresh_mirror && !detailWarning,
  ));
  const canRefreshSource = $derived(Boolean(
    canCheck && jobAvailable && pull.state === 'open' && pull.head_revision && checkedFacts === facts && result?.can_refresh_source && !detailWarning,
  ));
  const revision = $derived(pull.merged_revision ?? jobMergeRevision ?? job?.revision ?? result?.revision);
  const recording = $derived(!merged && result?.state === 'merged');
  const canDeleteSourceBranch = $derived(Boolean(!instanceInfo.readOnly && pull.can_delete_source_branch && pull.source_branch_id && pull.head_revision));
  const sourceBranchDeleted = $derived(Boolean(branchDeleted || job?.source_branch_deleted || result?.source_branch_deleted));
  const sourceBranchDeleteError = $derived(branchDeleteError || job?.source_branch_delete_error || result?.source_branch_delete_error || '');
  const mayDeleteMergedSource = $derived(pull.state === 'merged' && canDeleteSourceBranch && !sourceBranchDeleted && !detailWarning);

  $effect(() => {
    if (!mayDeleteMergedSource) deleteConfirmation?.close();
  });

  $effect(() => {
    if (checkedFacts && checkedFacts !== facts && !merged) {
      result = undefined;
    }
  });

  $effect(() => {
    const repositoryID = pull.repository_id;
    const pullID = pull.id;
    const eligible = canCheck;
    const session = new AbortController();
    jobSession = session;
    jobStatus = undefined;
    jobError = '';
    jobChecking = false;
    if (eligible) untrack(() => void loadJob(session, repositoryID, pullID));
    return () => {
      session.abort();
      clearTimeout(jobTimer);
      clearTimeout(retryTimer);
    };
  });

  $effect(() => {
    const currentFacts = facts;
    // These reads use the same Lore workspace. Wait for the page's native
    // observations to settle instead of racing them on every open.
    if (canCheck && pull.state === 'open' && nativeChecksReady && jobAvailable && !jobChecking && !externalBusy && !operation
      && checkedFacts !== currentFacts && attemptedFacts !== currentFacts) {
      untrack(() => void runCheck());
    }
  });

  function activeJobState(state: NonNullable<WorkPullMergeJob['job']>['state'] | undefined): boolean {
    return state === 'waiting_checks' || state === 'queued' || state === 'preparing' || state === 'publishing';
  }

  function observeJob(next: WorkPullMergeJob, session: AbortController, repositoryID: string, pullID: string): void {
    clearTimeout(jobTimer);
    const wasActive = jobActive;
    jobStatus = next;
    jobError = '';
    const state = next.job?.state;
    if (activeJobState(state)) {
      result = undefined;
      confirmation?.close();
      jobTimer = setTimeout(() => void loadJob(session, repositoryID, pullID), 1500);
    } else if (state === 'merged') {
      jobMergeRevision = next.job?.revision;
      if (next.job?.source_branch_deleted) branchDeleted = true;
      if (next.job?.source_branch_delete_error) branchDeleteError = next.job.source_branch_delete_error;
      postedMerge = true;
      void syncDetail();
    } else if (state === 'indeterminate') {
      result = undefined;
      confirmation?.close();
    } else if (wasActive) {
      invalidateCheck();
    }
  }

  async function loadJob(session: AbortController, repositoryID: string, pullID: string): Promise<void> {
    if (session.signal.aborted || jobChecking) return;
    jobChecking = true;
    try {
      const next = await pullMergeJob(repositoryID, pullID, { method: 'GET' }, session.signal);
      if (!session.signal.aborted) observeJob(next, session, repositoryID, pullID);
    } catch {
      if (!session.signal.aborted) jobError = 'Could not check background merge status. Recheck before taking action.';
    } finally {
      if (!session.signal.aborted) jobChecking = false;
    }
  }

  async function changeJob(method: 'POST' | 'DELETE', waitForChecks = false, deleteBranch = false): Promise<void> {
    const session = jobSession;
    if (!session || session.signal.aborted || jobChecking) return;
    const command = method === 'DELETE'
      ? job?.can_cancel && { method, job_id: job.id }
      : pull.head_revision && pull.base_revision && {
          method, head_revision: pull.head_revision, base_revision: pull.base_revision,
          wait_for_required_checks: waitForChecks ? true as const : undefined,
          delete_source_branch: deleteBranch ? true as const : undefined,
        };
    if (!command) return;
    clearTimeout(jobTimer);
    const repositoryID = pull.repository_id;
    const pullID = pull.id;
    setOperation(method === 'POST' ? 'queue' : 'cancel-job');
    warning = '';
    confirmation?.close();
    invalidateCheck();
    try {
      const next = await pullMergeJob(repositoryID, pullID, command, session.signal);
      if (!session.signal.aborted) observeJob(next, session, repositoryID, pullID);
    } catch {
      if (session.signal.aborted) return;
      warning = method === 'POST' ? 'The server did not confirm queueing the merge.' : 'The server did not confirm cancellation.';
      await loadJob(session, repositoryID, pullID);
    } finally {
      setOperation();
    }
  }

  onDestroy(() => { attempt++; });

  function setOperation(next?: Operation): void {
    operation = next;
    busyChanged(next !== undefined);
  }

  async function syncDetail(): Promise<boolean> {
    detailWarning = '';
    try {
      await refresh();
      return true;
    } catch {
      detailWarning = 'Could not refresh pull request details. Refresh them before taking the next action.';
      return false;
    }
  }

  function invalidateCheck(): void {
    clearTimeout(retryTimer);
    attemptedFacts = '';
    checkedFacts = '';
    retryFacts = '';
    result = undefined;
  }

  async function runCheck(): Promise<void> {
    if (!canCheck || pull.state !== 'open' || operation || externalBusy || !jobAvailable || jobChecking || !nativeChecksReady) return;
    const session = jobSession;
    if (!session || session.signal.aborted) return;
    const request = ++attempt;
    const currentFacts = facts;
    const reuseWarning = Boolean(warning);
    attemptedFacts = currentFacts;
    result = undefined;
    operation = 'check';
    try {
      const next = await checkPullMerge(pull.repository_id, pull.id, session.signal);
      if (session.signal.aborted || request !== attempt || currentFacts !== facts || jobLocked || merged) return;
      warning = '';
      checkedFacts = currentFacts;
      result = next;
      if (next.state === 'merged') await syncDetail();
    } catch (cause) {
      if (!session.signal.aborted && request === attempt && currentFacts === facts && !jobLocked && !merged) {
        const message = cause instanceof Error ? cause.message : 'Could not verify merge status.';
        if (retryFacts !== currentFacts) {
          retryFacts = currentFacts;
          if (!reuseWarning) warning = message;
          retryTimer = setTimeout(() => {
            if (!session.signal.aborted && currentFacts === facts && request === attempt) void runCheck();
          }, 400);
        } else {
          warning = `${message} Reload this pull request to check again.`;
        }
      }
    } finally {
      if (request === attempt) operation = undefined;
    }
  }

  async function refreshResolution(): Promise<void> {
    if (!canRefreshMirror || operation || externalBusy) return;
    const request = ++attempt;
    warning = '';
    refreshSuccess = '';
    result = undefined;
    setOperation('refresh');
    try {
      const previousHead = pull.head_revision;
      const next = await refreshMirrorResolution(pull.repository_id, pull.id);
      if (request !== attempt) return;
      const refreshed = await syncDetail();
      if (request !== attempt || !refreshed) return;
      if (next.head_revision && next.head_revision !== pull.head_revision) {
        detailWarning = 'The displayed revision does not match the refreshed resolution branch. Refresh the pull request before proceeding.';
        return;
      }
      checkedFacts = facts;
      result = next;
      refreshSuccess = next.head_revision === previousHead
        ? 'The resolution branch was already pinned. No diff version was added.'
        : 'Resolution branch refreshed. Review the new changes before approving or merging.';
    } catch (cause) {
      if (request === attempt) warning = cause instanceof Error ? cause.message : 'Could not refresh the resolution branch.';
    } finally {
      if (request === attempt) setOperation();
    }
  }

  async function refreshSource(): Promise<void> {
    if (!canRefreshSource || !pull.head_revision || operation || externalBusy) return;
    const request = ++attempt;
    warning = '';
    refreshSuccess = '';
    result = undefined;
    setOperation('refresh-source');
    try {
      const previousHead = pull.head_revision;
      const next = await refreshPullSource(pull.repository_id, pull.id, previousHead);
      if (request !== attempt) return;
      const refreshed = await syncDetail();
      if (request !== attempt || !refreshed) return;
      if (next.head_revision !== pull.head_revision) {
        detailWarning = 'The displayed revision does not match the refreshed source. Refresh the pull request before proceeding.';
        return;
      }
      refreshSuccess = next.head_revision === previousHead
        ? 'The source revision was already pinned. No diff version was added.'
        : 'Source revision refreshed. Review the updated changes and check merge status again.';
    } catch (cause) {
      if (request === attempt) warning = cause instanceof Error ? cause.message : 'Could not refresh the source revision.';
    } finally {
      if (request === attempt) setOperation();
    }
  }

  async function openConfirmation(): Promise<void> {
    if (!canProceed) return;
    deleteSourceBranch = false;
    confirmationFacts = facts;
    confirmation?.showModal();
    await tick();
    cancelFocus?.focus();
  }

  async function confirm(): Promise<void> {
    const head = pull.head_revision;
    const removeBranch = deleteSourceBranch && canDeleteSourceBranch && result?.retain_source_branch !== true;
    if (!canProceed || !head || confirmationFacts !== facts) return;
    if (queueReady || queueWaiting) {
      await changeJob('POST', queueWaiting, removeBranch);
      return;
    }
    const request = ++attempt;
    warning = '';
    detailWarning = '';
    setOperation('merge');
    confirmation?.close();
    result = undefined;
    try {
      const next = await mergeWorkPull(pull.repository_id, pull.id, head, removeBranch);
      if (request !== attempt) return;
      result = next;
      if (next.state === 'merged') {
        postedMerge = true;
        await syncDetail();
      }
    } catch (cause) {
      if (request !== attempt) return;
      const message = cause instanceof Error ? cause.message : 'The server did not confirm the outcome.';
      warning = `${message} Checking the outcome in Lore…`;
      invalidateCheck();
    } finally {
      if (request === attempt) setOperation();
    }
  }

  async function openDeleteConfirmation(): Promise<void> {
    if (!mayDeleteMergedSource || operation || externalBusy ||
      !pull.source_branch_id || !pull.head_revision) return;
    branchDeleteError = '';
    deleteConfirmation?.showModal();
    await tick();
    cancelDeleteFocus?.focus();
  }

  async function deleteSourceBranchNow(): Promise<void> {
    const branchID = pull.source_branch_id;
    const revision = pull.head_revision;
    if (!mayDeleteMergedSource || !branchID || !revision || operation || externalBusy) return;
    deleteConfirmation?.close();
    branchDeleteError = '';
    setOperation('delete-branch');
    try {
      await archiveRepositoryBranch(pull.repository_id, { id: branchID, revision });
      branchDeleted = true;
    } catch (cause) {
      branchDeleteError = cause instanceof Error ? cause.message : 'Could not delete the source branch.';
      await syncDetail();
    } finally {
      setOperation();
    }
  }
</script>

{#if merged || canCheck || result || warning}
<section id="pull-merge" class="merge" aria-labelledby="pull-merge-title" tabindex="-1">
  <div class="heading">
    <h2 id="pull-merge-title"><WorkIcon kind="pull" /> Merge</h2>
    {#if merged}<span class="pill success">Merged</span>
    {:else if jobLocked}<span class="pill blocked">Background merge</span>
    {:else if fileConflictBlocksNewMerge}<span class="pill blocked">File conflicts block merge</span>
    {:else if readyToMerge}<span class="pill success">Ready to merge</span>
    {:else if result?.state === 'ready'}<span class="pill">Merge requirements met</span>
    {:else if result?.state === 'blocked'}<span class="pill blocked">Blocked</span>
    {:else if result?.state === 'pending' || recording}<span class="pill blocked">Pending confirmation</span>{/if}
      {#if canOfferAction && result}
        <button type="button" class="primary" disabled={!canProceed} onclick={() => void openConfirmation()}>
          {recording ? 'Finish recording merge' : result.state === 'pending' ? 'Resume merge' : queueWaiting ? 'Merge when checks pass' : queueReady ? 'Queue merge' : 'Merge pull request'}
        </button>
      {/if}
  </div>
  {#if merged}
    <p>This pull request was merged into <code>{pull.target_branch}</code>.</p>
    {#if sourceBranchDeleted}
      <p role="status">The source branch <code>{pull.source_branch}</code> was deleted.</p>
    {:else if sourceBranchDeleteError}
      <p class="warning" role="alert">The source branch could not be deleted: {sourceBranchDeleteError}</p>
    {/if}
    {#if mayDeleteMergedSource}
      <button type="button" disabled={Boolean(operation) || externalBusy} onclick={() => void openDeleteConfirmation()}>Delete source branch</button>
    {/if}
  {:else if jobLocked}
    {#if job}<p role="status">{jobCopy[job.state]}</p>{/if}
  {:else if recording}
    <p>Lore reports the merge revision on the remote. Finish recording the merge in SourceLab.</p>
  {:else if fileConflictBlocksNewMerge}
    <p>Resolve the file conflicts before merging. See the conflict report above for the affected files.</p>
  {:else if readyToMerge}
    <p>Merge requirements are met and Lore found no file conflicts in the reviewed revisions.</p>
  {:else if result?.state === 'ready'}
    <p>The merge requirements are met. File conflicts were not verified yet; Lore checks again before updating the target.</p>
  {:else if result?.state === 'pending'}
    <p>An earlier merge is not yet confirmed. Resuming checks the previous attempt before doing any further work.</p>
  {:else if result?.state === 'blocked' && !result.reason}
    <p>This pull request cannot be merged in its current state.</p>
  {:else if !result && !operation && (jobChecking || !nativeChecksReady) && !warning && !jobError}
    <p role="status">Checking merge status…</p>
  {/if}
  {#if job && !merged && !jobLocked}<p role="status">{jobCopy[job.state]}</p>{/if}
  {#if job?.reason && !merged}<p class="reason">{job.reason}</p>{/if}
  {#if jobError && !merged}
    <p class="warning" role="alert">{jobError}</p>
    <button type="button" disabled={jobChecking || Boolean(operation)} onclick={() => { if (jobSession) void loadJob(jobSession, pull.repository_id, pull.id); }}>Recheck background status</button>
  {/if}
  {#if jobActive && job?.can_cancel && !jobError}
    <button type="button" disabled={Boolean(operation) || jobChecking} onclick={() => void changeJob('DELETE')}>Cancel queued merge</button>
  {/if}
  {#if result?.reason}<p class="reason">{result.reason}</p>{/if}
  {#if !merged && canCheck && !jobLocked && result?.checks?.length}
    <details class="check-details">
      <summary>Merge check details</summary>
      <PullMergeChecklist checks={result.checks} />
    </details>
  {/if}
  {#if revision}<p class="revision">Merge revision <code>{revision}</code></p>{/if}
  {#if warning}<p class="warning" role="alert">{warning}</p>{/if}
  {#if detailWarning}
    <p class="warning" role="alert">{detailWarning}</p>
    <button type="button" onclick={() => void syncDetail()}>Refresh pull request</button>
  {/if}
  {#if !merged && refreshSuccess}<p role="status">{refreshSuccess}</p>{/if}
  {#if canRefreshMirror}
    <p>Push the resolved changes to the Lore branch <code>{pull.source_branch}</code> before refreshing it here. Refreshing pins the new revision and requires new approvals.</p>
  {/if}
  <!-- A confirmed merge stays locked while details refresh, but is no longer in progress. -->
  {#if operation && (!merged || operation === 'delete-branch')}
    <p role="status">{operationCopy[operation]}</p>
  {/if}
  {#if canRefreshMirror || canRefreshSource}
    <div class="actions">
      {#if canRefreshMirror}
        <button type="button" class="primary" disabled={Boolean(operation) || externalBusy} onclick={() => void refreshResolution()}>
          Refresh resolution branch
        </button>
      {/if}
      {#if canRefreshSource}
        <button type="button" class="primary" disabled={Boolean(operation) || externalBusy} onclick={() => void refreshSource()}>
          Refresh source revision
        </button>
      {/if}
    </div>
  {/if}
</section>
{/if}

<dialog use:dismissOnBackdrop bind:this={confirmation} aria-labelledby="merge-confirmation-title" aria-describedby="merge-confirmation-copy">
  <div class="confirm-content">
    <h2 id="merge-confirmation-title">{recording ? 'Finish recording merge?' : result?.state === 'pending' ? 'Resume merge?' : queueWaiting ? 'Merge when checks pass?' : queueReady ? 'Queue this merge?' : 'Merge this pull request?'}</h2>
    <p id="merge-confirmation-copy">{recording ? 'SourceLab will verify the remote result before recording it.'
      : queueWaiting ? 'SourceLab will wait up to 24 hours for the required checks on these exact revisions. If they pass and all other rules still allow it, the merge will be queued automatically. You can cancel before publication starts.'
      : queueReady ? 'SourceLab will verify the pinned Lore revisions and merge in the background. You can leave this page.'
      : 'SourceLab will verify the pinned Lore revisions before updating the target.'}</p>
    <dl>
      <dt>Source</dt><dd><strong>{pull.source_branch}</strong><code>{pull.head_revision || 'Not available'}</code></dd>
      <dt>Target</dt><dd><strong>{pull.target_branch}</strong><code>{pull.base_revision || 'Not available'}</code></dd>
    </dl>
    {#if !recording && canDeleteSourceBranch && result?.retain_source_branch}
      <p class="hint">This repository’s merge policy keeps the source branch.</p>
    {:else if canDeleteSourceBranch && !recording}
      <label class="confirm-option">
        <input type="checkbox" bind:checked={deleteSourceBranch} />
        Delete the source branch after merging
      </label>
      <p class="hint">Lore archives <code>{pull.source_branch}</code> and keeps its revision history. The branch is kept if it no longer points to the reviewed revision.</p>
    {/if}
    <div class="actions">
      <button bind:this={cancelFocus} type="button" onclick={() => confirmation?.close()}>Cancel</button>
      <button type="button" class="primary" disabled={!canProceed || confirmationFacts !== facts} onclick={() => void confirm()}>
        {recording ? 'Confirm recording' : result?.state === 'pending' ? 'Confirm resume' : queueWaiting ? 'Confirm merge when checks pass' : queueReady ? 'Confirm queue' : 'Confirm merge'}
      </button>
    </div>
  </div>
</dialog>

<dialog use:dismissOnBackdrop bind:this={deleteConfirmation} aria-labelledby="delete-source-branch-title" aria-describedby="delete-source-branch-copy">
  <div class="confirm-content">
    <h2 id="delete-source-branch-title">Delete source branch?</h2>
    <p id="delete-source-branch-copy">This removes <strong>{pull.source_branch}</strong> from the active branch list in Lore. Its revision history is kept.</p>
    <div class="actions">
      <button bind:this={cancelDeleteFocus} type="button" onclick={() => deleteConfirmation?.close()}>Cancel</button>
      <button type="button" class="primary" disabled={Boolean(operation) || externalBusy} onclick={() => void deleteSourceBranchNow()}>Delete branch</button>
    </div>
  </div>
</dialog>

<style>
  .merge { min-width: 0; margin-block: var(--space-4); padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .heading > button.primary { margin-inline-start: auto; }
  .heading, .actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  h2 { display: flex; align-items: center; gap: var(--space-2); margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  p { margin: var(--space-2) 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); overflow-wrap: anywhere; }
  .pill { padding: 2px 7px; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); font: 650 var(--type-caption) var(--font-ui); }
  .success { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .blocked { color: var(--color-status-attention); background: var(--color-surface-2); }
  .warning { color: var(--color-status-error); }
  .check-details { margin-block: var(--space-2); font: var(--type-meta) var(--font-ui); }
  .check-details summary { width: fit-content; cursor: pointer; color: var(--color-ink-2); }
  .reason, .revision { color: var(--color-ink-1); }
  .actions { margin-top: var(--space-3); }
  .confirm-option { display: flex; align-items: center; gap: var(--space-2); margin-top: var(--space-3); color: var(--color-ink-1); font: var(--type-meta) var(--font-ui); }
  .confirm-option input { accent-color: var(--color-signal-1); }
  .hint { color: var(--color-ink-2); }
  button { min-height: 36px; padding: var(--space-1) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); cursor: pointer; font: 600 var(--type-meta) var(--font-ui); }
  button:not(:disabled):hover { background: var(--color-surface-3); }
  button:disabled { opacity: .6; cursor: not-allowed; }
  button.primary { border-color: var(--color-signal-1); color: var(--color-signal-1); background: var(--color-surface-selected); }
  dialog { width: min(500px, calc(100vw - var(--space-6))); max-height: calc(100dvh - var(--space-6)); padding: var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-1); background: var(--color-surface-2); }
  dialog::backdrop { background: var(--glass-scrim); }
  dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--space-2) var(--space-3); margin: var(--space-3) 0 0; }
  dt, dd { margin: 0; font: var(--type-meta) var(--font-ui); }
  dd strong, dd code { display: block; overflow-wrap: anywhere; }
  dd code { margin-top: 2px; color: var(--color-ink-2); }
  .confirm-content .actions { justify-content: end; }
</style>
