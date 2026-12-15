<script lang="ts">
  import { fetchPipelineJobDetails, pipelineJobOutputHref, type PipelineJobState, type PipelineApprovalContext } from '$lib/api/ci-pool';

  import LivePipelineJobLog from '$lib/ci/LivePipelineJobLog.svelte';
  import PipelineJobApproval from '$lib/ci/PipelineJobApproval.svelte';

  let { repositoryId, runId, active }: { repositoryId: string; runId: string; active: boolean } = $props();
  let jobs = $state<PipelineJobState[]>([]);
  let approvalContext = $state<PipelineApprovalContext>();
  let problem = $state('');
  let loading = $state(true);
  let refresh = $state(0);
  let openLive = $state<string | null>(null);
  const labels = { queued: 'Queued', awaiting_approval: 'Awaiting approval', running: 'Running', passed: 'Passed', failed: 'Failed', skipped: 'Skipped', cancelled: 'Cancelled' };

  $effect(() => {
    const repo = repositoryId;
    const id = runId;
    const shouldRefresh = active;
    void refresh;
    const controller = new AbortController();
    let busy = false;
    async function reload() {
      if (busy || controller.signal.aborted) return;
      busy = true;
      try {
        const result = await fetchPipelineJobDetails(repo, id, controller.signal);
        if (!controller.signal.aborted) { jobs = result.jobs; approvalContext = result.approval_context; problem = ''; }
      } catch (cause) {
        if (!controller.signal.aborted) {
          jobs = [];
          problem = cause instanceof Error ? cause.message : 'Could not load pipeline jobs.';
        }
      } finally {
        busy = false;
        if (!controller.signal.aborted) loading = false;
      }
    }
    void reload();
    const timer = shouldRefresh ? window.setInterval(() => {
      if (!document.hidden) void reload();
    }, 7000) : undefined;
    return () => { if (timer !== undefined) window.clearInterval(timer); controller.abort(); };
  });

  import PipelineJobGraph from '$lib/ci/PipelineJobGraph.svelte';

  let showGraph = $state(false);
</script>

<section class="pool-stack" aria-label="Pipeline jobs">
  {#if loading}
    <p role="status">Loading jobs…</p>
  {:else if problem}
    <p role="alert">{problem}</p>
    <button type="button" onclick={() => { refresh++; }}>Retry job status</button>
  {:else}
    <div class="pool-actions">
      <button type="button" aria-expanded={showGraph} onclick={() => { showGraph = !showGraph; }}>
        {showGraph ? 'Hide dependency graph' : 'View dependency graph'}
      </button>
    </div>
    {#if showGraph}<PipelineJobGraph {jobs} {labels} />{/if}
    <ol>
      {#each jobs as job (job.name)}
        <li class="pool-stack">
          <strong>{job.name} · {labels[job.state]}</strong>
          <span class="pool-detail">{job.stage_name ?? `Stage ${job.stage + 1}`} · Attempts {job.attempts}</span>
          {#if job.needs?.length}<span class="pool-detail">Needs {job.needs.join(', ')}</span>{/if}
          {#if approvalContext && job.requires_approval}
            <PipelineJobApproval {repositoryId} {runId} {job} context={approvalContext} onChange={() => { refresh++; }} />
          {/if}
          {#if job.log_available || job.artifact_available || job.live_log_available}
            <div class="pool-actions">
              {#if job.live_log_available}
                <button type="button" aria-expanded={openLive === job.name} onclick={() => { openLive = openLive === job.name ? null : job.name; }}>
                  {openLive === job.name ? 'Hide live log' : 'View live log'}
                </button>
              {/if}
              {#if job.log_available}<a href={pipelineJobOutputHref(repositoryId, runId, job.name, 'log')} target="_blank" rel="noopener noreferrer">Open log</a>{/if}
              {#if job.artifact_available}<a href={pipelineJobOutputHref(repositoryId, runId, job.name, 'artifact')} download>Download artifacts</a>{/if}
            </div>
          {/if}
          {#if job.live_log_available && openLive === job.name}
            <LivePipelineJobLog {repositoryId} {runId} name={job.name} />
          {/if}
        </li>
      {/each}
    </ol>
    <button type="button" onclick={() => { refresh++; }}>Refresh job status</button>
  {/if}
</section>
