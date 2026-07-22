<script lang="ts">
  import { onMount } from 'svelte';
  import { fetchHealth, fetchReadiness } from '$lib/api/client';
  import type { HealthResponse, ReadinessResponse } from '$lib/api/health';

  type ServiceState = 'pending' | 'healthy' | 'failed';

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let health: HealthResponse | undefined;
  let readiness: ReadinessResponse | undefined;
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let state: ServiceState = 'pending';
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let failure: string | undefined;

  const refreshStatus = async (): Promise<void> => {
    state = 'pending';
    failure = undefined;
    try {
      const [healthResponse, readinessResponse] = await Promise.all([fetchHealth(), fetchReadiness()]);
      health = healthResponse;
      readiness = readinessResponse;
      state = readiness.status === 'healthy' ? 'healthy' : 'failed';
    } catch (error: unknown) {
      state = 'failed';
      failure = error instanceof Error ? error.message : 'The API returned an invalid response.';
    }
  };

  onMount(() => {
    void refreshStatus();
  });
</script>

<svelte:head>
  <title>SourceLab — runtime readiness</title>
  <meta name="description" content="SourceLab operational developer workspace." />
</svelte:head>

<div class="shell">
  <header class="topbar">
    <a class="wordmark" href="/" aria-label="SourceLab home">
      <svg class="mark" viewBox="0 0 28 28" aria-hidden="true">
        <path d="M4 6h20M4 14h13M4 22h20" />
        <path class="mark-accent" d="M20 10v8" />
      </svg>
      <span>SourceLab</span>
    </a>
    <span class="environment"><span class="environment-dot"></span> local workspace</span>
  </header>

  <section class="hero" aria-labelledby="page-title">
    <div class="hero-copy">
      <p class="eyebrow">Stage 0 / runtime foundation</p>
      <h1 id="page-title">A clear surface for source work.</h1>
      <p class="lede">
        SourceLab brings repository context, collaboration, and delivery into one focused workspace.
        This foundation is checking the runtime before the forge takes shape.
      </p>
      <a class="text-link" href="https://github.com" rel="noreferrer">Read the project direction <span aria-hidden="true">→</span></a>
    </div>

    <div class="hero-status" aria-label="SourceLab runtime status">
      <div class="status-heading">
        <span class:healthy={state === 'healthy'} class:failed={state === 'failed'} class:pending={state === 'pending'} class="status-dot"></span>
        <span class="status-label">{state === 'healthy' ? 'Runtime ready' : state === 'failed' ? 'Runtime unavailable' : 'Checking runtime'}</span>
      </div>
      <p class="status-value">{state === 'healthy' ? 'All systems operational' : state === 'failed' ? 'Action required' : 'Contacting localhost:8080'}</p>
      <button class="refresh" type="button" onclick={refreshStatus} disabled={state === 'pending'}>Refresh status</button>
    </div>
  </section>

  <section class="readiness" aria-labelledby="readiness-title">
    <div class="section-heading">
      <div>
        <p class="eyebrow">Service contract</p>
        <h2 id="readiness-title">Readiness checks</h2>
      </div>
      <span class="contract-version">HTTP / v0</span>
    </div>

    <div class="check-grid">
      <article class="check-card">
        <div class="card-topline"><span>Health</span><code>/health</code></div>
        <p>Confirms the SourceLab process is responding to requests.</p>
        <div class="card-state" class:state-ok={health !== undefined} class:state-error={failure !== undefined}>
          <span class="state-icon" aria-hidden="true"></span>
          <span>{health?.status ?? (failure ? 'Unavailable' : 'Pending')}</span>
        </div>
      </article>
      <article class="check-card">
        <div class="card-topline"><span>Readiness</span><code>/ready</code></div>
        <p>Confirms dependencies are available for workspace requests.</p>
        <div class="card-state" class:state-ok={readiness?.status === 'healthy'} class:state-error={readiness?.status === 'unhealthy' || failure !== undefined}>
          <span class="state-icon" aria-hidden="true"></span>
          <span>{readiness?.status ?? (failure ? 'Unavailable' : 'Pending')}</span>
        </div>
      </article>
    </div>

    {#if failure}
      <p class="error-message" role="alert">{failure}</p>
    {/if}
  </section>

  <footer class="footer"><span>SourceLab</span><span>Native + self-managed by design</span></footer>
</div>
