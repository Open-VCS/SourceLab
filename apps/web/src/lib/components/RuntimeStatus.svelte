<script lang="ts">
  import { fetchHealth, fetchReadiness } from '$lib/api/client';

  type RuntimeState = 'loading' | 'healthy' | 'degraded' | 'unavailable';

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let runtimeState: RuntimeState = $state('loading');
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let message = $state('Contacting the SourceLab runtime.');
  let started = false;

  const refresh = async (): Promise<void> => {
    runtimeState = 'loading';
    message = 'Contacting the SourceLab runtime.';
    try {
      const [, readiness] = await Promise.all([fetchHealth(), fetchReadiness()]);
      runtimeState = readiness.status === 'healthy' ? 'healthy' : 'degraded';
      message = readiness.status === 'healthy' ? 'All systems operational.' : 'Some dependencies need attention.';
    } catch (error: unknown) {
      runtimeState = 'unavailable';
      message = error instanceof Error ? error.message : 'The runtime returned an invalid response.';
    }
  };

  $effect(() => {
    if (!started) {
      started = true;
      void refresh();
    }
  });
</script>

<section class="runtime-status" aria-labelledby="runtime-status-title">
  <div class="runtime-status__heading">
    <span class:healthy={runtimeState === 'healthy'} class:degraded={runtimeState === 'degraded'} class:unavailable={runtimeState === 'unavailable'} class="runtime-status__indicator" aria-hidden="true"></span>
    <h2 id="runtime-status-title">Runtime status</h2>
  </div>
  <div class="runtime-status__body" role="status" aria-live="polite">
    <strong>{runtimeState === 'loading' ? 'Checking runtime' : runtimeState === 'healthy' ? 'Runtime ready' : runtimeState === 'degraded' ? 'Runtime degraded' : 'Runtime unavailable'}</strong>
    <span>{message}</span>
  </div>
  <button type="button" onclick={() => void refresh()} disabled={runtimeState === 'loading'}>{runtimeState === 'loading' ? 'Checking…' : 'Retry'}</button>
</section>

<style>
  .runtime-status { display: grid; gap: var(--space-3); padding: var(--space-5); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .runtime-status__heading, .runtime-status__body { display: flex; align-items: center; gap: var(--space-2); }
  .runtime-status__heading h2 { margin: 0; font: 600 var(--type-body) var(--font-ui); }
  .runtime-status__indicator { width: var(--space-2); height: var(--space-2); border-radius: var(--radius-pill); background: var(--color-status-attention); }
  .runtime-status__indicator.healthy { background: var(--color-signal-1); }
  .runtime-status__indicator.degraded { background: var(--color-status-attention); }
  .runtime-status__indicator.unavailable { background: var(--color-status-error); }
  .runtime-status__body { align-items: baseline; flex-wrap: wrap; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .runtime-status__body strong { color: var(--color-ink-1); }
  button { justify-self: start; min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: transparent; cursor: pointer; }
  button:disabled { color: var(--color-ink-disabled); cursor: wait; }
</style>
