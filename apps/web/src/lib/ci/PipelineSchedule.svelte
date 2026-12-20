<script lang="ts">
  import { fetchPipelineSchedule, removePipelineSchedule, savePipelineSchedule, setPipelineSchedulePaused, type PipelineSchedule } from '$lib/api/ci-schedule';
  import { pipelineScheduleStatusLabels } from '$lib/ci/pipeline-schedule-status';
  import type { RepositoryBranch } from '$lib/api/lore';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { branchName } from '$lib/repositories/branches';

  let { repositoryId, branches }: { repositoryId: string; branches: RepositoryBranch[] } = $props();
  let row = $state<PipelineSchedule | null>(null);
  let selected = $state('');
  let interval = $state<number | undefined>(60);
  let parallel = $state(false);
  let cache = $state(false);
  let loading = $state(true);
  let loaded = $state(false);
  let busy = $state(false);
  let problem = $state('');
  let notice = $state('');
  let version = $state(0);
  let lifetime: AbortController | undefined;
  const time = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

  $effect(() => {
    const repo = repositoryId;
    void version;
    const lifetimeForRepo = new AbortController();
    lifetime = lifetimeForRepo;
    row = null;
    problem = '';
    notice = '';
    busy = false;
    loading = true;
    loaded = false;
    void fetchPipelineSchedule(repo, lifetimeForRepo.signal).then((saved) => {
      if (!lifetimeForRepo.signal.aborted) {
        loadSchedule(saved);
        loaded = true;
      }
    }).catch((err: unknown) => {
      if (!lifetimeForRepo.signal.aborted) problem = err instanceof Error ? err.message : 'Could not load the pipeline schedule.';
    }).finally(() => {
      if (!lifetimeForRepo.signal.aborted) loading = false;
    });
    return () => lifetimeForRepo.abort();
  });

  function loadSchedule(saved: PipelineSchedule | null) {
    row = saved;
    selected = saved?.branch_id ?? '';
    interval = saved?.interval_minutes ?? 60;
    parallel = saved?.parallel ?? false;
    cache = saved?.cache ?? false;
  }

  function reportMutationFailure(error: unknown, fallback: string) {
    problem = error instanceof Error ? error.message : fallback;
    if (isRequestAccessDenied(error)) {
      // The last known schedule is no longer an authorized view.
      loadSchedule(null);
      loaded = false;
    }
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const current = lifetime;
    if (!current || !loaded || busy || !selected || interval === undefined) return;
    busy = true;
    problem = ''; notice = '';
    try {
      const next = await savePipelineSchedule(repositoryId, selected, interval, { parallel, cache }, current.signal);
      if (!current.signal.aborted) { loadSchedule(next); notice = 'Pipeline schedule saved.'; }
    } catch (err) {
      if (!current.signal.aborted) reportMutationFailure(err, 'Could not save the pipeline schedule.');
    } finally {
      if (!current.signal.aborted) busy = false;
    }
  }

  async function togglePause() {
    const current = lifetime;
    if (!current || !loaded || busy || !row) return;
    const paused = !row.paused;
    busy = true;
    problem = ''; notice = '';
    try {
      const next = await setPipelineSchedulePaused(repositoryId, paused, current.signal);
      if (!current.signal.aborted) {
        row = next;
        notice = paused
          ? 'Pipeline schedule paused. Existing runs are unchanged.'
          : next.instance_paused
            ? 'Repository schedule resumed. Instance policy still pauses new scheduled runs.'
            : 'Pipeline schedule resumed.';
      }
    } catch (err) {
      if (!current.signal.aborted) reportMutationFailure(err, 'Could not change the pipeline schedule pause state.');
    } finally {
      if (!current.signal.aborted) busy = false;
    }
  }

  async function remove() {
    const current = lifetime;
    if (!current || !loaded || busy || !row) return;
    busy = true;
    problem = ''; notice = '';
    try {
      await removePipelineSchedule(repositoryId, current.signal);
      if (!current.signal.aborted) { loadSchedule(null); notice = 'Pipeline schedule removed. Existing runs are unchanged.'; }
    } catch (err) {
      if (!current.signal.aborted) reportMutationFailure(err, 'Could not remove the pipeline schedule.');
    } finally {
      if (!current.signal.aborted) busy = false;
    }
  }
</script>

<section class="pool-content" aria-label="Pipeline schedule">
  <p>Run a pipeline from the current verified revision of a protected Lore branch. While active, at most one missed run is queued after downtime. Schedules never cancel existing runs.</p>
  {#if problem}<p role="alert">{problem}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if loading}
    <p role="status">Loading pipeline schedule…</p>
  {:else if !loaded}
    <button type="button" onclick={() => { version++; }}>Retry loading schedule</button>
  {:else}
    {#if row}
      {#if row.paused}
        <p>Schedule paused for this repository.</p>
      {/if}
      {#if row.instance_paused}
        <p>Instance policy pauses new scheduled runs. Existing runs are unchanged.</p>
      {/if}
      {#if !row.paused && !row.instance_paused}
        <p>Next run: <time datetime={new Date(row.next_at * 1000).toISOString()}>{time.format(row.next_at * 1000)}</time></p>
      {/if}
      {#if row.last_result}<p>Last attempt: {pipelineScheduleStatusLabels[row.last_result]}</p>{/if}
    {/if}
    <form onsubmit={save}>
      <label>Scheduled branch <select bind:value={selected} onchange={() => { cache = false; }} required disabled={busy}>
        <option value="">Choose a protected Lore branch</option>
        {#each branches as branch (branch.id)}<option value={branch.id}>{branchName(branch)}</option>{/each}
      </select></label>
      <label>Interval in minutes <input type="number" min="15" max="10080" step="1" required bind:value={interval} disabled={busy} /></label>
      <label><input type="checkbox" bind:checked={parallel} onchange={(event) => { if (!event.currentTarget.checked) cache = false; }} disabled={busy} aria-describedby="scheduled-parallel-help" /> Run scheduled jobs in parallel</label>
      <p id="scheduled-parallel-help">Use version 2 for parallel jobs or version 3 with caches. Both require a shared Docker runner registered to this repository. Deployment approvals require a manual run.</p>
      <label><input type="checkbox" bind:checked={cache} disabled={busy || !parallel} aria-describedby="scheduled-cache-help" /> Use version 3 job caches</label>
      <p id="scheduled-cache-help">Requires parallel jobs, a cache-enabled runner and a <code>cache_key</code> in the pipeline. Managed CI/CD variables and job output are not supported.</p>
      <div class="pool-actions">
        <button type="submit" disabled={busy || !selected}>Save schedule</button>
        {#if row}
          <button type="button" aria-disabled={busy} onclick={togglePause}>{row.paused ? 'Resume schedule' : 'Pause schedule'}</button>
          <button type="button" disabled={busy} onclick={remove}>Remove schedule</button>
        {/if}
        <button type="button" disabled={busy} onclick={() => { version++; }}>Refresh schedule</button>
      </div>
    </form>
  {/if}
</section>
