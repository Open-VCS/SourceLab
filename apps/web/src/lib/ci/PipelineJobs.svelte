<script lang="ts">
  import PipelineJobCache from '$lib/ci/PipelineJobCache.svelte';
  import { fetchPipelineJobDetails, pipelineJobOutputHref, type PipelineJobState, type PipelineApprovalContext } from '$lib/api/ci-pool';

  import { RequestStatusError } from '$lib/api/request';
  import LivePipelineJobLog from '$lib/ci/LivePipelineJobLog.svelte';
  import PipelineJobApproval from '$lib/ci/PipelineJobApproval.svelte';
  import PipelineJobGraph from '$lib/ci/PipelineJobGraph.svelte';

  let { repositoryId, runId, active }: { repositoryId: string; runId: string; active: boolean } = $props();
  let lastVerified = $state.raw<{ repositoryId: string; runId: string; jobs: PipelineJobState[]; approval_context?: PipelineApprovalContext }>();
  const snapshot = $derived(lastVerified?.repositoryId === repositoryId && lastVerified?.runId === runId ? lastVerified : undefined);
  const jobs = $derived(snapshot?.jobs ?? []);
  const approvalContext = $derived(snapshot?.approval_context);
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
        if (!controller.signal.aborted) {
          lastVerified = { repositoryId: repo, runId: id, jobs: result.jobs, approval_context: result.approval_context };
          problem = '';
        }
      } catch (cause) {
        if (!controller.signal.aborted) {
          // A service failure may be temporary. Denial, missing pipelines, and
          // malformed or mismatched responses must not retain protected details.
          if (!(cause instanceof RequestStatusError && cause.status >= 500 && cause.status <= 599)) {
            lastVerified = undefined;
          }
          openLive = null;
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

  let showGraph = $state(false);
</script>

<section class="pool-stack" aria-label="Pipeline jobs">
  {#if problem}
    <p role="alert">{problem}</p>
    {#if snapshot}<p role="status">Showing last verified job status. Job actions are unavailable until refreshed.</p>{/if}
    <button type="button" onclick={() => { refresh++; }}>Retry job status</button>
  {:else if loading}
    <p role="status">Loading jobs…</p>
  {/if}
  {#if snapshot}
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
          <span class="pool-detail">{job.stage_name ?? `Stage ${job.stage + 1}`} · Attempts {job.attempts}<PipelineJobCache enabled={job.cache_enabled} /></span>
          {#if job.needs?.length}<span class="pool-detail">Needs {job.needs.join(', ')}</span>{/if}
          {#if !problem && approvalContext && job.requires_approval}
            <PipelineJobApproval {repositoryId} {runId} {job} context={approvalContext} onChange={() => { refresh++; }} />
          {/if}
          {#if !problem && (job.log_available || job.artifact_available || job.live_log_available)}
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
          {#if !problem && job.live_log_available && openLive === job.name}
            <LivePipelineJobLog {repositoryId} {runId} name={job.name} />
          {/if}
        </li>
      {/each}
    </ol>
    {#if !problem}<button type="button" onclick={() => { refresh++; }}>Refresh job status</button>{/if}
  {/if}
</section>
