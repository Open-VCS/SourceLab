<script lang="ts">
  import { changeRunnerJob, listRunnerJobs, runnerJobOutputUrl, type RunnerJob } from '$lib/api/ci-runners';

  import WindowsRunnerQueue from './WindowsRunnerQueue.svelte';

  let { repoId, runnerId, windowsBranchId }: { repoId: string; runnerId: string; windowsBranchId?: string } = $props();
  let jobs = $state<RunnerJob[]>([]);
  let loading = $state(true);
  let error = $state('');
  let busy = $state(false);
  let confirming = $state('');
  let version = 0;
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'short', timeStyle: 'short' });

  async function refresh(repo: string, runner: string, signal?: AbortSignal) {
    const current = ++version;
    loading = true;
    error = '';
    try {
      const rows = await listRunnerJobs({ repositoryId: repo, runnerId: runner, signal });
      if (version === current) jobs = rows;
    } catch (e) {
      if (version === current) error = e instanceof Error ? e.message : 'Could not load runner jobs.';
    } finally {
      if (version === current) loading = false;
    }
  }

  $effect(() => {
    const repo = repoId;
    const runner = runnerId;
    const controller = new AbortController();
    queueMicrotask(() => {
      if (!controller.signal.aborted) void refresh(repo, runner, controller.signal);
    });
    return () => {
      version++;
      controller.abort();
    };
  });

  async function mutate(job: RunnerJob) {
    if (busy || loading || confirming !== job.id) return;
    const repo = repoId;
    const runner = runnerId;
    const current = version;
    busy = true;
    error = '';
    try {
      await changeRunnerJob({ repositoryId: repo, runnerId: runner, jobId: job.id, action: job.finished_at ? 'retry' : 'cancel' });
      if (version !== current) return;
      confirming = '';
      await refresh(repo, runner);
    } catch (e) {
      if (version === current) error = e instanceof Error ? e.message : 'Could not change runner job.';
    } finally {
      busy = false;
    }
  }
</script>

<div class="jobs">
  {#if windowsBranchId}
    <WindowsRunnerQueue {repoId} {runnerId} branchId={windowsBranchId} onqueued={() => refresh(repoId, runnerId)} />
  {/if}
  <button class="button" type="button" disabled={loading || busy} onclick={() => void refresh(repoId, runnerId)}>Refresh jobs</button>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if loading}<p role="status">Loading jobs…</p>
  {:else if jobs.length === 0}<p>No jobs for this registration.</p>{/if}
  {#if jobs.length > 0}
    <ul aria-label="Recent runner jobs">
      {#each jobs as job (job.id)}
        <li>
          <span><code title={job.revision}>{job.revision.slice(0, 12)}</code> · {job.state} · {date.format(new Date(job.created_at * 1000))}
            {#if job.pull_request_id} · Pull request pin{/if}
            {#if job.attempts > 0} · {job.attempts} {job.attempts === 1 ? 'assignment' : 'assignments'}{/if}
          </span>
          {#if job.log_available}<a href={runnerJobOutputUrl({ repositoryId: repoId, runnerId, jobId: job.id, kind: 'log' })} target="_blank" rel="noopener noreferrer">View build log</a>{/if}
          {#if job.artifact_available}<a href={runnerJobOutputUrl({ repositoryId: repoId, runnerId, jobId: job.id, kind: 'artifact' })} download>Download artifacts</a>{/if}
          {#if confirming === job.id}
            <span>{job.finished_at ? 'Retry here resets the revision check to pending.' : 'Cancel will stop accepting results from the current assignment.'}</span>
            <button class="button" type="button" disabled={busy || loading} onclick={() => void mutate(job)}>Confirm {job.finished_at ? 'retry' : 'cancel'}</button>
            <button class="button" type="button" disabled={busy || loading} onclick={() => { confirming = ''; }}>Go back</button>
          {:else}
            <button class="button" type="button" disabled={busy || loading} onclick={() => { confirming = job.id; }}>{job.finished_at ? 'Retry' : 'Cancel'} job</button>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .jobs { flex-basis: 100%; padding: var(--space-2); min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); }
  p { margin-block: var(--space-2); }
  p[role='alert'] { color: var(--color-status-error); }
  li { display: flex; gap: var(--space-2); flex-wrap: wrap; align-items: baseline; padding-block: var(--space-1); overflow-wrap: anywhere; }
</style>
