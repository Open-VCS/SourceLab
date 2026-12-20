<script lang="ts">
  import { fetchReadiness } from '$lib/api/client';
  import type { ReadinessResponse } from '$lib/api/health';
  import { onDestroy } from 'svelte';

  let result = $state<ReadinessResponse>();
  let phase = $state<'idle' | 'checking' | 'checked' | 'unavailable'>('idle');
  let checkedAt = $state<Date>();
  let request: AbortController | undefined;
  const clock = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium' });
  const components = [{ name: 'database', label: 'Database' }, { name: 'lore', label: 'Native Lore server' }] as const;

  async function check() {
    if (phase === 'checking') return;
    const controller = new AbortController();
    request = controller;
    phase = 'checking';
    result = undefined;
    checkedAt = undefined;
    try {
      const response = await fetchReadiness(controller.signal);
      if (controller.signal.aborted) return;
      result = response;
      checkedAt = new Date();
      phase = 'checked';
    } catch {
      if (!controller.signal.aborted) phase = 'unavailable';
    }
  }
  onDestroy(() => request?.abort());
</script>

<section class="readiness" aria-labelledby="readiness-heading">
  <h2 id="readiness-heading">Service readiness</h2>
  <p>Check whether SourceLab can accept traffic now. This does not test runners, mirrors or backups.</p>
  <div role="status">
    {#if phase === 'idle'}
      Not checked yet.
    {:else if phase === 'checking'}
      Checking readiness…
    {:else if phase === 'unavailable'}
      Could not verify readiness. Try again.
    {:else if result && checkedAt}
      <strong>{result.status === 'healthy' ? 'Ready at last check' : 'Not ready at last check'}</strong>
      <span>Result received <time datetime={checkedAt.toISOString()}>{clock.format(checkedAt)}</time>.</span>
      <dl>
        {#each components as component (component.name)}
          {@const status = result.components.find((entry) => entry.name === component.name)?.status}
          <div><dt>{component.label}</dt><dd>{status === 'ready' ? 'Ready' : status === 'not_ready' ? 'Not ready' : 'Not reported'}</dd></div>
        {/each}
      </dl>
    {/if}
  </div>
  <button type="button" aria-disabled={phase === 'checking' || undefined} onclick={() => void check()}>{phase === 'idle' ? 'Check readiness' : 'Check again'}</button>
</section>

<style>
  .readiness { display: grid; gap: var(--space-3); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  h2, p, dl, dd { margin: 0; }
  h2 { font-size: 1.08rem; }
  p, span, dt { color: var(--color-ink-2); }
  [role='status'], dl { display: grid; gap: var(--space-2); }
  dl > div { display: flex; gap: var(--space-3); align-items: baseline; }
  button { justify-self: start; min-height: 44px; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; }
  button[aria-disabled='true'] { cursor: wait; }
</style>
