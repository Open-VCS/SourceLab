<script lang="ts">
  import { fetchPipelineLiveJobLog } from '$lib/api/ci-pool';

  let { repositoryId, runId, name }: { repositoryId: string; runId: string; name: string } = $props();
  let text = $state('');
  let problem = $state('');
  let loading = $state(true);

  $effect(() => {
    const repo = repositoryId;
    const run = runId;
    const job = name;
    const controller = new AbortController();
    let busy = false;
    text = '';
    problem = '';
    loading = true;
    async function update() {
      if (busy || controller.signal.aborted || document.hidden) return;
      busy = true;
      try {
        const next = await fetchPipelineLiveJobLog(repo, run, job, controller.signal);
        if (!controller.signal.aborted) { text = next; problem = ''; }
      } catch (cause) {
        if (!controller.signal.aborted) {
          text = '';
          problem = cause instanceof Error ? cause.message : 'Could not read the live job log.';
        }
      } finally {
        busy = false;
        if (!controller.signal.aborted) loading = false;
      }
    }
    void update();
    const timer = window.setInterval(() => { void update(); }, 4000);
    return () => { window.clearInterval(timer); controller.abort(); };
  });
</script>

{#if loading}
  <p role="status">Loading live log…</p>
{:else if problem}
  <p role="status">{problem}</p>
{:else}
  <section aria-label={`${name} live log`}>
    <pre class="live-job-log">{text}</pre>
  </section>
{/if}

<style>
  .live-job-log {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-block-size: 20rem;
    overflow: auto;
  }
</style>
