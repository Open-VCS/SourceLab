<script lang="ts">
  import { cancelManualPipeline, fetchManualPipelineHistory, isPipelinePin, queueManualPipeline, retryManualPipeline, type ManualPipeline } from '$lib/api/ci-pool';
  import { executorLabels, parseRunnerTags, type RunnerExecutor } from '$lib/api/shared-ci';
  import { fetchBranchCatalog, fetchBranchTip, type RepositoryBranch } from '$lib/api/lore';
  import { branchName } from '$lib/repositories/branches';
  import RunnerDispatchNotice from '$lib/ci/RunnerDispatchNotice.svelte';
  import PipelineSchedule from '$lib/ci/PipelineSchedule.svelte';
  import SettingsSection from '../settings/SettingsSection.svelte';
  import CIPipelinePlan from '$lib/ci/CIPipelinePlan.svelte';
  import type { CIPipelinePlan as Preview } from '$lib/api/ci-pipeline-plan';
  import PipelineJobs from '$lib/ci/PipelineJobs.svelte';
  import '$lib/ci/runner-controls.css';

  let { repoId, repoPath, canRun }: { repoId: string; repoPath: string; canRun: boolean } = $props();
  let rows = $state<ManualPipeline[]>([]);
  let historyCursors = $state(['']);
  const before = $derived(historyCursors.at(-1) ?? '');
  let older = $state<string>();
  let branches = $state<RepositoryBranch[]>([]);
  let selection = $state('');
  let tagsText = $state('');
  let executor = $state<RunnerExecutor | ''>('');
  let parallel = $state(false);
  let preview = $state<Preview>();
  let scheduleOpen = $state(false);
  let pin = $state<{ branchId: string; revision: string }>();
  let branchError = $state('');
  let pinError = $state('');
  let runError = $state('');
  let historyError = $state('');
  let cancelError = $state('');
  let cancelNotice = $state('');
  let confirming = $state('');
  let openJobs = $state('');
  let cancelling = $state('');
  let retrying = $state('');
  let notice = $state('');
  let historyLoading = $state(true);
  let dispatchPaused = $state(false);
  let branchLoading = $state(true);
  let pinLoading = $state(false);
  let submitting = $state(false);
  const mutating = $derived(submitting || Boolean(cancelling || retrying));
  let reloadBranches = $state(0);
  let lifetime: AbortController | undefined;
  let historyVersion = 0;
  const selected = $derived(branches.find((item) => item.id === selection));
  const ready = $derived(pin?.branchId === selected?.id && pin?.revision === selected?.revision ? pin : undefined);
  const cachedPlan = $derived(ready && preview?.branch_id === ready.branchId && preview.revision === ready.revision && preview.version === 3);
  const approvalPlanSHA256 = $derived(preview?.branch_id === ready?.branchId && preview?.revision === ready?.revision
    ? preview?.approval_plan_sha256 : undefined);
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  const states = { queued: 'Queued', running: 'Running', success: 'Passed', failure: 'Failed', cancelled: 'Cancelled' };
  const runnerHref = $derived(`${repoPath}/settings/runners`);

  async function refreshRuns(id: string, signal: AbortSignal, cursor: string, quiet = false) {
    const version = ++historyVersion;
    if (!quiet) { historyLoading = true; historyError = ''; }
    try {
      const result = await fetchManualPipelineHistory(id, cursor, signal);
      if (!signal.aborted && historyVersion === version) {
        rows = result.items;
        older = result.next_before;
        dispatchPaused = result.dispatch_paused ?? false;
      }
    } catch (cause) {
      if (!signal.aborted && historyVersion === version && !quiet)
        historyError = cause instanceof Error ? cause.message : 'Could not load pipeline history.';
    } finally { if (!signal.aborted && historyVersion === version) historyLoading = false; }
  }

  $effect(() => {
    const id = repoId;
    const controller = new AbortController();
    lifetime = controller;
    rows = [];
    historyCursors = [''];
    dispatchPaused = false;
    older = undefined;
    confirming = '';
    openJobs = '';
    cancelling = '';
    retrying = '';
    submitting = false;
    parallel = false;
    preview = undefined;
    scheduleOpen = false;
    cancelError = '';
    cancelNotice = '';
    void refreshRuns(id, controller.signal, '');
    return () => controller.abort();
  });

  $effect(() => {
    void reloadBranches;
    const id = repoId;
    if (!canRun) { branchLoading = false; return; }
    let current = true;
    branchLoading = true;
    branchError = '';
    void fetchBranchCatalog(id).then((result) => {
      if (!current) return;
      branches = result.branches.filter((item) => isPipelinePin({ branch: item.id, pin: item.revision }));
      selection = branches.find((item) => item.id === selection)?.id ??
        branches.find((item) => item.id === result.default_id)?.id ?? branches[0]?.id ?? '';
    }).catch((cause: unknown) => {
      if (current) branchError = cause instanceof Error ? cause.message : 'Could not load native branches.';
    }).finally(() => { if (current) branchLoading = false; });
    return () => { current = false; };
  });

  $effect(() => {
    const id = repoId;
    const branch = selected;
    const controller = new AbortController();
    // The previous preview panel is discarded while the next pin is verified.
    preview = undefined;
    pin = undefined;
    pinError = '';
    pinLoading = Boolean(branch);
    if (branch) void fetchBranchTip(id, branch, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      if (result.revision !== branch.revision) { pinError = 'Could not verify that branch revision. Reload branches and try again.'; return; }
      pin = { branchId: branch.id, revision: result.revision };
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) pinError = cause instanceof Error ? cause.message : 'Could not verify the branch revision.';
    }).finally(() => { if (!controller.signal.aborted) pinLoading = false; });
    return () => controller.abort();
  });

  $effect(() => {
    if (before || !rows.some((row) => row.state === 'queued' || row.state === 'running')) return;
    const controller = new AbortController();
    const id = repoId;
    const timer = window.setInterval(() => {
      if (!document.hidden && !historyLoading && !mutating) void refreshRuns(id, controller.signal, '', true);
    }, 7000);
    return () => { window.clearInterval(timer); controller.abort(); };
  });

  function manualRefresh() {
    if (lifetime && !mutating) void refreshRuns(repoId, lifetime.signal, before);
  }

  function changeHistory(cursors: string[]) {
    if (!lifetime || historyLoading || mutating) return;
    rows = [];
    older = undefined;
    confirming = '';
    openJobs = '';
    cancelError = '';
    cancelNotice = '';
    historyCursors = cursors;
    void refreshRuns(repoId, lifetime.signal, cursors.at(-1) ?? '');
  }

  async function run(event: SubmitEvent) {
    event.preventDefault();
    const current = lifetime;
    if (!current || !ready || !canRun || mutating || branchLoading || ((cachedPlan || approvalPlanSHA256) && !parallel)) return;
    submitting = true;
    runError = '';
    notice = '';
    try {
      const result = await queueManualPipeline({ repositoryId: repoId, branchId: ready.branchId, pin: ready.revision, signal: current.signal, tags: parseRunnerTags(tagsText), executor: executor || undefined, parallel, cache: cachedPlan, approvalPlanSHA256 });
      if (current.signal.aborted) return;
      showQueuedRun(result, current, 'Pipeline queued.');
    } catch (cause) {
      if (!current.signal.aborted) runError = cause instanceof Error ? cause.message : 'Could not queue pipeline.';
    } finally { if (!current.signal.aborted) submitting = false; }
  }

  function showQueuedRun(result: ManualPipeline, controller: AbortController, message: string) {
    historyVersion++;
    historyLoading = false;
    if (before) {
      historyCursors = [''];
      older = undefined;
      rows = [result];
    } else {
      rows = [result, ...rows.filter((item) => item.id !== result.id)].slice(0, 30);
    }
    notice = message;
    void refreshRuns(repoId, controller.signal, '', true);
  }

  async function retry(item: ManualPipeline) {
    const current = lifetime;
    if (!current || !canRun || mutating || item.repository_id !== repoId ||
        (item.state !== 'failure' && item.state !== 'cancelled')) return;
    retrying = item.id;
    notice = '';
    cancelNotice = '';
    cancelError = '';
    confirming = '';
    try {
      const result = await retryManualPipeline(item, current.signal);
      if (!current.signal.aborted) showQueuedRun(result, current, 'Retry queued at the original Lore revision.');
    } catch (cause) {
      if (!current.signal.aborted) cancelError = cause instanceof Error ? cause.message : 'Could not retry pipeline.';
    } finally {
      if (!current.signal.aborted) retrying = '';
    }
  }

  async function cancel(item: ManualPipeline) {
    const current = lifetime;
    if (!current || mutating || confirming !== item.id) return;
    cancelling = item.id;
    cancelError = '';
    cancelNotice = '';
    try {
      const result = await cancelManualPipeline({ repositoryId: repoId, runId: item.id, signal: current.signal });
      if (current.signal.aborted) return;
      historyVersion++;
      historyLoading = false;
      rows = rows.map((row) => row.id === result.id ? result : row);
      cancelNotice = item.state === 'running'
        ? 'Pipeline cancelled. The runner stops the job when it next checks in.'
        : 'Pipeline cancelled.';
    } catch (cause) {
      if (!current.signal.aborted) {
        cancelError = cause instanceof Error ? cause.message : 'Could not cancel pipeline.';
        void refreshRuns(repoId, current.signal, before, true);
      }
    } finally {
      if (!current.signal.aborted) {
        cancelling = '';
        confirming = '';
      }
    }
  }

  const branchLabel = (id: string) => {
    const branch = branches.find((item) => item.id === id);
    return branch ? branchName(branch) : id;
  };

  const admissionHolds: Record<NonNullable<ManualPipeline['admission_hold']>, string> = {
    approval_required: 'This revision requires deployment approval and cannot run as a serial pipeline. Cancel this run and select a compatible revision or execution mode.',
    cache_required: 'This revision uses job caches and cannot run as a serial pipeline. Cancel this run, preview the plan, and select parallel jobs with a cache-enabled repository Docker runner.',
    missing_queue_actor: 'This older run has no recorded queueing administrator. Cancel it and queue a new run to verify the revision.',
    verification_pending: 'The runner must verify this older run’s exact Lore revision before starting. If it stays blocked, cancel it and queue a new run.',
  };

  const revisionHref = (item: ManualPipeline) => `${repoPath}?${new URLSearchParams({ branch: item.branch_id, revision: item.revision })}`;
</script>

{#if canRun}
  <SettingsSection id="schedule-pipeline" title="Scheduled pipeline">
    <div class="pool-content">
      <button type="button" aria-expanded={scheduleOpen} onclick={() => { scheduleOpen = !scheduleOpen; }}>
        {scheduleOpen ? 'Hide pipeline schedule' : 'Manage pipeline schedule'}
      </button>
    </div>
    {#if scheduleOpen}<PipelineSchedule repositoryId={repoId} {branches} />{/if}
  </SettingsSection>
{/if}

<SettingsSection id="run-pipeline" title="Run pipeline">
  <div class="pool-content">
    <p>Queue a run at the selected Lore revision. An eligible <a href={runnerHref}>runner</a> can claim the run when it polls.</p>
    {#if branchError}<p role="alert">{branchError}</p>{/if}
    {#if pinError}<p role="alert">{pinError}</p>{/if}
    {#if runError}<p role="alert">{runError}</p>{/if}
    {#if !canRun}
      <p>Running a pipeline requires an active, managed Lore repository.</p>
    {:else if branchLoading}
      <p role="status">Loading native branches…</p>
    {:else}
      {#if branches.length}
        <form onsubmit={run}>
          <label>Branch <select bind:value={selection} disabled={submitting}>
            {#each branches as item (item.id)}<option value={item.id}>{branchName(item)}</option>{/each}
          </select></label>
          <label for="pipeline-executor">Executor <select id="pipeline-executor" bind:value={executor} disabled={submitting || parallel}>
            <option value="">Any eligible runner</option>
            <option value="docker">Docker</option>
            <option value="kubernetes">Kubernetes</option>
          </select></label>
          <label>
            <input type="checkbox" bind:checked={parallel} disabled={submitting || executor === 'kubernetes'} aria-describedby="pipeline-parallel-help" />
            Run jobs in parallel
          </label>
          <p class="pool-help" id="pipeline-parallel-help">Requires a verified named pipeline and compatible repository-scoped Docker runners. Each job starts with a fresh source checkout.</p>
          {#if approvalPlanSHA256}
            <p class="pool-help">This plan requires independent approval. Select parallel Docker jobs on the current protected branch. Managed CI/CD variables are not supported for this run.</p>
          {/if}
          {#if cachedPlan}<p class="pool-help" role="status">This version 3 plan uses job caches. Select parallel jobs and use a cache-enabled Docker runner.</p>{/if}
          <label>Runner tags (optional) <input bind:value={tagsText} aria-describedby="pipeline-runner-tags-help" disabled={submitting} /></label>
          <p class="pool-help" id="pipeline-runner-tags-help">Separate tags with commas. Tags are case-sensitive, and a runner must match all requested tags. Legacy runners cannot take tagged jobs or jobs with an executor filter.</p>
          <button type="submit" disabled={!ready || mutating || Boolean(branchError) || (Boolean(cachedPlan || approvalPlanSHA256) && !parallel)}>{submitting ? 'Queuing…' : 'Run pipeline'}</button>
        </form>
        {#if pinLoading}<p role="status">Verifying the selected Lore revision…</p>{/if}
        {#if ready}
          <p>Exact revision: <code>{ready.revision}</code></p>
          {#key `${repoId}:${ready.branchId}:${ready.revision}`}
            <CIPipelinePlan repositoryId={repoId} branchId={ready.branchId} revision={ready.revision} onPreview={(plan) => { preview = plan; }} />
          {/key}
        {/if}
      {:else if !branchError}<p>No active branch has a source revision.</p>{/if}
      <div class="pool-actions"><button type="button" disabled={submitting} onclick={() => { reloadBranches++; }}>Reload branches</button></div>
    {/if}
  </div>
</SettingsSection>

<SettingsSection id="pipeline-history" title="Pipeline history">
  <div class="pool-content">
    <p>Showing up to 30 runs per page. The newest page refreshes while it has queued or running pipelines.</p>
    {#if dispatchPaused}<RunnerDispatchNotice />{/if}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if historyError}<p role="alert">{historyError}</p>{/if}
    {#if cancelError}<p role="alert">{cancelError}</p>{/if}
    {#if cancelNotice}<p role="status">{cancelNotice}</p>{/if}
    {#if historyLoading}<p role="status">Loading pipelines…</p>{/if}
    {#if rows.length}
      <ul aria-label="Recent pipelines">
        {#each rows as item (item.id)}
          <li class="pool-row">
            <div class="pool-stack">
              <strong>{branchLabel(item.branch_id)}</strong>
              <a href={revisionHref(item)} aria-label={`Open revision ${item.revision}`}><code>{item.revision.slice(0, 12)}</code></a>
              <span class="pool-detail">Queued {date.format(new Date(item.created_at * 1000))} · {item.cache ? 'Parallel jobs with cache' : item.parallel ? 'Parallel jobs' : `Attempts ${item.attempts}`}</span>
              {#if item.admission_hold}<span class="pool-detail">{admissionHolds[item.admission_hold]}</span>{/if}
              {#if item.executor}<span class="pool-detail">Executor: {executorLabels[item.executor]}</span>{/if}
              {#if item.retry_of}<span class="pool-detail">Retry of <code title={item.retry_of}>{item.retry_of.slice(0, 8)}</code></span>{/if}
              {#if item.finished_at}<span class="pool-detail">Finished {date.format(new Date(item.finished_at * 1000))}</span>{/if}
              {#if item.parallel && openJobs === item.id}
                <PipelineJobs repositoryId={repoId} runId={item.id} active={item.state === 'queued' || item.state === 'running'} />
              {/if}
            </div>
            <div class="pool-actions">
              <span class={`pool-state pool-state--${item.state}`}>{states[item.state]}</span>
              {#if item.parallel}
                <button type="button" aria-expanded={openJobs === item.id} onclick={() => { openJobs = openJobs === item.id ? '' : item.id; }}>
                  {openJobs === item.id ? 'Hide jobs' : 'View jobs'}
                </button>
              {/if}
              {#if item.state === 'queued' || item.state === 'running'}
                {#if confirming === item.id}
                  <button type="button" disabled={mutating} onclick={() => void cancel(item)}>
                    {cancelling === item.id ? 'Cancelling…' : 'Confirm cancellation'}
                  </button>
                  <button type="button" disabled={Boolean(cancelling)} onclick={() => { confirming = ''; }}>Keep pipeline</button>
                {:else}
                  <button type="button" disabled={mutating} onclick={() => { confirming = item.id; }}>
                    Cancel pipeline
                  </button>
                {/if}
              {:else if canRun && !item.approval_required && (item.state === 'failure' || item.state === 'cancelled')}
                <button type="button" disabled={mutating} onclick={() => void retry(item)}>
                  {retrying === item.id ? 'Retrying…' : 'Retry pipeline'}
                </button>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {:else if !historyLoading && !historyError}
      <p>{before ? 'No older pipelines are retained.' : 'No pipelines have run yet.'}</p>
    {/if}
    <div class="pool-actions"><button type="button" disabled={historyLoading || mutating} onclick={manualRefresh}>Refresh pipelines</button></div>
    {#if before || older}
      <nav class="pool-actions" aria-label="Pipeline history pages">
        <button type="button" disabled={!before || historyLoading || mutating}
          onclick={() => changeHistory(historyCursors.slice(0, -1))}>Newer pipelines</button>
        <span class="pool-detail">Page {historyCursors.length}</span>
        <button type="button" disabled={!older || historyLoading || mutating}
          onclick={() => { if (older) changeHistory([...historyCursors, older]); }}>Older pipelines</button>
      </nav>
    {/if}
  </div>
</SettingsSection>
