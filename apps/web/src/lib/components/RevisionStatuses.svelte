<script lang="ts">
  import { untrack } from 'svelte';
  import { fetchRevisionStatuses, type RevisionStatus } from '$lib/api/revision-status';

  let { repoId, revision, title = 'Revision statuses', onRefreshed }: { repoId: string; revision: string; title?: string; onRefreshed?: () => void } = $props();
  let items = $state<RevisionStatus[]>([]);
  let error = $state('');
  let loading = $state(true);
  let applied = $state('');
  let sequence = 0;
  let controller: AbortController | undefined;
  const labels: Record<RevisionStatus['state'], string> = {
    pending: 'Pending', running: 'Running', success: 'Passed', failure: 'Failed', cancelled: 'Cancelled',
  };
  const current = $derived(applied === `${repoId}:${revision}`);

  async function load(id: string, pin: string, explicitRefresh = false) {
    if (!/^[0-9a-f]{64}$/i.test(pin)) return;
    const epoch = ++sequence;
    controller?.abort();
    controller = new AbortController();
    loading = true;
    error = '';
    try {
      const result = await fetchRevisionStatuses(id, pin, controller.signal);
      if (epoch !== sequence) return;
      applied = `${id}:${pin}`;
      items = result.items;
      if (explicitRefresh) onRefreshed?.();
    } catch (cause) {
      if (epoch === sequence) error = cause instanceof Error ? cause.message : 'Could not load revision statuses.';
    } finally {
      if (epoch === sequence) loading = false;
    }
  }

  function refresh(): void {
    if (!loading) void load(repoId, revision, true);
  }

  $effect(() => {
    const id = repoId, pin = revision;
    applied = '';
    items = [];
    untrack(() => void load(id, pin));
    return () => { sequence++; controller?.abort(); };
  });
</script>

<section class="checks" aria-label={title} aria-busy={loading}>
  <div class="heading">
    <h2>{title}</h2>
    <code title={revision}>{revision.slice(0, 12)}</code>
    <button type="button" aria-label="Refresh revision statuses" aria-disabled={loading || undefined} onclick={refresh}>Refresh</button>
  </div>
  {#if error}
    <p role="status">{error}</p>
  {:else if loading && !current}
    <p role="status">Loading revision statuses…</p>
  {:else if current && items.length}
    <ul>
      {#each items as item (item.context)}
        <li>
          <div><strong>{item.context}</strong><span class={item.state}>{labels[item.state]}</span></div>
          {#if item.service_identity_name}<p>Reported by {item.service_identity_name}</p>{/if}
          {#if item.description}<p>{item.description}</p>{/if}
          {#if item.target_url}
            <a href={item.target_url} target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">Build details <span class="sr-only">for {item.context}</span></a>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if current}
    <p>No external status reports for this revision.</p>
  {/if}
</section>

<style>
  .checks { min-width: 0; padding: var(--space-3); margin-block: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .heading, li div { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-2); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  code { color: var(--color-ink-2); font: var(--type-meta) var(--font-mono); }
  button {
    margin-inline-start: auto; min-height: 36px; padding: var(--space-1) var(--space-3);
    border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control);
    color: var(--color-ink-1); background: var(--color-surface-2);
    font: 650 var(--type-meta) var(--font-ui); cursor: pointer;
  }
  button:not([aria-disabled='true']):hover { background: var(--color-surface-3); }
  @media (max-width: 640px) { button { min-height: 44px; } }
  button[aria-disabled='true'] { opacity: .6; cursor: wait; }
  ul { list-style: none; padding: 0; margin: var(--space-2) 0 0; }
  li { border-top: var(--border-width) solid var(--color-line-1); padding-block: var(--space-2); overflow-wrap: anywhere; }
  li span:not(.sr-only) { font: 650 var(--type-caption) var(--font-ui); padding: 0 var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); }
  p { margin: var(--space-1) 0 0; color: var(--color-ink-2); overflow-wrap: anywhere; }
  a, .success { color: var(--color-signal-1); }
  .failure { color: var(--color-status-error); }
  .running, .pending { color: var(--color-status-attention); }
  .sr-only { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
