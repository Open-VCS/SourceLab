<script lang="ts">
  import { fetchPipelineSchedule, removePipelineSchedule, savePipelineSchedule, type PipelineSchedule } from '$lib/api/ci-schedule';
  import { pipelineScheduleStatusLabels } from '$lib/ci/pipeline-schedule-status';
  import type { RepositoryBranch } from '$lib/api/lore';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { branchName } from '$lib/repositories/branches';

  let { repositoryId, branches }: { repositoryId: string; branches: RepositoryBranch[] } = $props();
  let row = $state<PipelineSchedule | null>(null);
  let selected = $state('');
  let interval = $state<number | undefined>(60);
  let parallel = $state(false);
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
        row = saved;
        selected = saved?.branch_id ?? '';
        interval = saved?.interval_minutes ?? 60;
        parallel = saved?.parallel ?? false;
        loaded = true;
      }
    }).catch((err: unknown) => {
      if (!lifetimeForRepo.signal.aborted) problem = err instanceof Error ? err.message : 'Could not load the pipeline schedule.';
    }).finally(() => {
      if (!lifetimeForRepo.signal.aborted) loading = false;
    });
    return () => lifetimeForRepo.abort();
  });

  function reportMutationFailure(error: unknown, fallback: string) {
    problem = error instanceof Error ? error.message : fallback;
    if (isRequestAccessDenied(error)) {
      // The last known schedule is no longer an authorized view.
      row = null;
      selected = '';
      interval = 60;
      parallel = false;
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
      const next = await savePipelineSchedule(repositoryId, selected, interval, parallel, current.signal);
      if (!current.signal.aborted) { row = next; parallel = next.parallel ?? false; notice = 'Pipeline schedule saved.'; }
    } catch (err) {
      if (!current.signal.aborted) reportMutationFailure(err, 'Could not save the pipeline schedule.');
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
      if (!current.signal.aborted) { row = null; notice = 'Pipeline schedule removed. Existing runs are unchanged.'; }
    } catch (err) {
      if (!current.signal.aborted) reportMutationFailure(err, 'Could not remove the pipeline schedule.');
    } finally {
      if (!current.signal.aborted) busy = false;
    }
  }
</script>

<section class="pool-content" aria-label="Pipeline schedule">
  <p>Run a pipeline from the current verified revision of a protected Lore branch. After downtime, at most one missed run is queued. Schedules never cancel existing runs.</p>
  {#if problem}<p role="alert">{problem}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if loading}
    <p role="status">Loading pipeline schedule…</p>
  {:else if !loaded}
    <button type="button" onclick={() => { version++; }}>Retry loading schedule</button>
  {:else}
    {#if row}
      <p>Next run: <time datetime={new Date(row.next_at * 1000).toISOString()}>{time.format(row.next_at * 1000)}</time></p>
      {#if row.last_result}<p>Last attempt: {pipelineScheduleStatusLabels[row.last_result]}</p>{/if}
    {/if}
    <form onsubmit={save}>
      <label>Scheduled branch <select bind:value={selected} required disabled={busy}>
        <option value="">Choose a protected Lore branch</option>
        {#each branches as branch (branch.id)}<option value={branch.id}>{branchName(branch)}</option>{/each}
      </select></label>
      <label>Interval in minutes <input type="number" min="15" max="10080" step="1" required bind:value={interval} disabled={busy} /></label>
      <label><input type="checkbox" bind:checked={parallel} disabled={busy} aria-describedby="scheduled-parallel-help" /> Run scheduled jobs in parallel</label>
      <p id="scheduled-parallel-help">Requires a version 2 pipeline and compatible repository-scoped shared Docker runners. Deployment approvals still require a manual run.</p>
      <div class="pool-actions">
        <button type="submit" disabled={busy || !selected}>Save schedule</button>
        {#if row}<button type="button" disabled={busy} onclick={remove}>Remove schedule</button>{/if}
        <button type="button" disabled={busy} onclick={() => { version++; }}>Refresh schedule</button>
      </div>
    </form>
  {/if}
</section>
