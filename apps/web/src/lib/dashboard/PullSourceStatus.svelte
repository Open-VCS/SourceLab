<script lang="ts">
  import { untrack } from 'svelte';
  import { observePullSource, pullNativeCheckKey, type PullSourceObservation, type WorkPullDetail } from '$lib/api/work';

  let { pull, showRefreshOptions, settledKey = $bindable() }: {
    pull: WorkPullDetail;
    showRefreshOptions: () => Promise<void>;
    settledKey?: string;
  } = $props();

  let observed = $state<PullSourceObservation['state']>();
  let checking = $state(false);
  let session: AbortController | undefined;
  const eligible = $derived(pull.state === 'open' && /^[0-9a-f]{64}$/i.test(pull.head_revision ?? '') &&
    /^[0-9a-f]{64}$/i.test(pull.base_revision ?? ''));
  const observationKey = $derived(pullNativeCheckKey(pull));

  async function check(controller: AbortController, repositoryID: string, id: string, head: string, key: string): Promise<void> {
    checking = true;
    const timeout = setTimeout(() => controller.abort('source-check-deadline'), 5500);
    try {
      const result = await observePullSource(repositoryID, id, controller.signal);
      if (session === controller) {
        const valid = !controller.signal.aborted && (result.state === 'not_applicable' || result.head_revision === head);
        observed = valid ? result.state : 'unavailable';
      }
    } catch {
      if (session === controller) observed = 'unavailable';
    } finally {
      clearTimeout(timeout);
      if (session === controller) { checking = false; settledKey = key; }
    }
  }

  function start(repositoryID: string, id: string, head: string, key: string): void {
    session?.abort();
    session = new AbortController();
    settledKey = undefined;
    void check(session, repositoryID, id, head, key);
  }

  $effect(() => {
    const key = observationKey;
    // Do not let a response against a previous source or target pin appear
    // after another action updates the detail in place.
    observed = undefined;
    checking = false;
    if (eligible) {
      untrack(() => {
        if (pull.head_revision) start(pull.repository_id, pull.id, pull.head_revision, key);
      });
    } else settledKey = key;
    return () => {
      const previous = session;
      session = undefined;
      previous?.abort();
    };
  });
</script>

{#if eligible && (checking || observed !== undefined && observed !== 'not_applicable')}
  <aside class="source-observation" class:moved={observed === 'moved'} aria-label="Pull request source branch">
    <p role="status">
      {#if checking}
        Checking the native source branch…
      {:else if observed === 'moved'}
        <strong>The source branch has moved.</strong> The diff and reviews still use the pinned revision.
      {:else if observed === 'current'}
        The source branch matched this pull request’s pinned revision when checked.
      {:else}
        SourceLab could not verify the source branch. The diff still uses the pinned revision.
      {/if}
    </p>
    {#if observed !== undefined}
      <div class="source-actions">
        {#if observed === 'moved' && !checking}
          <a href={`${pull.repository_href}/branches`}>View repository branches</a>
          {#if pull.can_merge}
            <button type="button" onclick={() => void showRefreshOptions()}>Review refresh options</button>
          {/if}
        {/if}
        <button type="button" disabled={checking} onclick={() => {
          if (pull.head_revision) start(pull.repository_id, pull.id, pull.head_revision, observationKey);
        }}>Check source again</button>
      </div>
    {/if}
  </aside>
{/if}

<style>
  .source-observation { display: grid; min-width: 0; gap: var(--space-2); margin-block: var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); overflow-wrap: anywhere; }
  .source-observation.moved { border-color: var(--color-signal-1); background: var(--color-surface-2); }
  p { margin: 0; }
  .source-actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  a { color: var(--color-signal-1); }
  button { padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); cursor: pointer; }
</style>
