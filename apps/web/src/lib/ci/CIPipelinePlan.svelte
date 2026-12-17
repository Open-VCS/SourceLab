<script lang="ts">
  import PipelineJobCache from '$lib/ci/PipelineJobCache.svelte';
  import { onDestroy } from 'svelte';
  import { getCIPipelinePlan, type CIPipelinePlan } from '$lib/api/ci-pipeline-plan';

  let { repositoryId, branchId, revision, onPreview }: {
    repositoryId: string; branchId: string; revision: string;
    onPreview?: (plan: CIPipelinePlan | undefined) => void;
  } = $props();
  const controller = new AbortController();
  onDestroy(() => controller.abort());
  let plan = $state<CIPipelinePlan>();
  let loading = $state(false);
  let error = $state('');
  const stages = $derived.by(() => {
    const groups = new Map<string, CIPipelinePlan['jobs']>();
    for (const job of plan?.jobs ?? []) {
      const name = job.stage || 'Pipeline';
      const jobs = groups.get(name);
      if (jobs) jobs.push(job);
      else groups.set(name, [job]);
    }
    return groups;
  });

  async function load() {
    if (loading) return;
    loading = true;
    error = '';
    try {
      const result = await getCIPipelinePlan(repositoryId, branchId, revision, controller.signal);
      if (!controller.signal.aborted) { plan = result; onPreview?.(result); }
    } catch (cause) {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not validate the pipeline definition.';
    } finally {
      if (!controller.signal.aborted) loading = false;
    }
  }
</script>

<section class="pool-stack" aria-label="Pipeline plan">
  {#if !plan}
    <div class="pool-actions">
      <button type="button" disabled={loading} onclick={() => void load()}>
        {loading ? 'Validating…' : error ? 'Retry validation' : 'Preview pipeline plan'}
      </button>
    </div>
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if plan}
    <p role="status">Pipeline definition v{plan.version} is valid. Nothing was queued or run.</p>
    <ol aria-label="Pipeline stages">
      {#each stages as [stage, jobs] (stage)}
        <li>
          <strong>{stage}</strong>
          <ol aria-label={`${stage} jobs`}>
            {#each jobs as job (job.name)}
              <li>
                {job.name || 'Run'} · {job.step_count} {job.step_count === 1 ? 'step' : 'steps'}
                <PipelineJobCache enabled={job.cache_enabled} />
                {#if job.needs.length}<span> · Needs {job.needs.join(', ')}</span>{/if}
                {#if job.requires_approval}<span> · Requires deployment approval</span>{/if}
              </li>
            {/each}
          </ol>
        </li>
      {/each}
    </ol>
    <button type="button" onclick={() => { plan = undefined; onPreview?.(undefined); }}>Hide pipeline plan</button>
  {/if}
</section>
