<script lang="ts">
  import PipelineJobCache from '$lib/ci/PipelineJobCache.svelte';
  import type { PipelineJobState } from '$lib/api/ci-pool';

  let { jobs, labels }: {
    jobs: PipelineJobState[];
    labels: Record<PipelineJobState['state'], string>;
  } = $props();
  let selection = $state<string>();
  const selected = $derived(jobs.find((job) => job.name === selection) ?? jobs[0]);
  const stages = $derived.by(() => {
    const groups = new Map<number, PipelineJobState[]>();
    for (const job of jobs) {
      const group = groups.get(job.stage);
      if (group) group.push(job);
      else groups.set(job.stage, [job]);
    }
    return [...groups].sort(([left], [right]) => left - right);
  });

  function dependsOn(job: PipelineJobState, predecessor: PipelineJobState) {
    return predecessor.stage < job.stage || job.needs?.includes(predecessor.name) === true;
  }

  const predecessors = $derived(selected ? jobs.filter((job) => dependsOn(selected, job)) : []);
  const successors = $derived(selected ? jobs.filter((job) => dependsOn(job, selected)) : []);
</script>

<section class="pool-stack" aria-label="Job dependency graph">
  <p class="pool-detail">Earlier stages must pass before later stages can run. Select a job to see its dependencies.</p>
  <ol class="graph" aria-label="Execution stages">
    {#each stages as [stage, stageJobs] (stage)}
      <li class="pool-card graph-stage">
        <strong>{stageJobs[0]?.stage_name ?? `Stage ${stage + 1}`}</strong>
        {#each stageJobs as job (job.name)}
          <button type="button" aria-pressed={selected?.name === job.name} onclick={() => { selection = job.name; }}>
            {job.name} <span class="pool-detail">· {labels[job.state]}<PipelineJobCache enabled={job.cache_enabled} /></span>
          </button>
        {/each}
      </li>
    {/each}
  </ol>
  {#if selected}
    <div class="pool-card pool-stack" aria-live="polite">
      <strong>{selected.name} dependencies</strong>
      <p>Depends on: {predecessors.length ? predecessors.map((job) => job.name).join(', ') : 'None'}</p>
      <p>Required by: {successors.length ? successors.map((job) => job.name).join(', ') : 'None'}</p>
    </div>
  {/if}
</section>

<style>
  .graph {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--space-3);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .graph-stage {
    flex: 1 1 10rem;
    justify-content: stretch;
    align-items: stretch;
  }

  button { text-align: start; overflow-wrap: anywhere; }
  button[aria-pressed='true'] { border-color: var(--color-signal-1); }
</style>
