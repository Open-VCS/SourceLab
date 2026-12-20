<script lang="ts">
  import { pipelineScheduleStatusLabels } from '$lib/ci/pipeline-schedule-status';
  import RunnerDispatchNotice from '$lib/ci/RunnerDispatchNotice.svelte';
  import { untrack } from 'svelte';
  import { resolve } from '$app/paths';
  import { fetchBackgroundJobs, type BackgroundJobs, type BackgroundQueue } from '$lib/api/background-jobs';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { mirrorStatusLabel, mirrorStatusOptions } from '$lib/mirror-status';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  initialiseAuth();

  const queues = {
    ci: 'CI pipelines',
    pipeline_schedules: 'Pipeline schedules',
    revision_checks: 'Revision checks',
    merges: 'Merge queue',
    mirrors: 'Repository mirrors',
    webhooks: 'Webhook deliveries',
    issue_email: 'Watched issue email',
  } satisfies Record<BackgroundQueue, string>;

  const emailStatuses = {
    queued: 'Queued', preparing: 'Preparing', acceptance_possible: 'Awaiting relay acknowledgement',
    accepted_by_relay: 'Accepted by relay', cancelled: 'No longer eligible', failed: 'Failed',
    indeterminate: 'Acceptance unknown', expired: 'Expired',
  } as const;

  const pipelineStatuses = {
    queued: 'Queued',
    running: 'Running',
    success: 'Succeeded',
    failure: 'Failed',
    cancelled: 'Cancelled',
  };

  const exactStatusOption = ':exact';

  const queueStatuses: Partial<Record<BackgroundQueue, Record<string, string>>> = {
    ci: pipelineStatuses,
    pipeline_schedules: pipelineScheduleStatusLabels,
    revision_checks: pipelineStatuses,
    merges: {
      queued: 'Queued',
      waiting_checks: 'Waiting for required checks',
      preparing: 'Preparing',
      preparation_expired: 'Preparation expired',
      publishing: 'Publishing',
      merged: 'Merged',
      failed: 'Failed',
      cancelled: 'Cancelled',
      indeterminate: 'Outcome unknown',
    },
    webhooks: {
      queued: 'Queued',
      sending: 'Sending',
      delivered: 'Delivered',
      failed: 'Failed',
    },
  };

  const date = new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
    timeZone: 'UTC',
  });

  let queue = $state<BackgroundQueue>('ci');
  const statusOptions = $derived(queue === 'mirrors' ? mirrorStatusOptions : Object.entries(queueStatuses[queue] ?? {}));
  let searchText = $state('');
  let stateText = $state('');
  let exactStateText = $state('');
  const dueTimeQueue = $derived(queue === 'mirrors' || queue === 'pipeline_schedules');
  const exactStatus = $derived(dueTimeQueue && stateText === exactStatusOption);
  let search = $state('');
  let statusFilter = $state('');
  let cursors = $state(['']);
  const after = $derived(cursors.at(-1) ?? '');
  const actor = $derived(authState.status === 'authenticated' && authState.isAdmin ? authState.user?.id : undefined);
  const viewKey = $derived(JSON.stringify([actor, queue, search, statusFilter, after]));
  let lastResult = $state.raw<{ key: string; snapshot: BackgroundJobs }>();
  const snapshot = $derived(lastResult?.key === viewKey ? lastResult.snapshot : undefined);
  let refresh = $state(0);
  let loading = $state(true);
  let failed = $state(false);
  let accessDenied = $state(false);

  async function load(selected: BackgroundQueue, query: string, status: string, cursor: string, actorID: string, key: string, signal: AbortSignal) {
    const mayDisplay = () => !signal.aborted && authState.status === 'authenticated' &&
      authState.isAdmin && authState.user?.id === actorID;
    loading = true;
    failed = false;
    accessDenied = false;
    try {
      const result = await fetchBackgroundJobs(selected, query, status, cursor, signal);
      if (mayDisplay()) lastResult = { key, snapshot: result };
    } catch (error) {
      if (mayDisplay()) {
        accessDenied = isRequestAccessDenied(error);
        failed = !accessDenied;
        if (accessDenied) lastResult = undefined;
      }
    } finally {
      if (mayDisplay()) loading = false;
    }
  }

  $effect(() => {
    if (!actor) {
      lastResult = undefined;
      accessDenied = false;
      return;
    }
    if (untrack(() => lastResult?.key) !== viewKey) lastResult = undefined;
    const controller = new AbortController();
    void refresh;
    void load(queue, search, statusFilter, after, actor, viewKey, controller.signal);
    return () => controller.abort();
  });

  function applyFilters(event: SubmitEvent) {
    event.preventDefault();
    search = searchText.trim();
    statusFilter = exactStatus ? exactStateText.trim() : stateText;
    cursors = [''];
    refreshCurrentPage();
  }

  function clearFilters() {
    searchText = '';
    stateText = '';
    exactStateText = '';
    search = '';
    statusFilter = '';
    cursors = [''];
  }

  function refreshCurrentPage() {
    refresh += 1;
  }

  function statusLabel(value: string) {
    if (queue === 'mirrors') return mirrorStatusLabel(value);
    return queueStatuses[queue]?.[value] ?? value.replaceAll('_', ' ');
  }

  function timeLabel(value: number) {
    return value > 0 ? `${date.format(new Date(value * 1000))} UTC` : 'Not available';
  }
</script>

<svelte:head>
  <title>Background jobs — SourceLab</title>
</svelte:head>

<section class="background-jobs" aria-labelledby="jobs-heading">
  {#if authState.isAdmin && !accessDenied}
    <a class="runners-link" href={resolve('/admin/runners')}>Back to instance runners</a>
  {/if}
  <header>
    <h1 id="jobs-heading">Background jobs</h1>
    <p>Inspect the current status of SourceLab’s job queues. This page does not retry or cancel jobs.</p>
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can inspect background jobs.</p>
    <a href={resolve('/dashboard')}>Back to dashboard</a>
  {:else if accessDenied}
    <p role="alert">Access to background jobs was denied. Check your session or administrator access.</p>
    <a href={resolve('/dashboard')}>Back to dashboard</a>
  {:else}
    <div class="toolbar">
      <label for="job-queue">Queue</label>
      <select id="job-queue" bind:value={queue} onchange={clearFilters}>
        {#each Object.entries(queues) as [value, label] (value)}
          <option {value}>{label}</option>
        {/each}
      </select>
      <button type="button" disabled={loading} onclick={refreshCurrentPage}>
        Refresh jobs
      </button>
    </div>
    {#if queue !== 'issue_email'}
    <form class="toolbar" aria-label="Filter jobs" onsubmit={applyFilters}>
      <div class="field">
        <label for="job-search">Find a job</label>
        <input id="job-search" type="search" maxlength="255" bind:value={searchText} placeholder="Repository name or exact ID" />
      </div>
      <div class="field">
        <label for="job-state">{queue === 'pipeline_schedules' ? 'Last scheduling result' : 'Status'}</label>
        <select id="job-state" bind:value={stateText}>
          <option value="">All states</option>
          {#each statusOptions as [value, label] (value)}
            <option {value}>{label}</option>
          {/each}
          {#if dueTimeQueue}
            <option value={exactStatusOption}>Enter an exact status code</option>
          {/if}
        </select>
      </div>
      {#if exactStatus}
        <div class="field">
          <label for="job-state-code">Exact status code</label>
          <input id="job-state-code" maxlength="48" bind:value={exactStateText} />
        </div>
      {/if}
      <button type="submit">Apply filters</button>
      {#if search || statusFilter}
        <button type="button" onclick={clearFilters}>Clear filters</button>
      {/if}
    </form>
    {/if}
    {#if loading}
      <p role="status">Loading background jobs…</p>
    {/if}
    {#if failed}
      <p role="alert">Could not load the selected queue page.</p>
      <button class="retry" type="button" onclick={refreshCurrentPage}>Try again</button>
    {/if}
    {#if !loading && snapshot}
      {#if snapshot.instance_read_only && !failed}
        <p role="status">Background jobs are paused in read-only mode. The list shows saved job states.</p>
      {:else if snapshot.scheduling_paused && !failed}
        {#if queue === 'mirrors'}
          <p>New mirror runs are paused by instance policy. Existing runs may still be finishing.</p>
        {:else if queue === 'webhooks'}
          <p>Outbound webhook delivery is paused by instance policy. Events can still queue within existing limits, and requests that already started may finish.</p>
        {:else if queue === 'pipeline_schedules'}
          <p>New scheduled pipelines are paused by instance policy.</p>
        {:else}
          <RunnerDispatchNotice />
        {/if}
      {/if}
      <p role="status">{failed ? 'Showing last successful snapshot, collected ' : 'Collected '}<time datetime={snapshot.sampled_at}>{date.format(new Date(snapshot.sampled_at))} UTC</time>.</p>
      {#if snapshot.email_summary}
        <p>Counts are for retained records only. Relay acceptance is not confirmation of inbox delivery.</p>
        {#if !failed && snapshot.email_summary.paused_reason}<p role="status">{snapshot.email_summary.paused_reason}</p>{/if}
        <dl aria-label="Watched issue email status">
          {#each Object.entries(emailStatuses) as [state, label] (state)}
            <div><dt>{label}</dt><dd>{snapshot.email_summary.counts[state] ?? 0}</dd></div>
          {/each}
          <div><dt>Oldest pending</dt><dd>{snapshot.email_summary.oldest_pending_unix ? timeLabel(snapshot.email_summary.oldest_pending_unix) : 'None'}</dd></div>
        </dl>
      {:else if snapshot.jobs.length === 0}
        <p>{search || statusFilter ? 'No jobs match these filters.' : 'No jobs recorded in this queue.'}</p>
      {:else}
        <p>{dueTimeQueue ? 'Earliest saved schedule appears first.' : 'Newest jobs appear first.'}</p>
        <ul aria-label={queues[queue]}>
          {#each snapshot.jobs as job (job.id)}
            <li>
              <dl>
                <div><dt>{queue === 'pipeline_schedules' ? 'Last scheduling result' : 'Status'}</dt><dd><span class="job-state" data-state={job.state} title={job.state}>{statusLabel(job.state)}</span></dd></div>
                {#if queue === 'pipeline_schedules'}
                  <div><dt>Last scheduling decision</dt><dd>{#if job.last_decision_unix}<time datetime={new Date(job.last_decision_unix * 1000).toISOString()}>{timeLabel(job.last_decision_unix)}</time>{:else}Not recorded{/if}</dd></div>
                {:else}
                  <div><dt>{queue === 'ci' ? 'Pipeline run' : 'Job'}</dt><dd><code>{job.id}</code></dd></div>
                {/if}
                <div><dt>Repository</dt><dd>{#if job.repository}<span title={job.repository_id}>{job.repository}</span>{:else if job.repository_id}<code>{job.repository_id}</code>{:else}Not recorded{/if}</dd></div>
                {#if queue === 'ci' || queue === 'revision_checks'}
                  <div><dt>Runner</dt><dd>{#if job.runner_id}<code>{job.runner_id}</code>{:else}Not assigned{/if}</dd></div>
                {/if}
                {#if queue === 'webhooks' && job.next_attempt_unix !== undefined}
                  <div>
                    <dt>Next attempt</dt>
                    <dd>
                      {#if snapshot.instance_read_only || snapshot.scheduling_paused}
                        Paused
                      {:else if job.next_attempt_unix <= Date.parse(snapshot.sampled_at) / 1000}
                        Eligible for delivery
                      {:else}
                        <time datetime={new Date(job.next_attempt_unix * 1000).toISOString()}>{timeLabel(job.next_attempt_unix)}</time>
                      {/if}
                    </dd>
                  </div>
                {/if}
                <div>
                  <dt>{dueTimeQueue ? 'Next scheduled time' : 'Created'}</dt>
                  <dd>
                    {#if queue === 'pipeline_schedules' && job.schedule_paused}
                      Paused for this repository
                    {:else if queue === 'mirrors' && job.state === 'disabled'}
                      Not scheduled
                    {:else if dueTimeQueue && (snapshot.instance_read_only || snapshot.scheduling_paused)}
                      Paused
                    {:else if queue === 'mirrors' && job.mirror_pause_scope === 'team'}
                      Paused by the owning Team
                    {:else if queue === 'mirrors' && job.mirror_pause_scope === 'repository'}
                      Paused for this repository
                    {:else}
                      {timeLabel(job.time_unix)}
                    {/if}
                  </dd>
                </div>
              </dl>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
    {#if cursors.length > 1 || snapshot?.next_after}
      <nav class="toolbar" aria-label="Background jobs pages">
        <button type="button" disabled={loading || cursors.length === 1} onclick={() => { cursors = cursors.slice(0, -1); }}>Previous page</button>
        <span aria-live="polite">Page {cursors.length}</span>
        <button type="button" disabled={loading || failed || !snapshot?.next_after} onclick={() => {
          if (snapshot?.next_after) cursors = [...cursors, snapshot.next_after];
        }}>Next page</button>
      </nav>
    {/if}
  {/if}
</section>

<style>
  .background-jobs { max-width: 72rem; margin: 0 auto; padding: var(--space-4); display: grid; gap: var(--space-3); }
  .runners-link { justify-self: start; color: var(--color-signal-1); }
  .toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  button, select, input { min-height: 44px; padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); }
  form.toolbar { align-items: end; }
  button.retry { justify-self: start; }
  .field { display: grid; gap: var(--space-1); min-width: 0; max-width: min(100%, 27rem); }
  #job-state { width: 100%; min-width: 0; text-overflow: ellipsis; }
  input { max-width: 100%; }
  .job-state { display: inline-block; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); font-weight: 600; }
  .job-state:is([data-state='failure'], [data-state='failed'], [data-state$='_failed'], [data-state='preparation_expired']) { color: var(--color-status-error); }
  .job-state:is([data-state='queued'], [data-state='running'], [data-state='preparing'], [data-state='publishing'], [data-state='indeterminate'], [data-state='awaiting_resolution'], [data-state='waiting_checks']) { color: var(--color-status-attention); }
  .job-state:is([data-state='success'], [data-state='synced'], [data-state='merged'], [data-state='delivered']) { color: var(--color-signal-1); }
  ul { list-style: none; display: grid; gap: var(--space-2); padding: 0; margin: 0; }
  li { padding: var(--space-3); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); }
  dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr)); gap: var(--space-2); margin: 0; }
  dt { color: var(--color-ink-2); }
  dd { margin: 0; overflow-wrap: anywhere; }
</style>
