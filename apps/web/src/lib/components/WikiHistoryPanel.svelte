<script lang="ts">
  import type { WikiHistory } from '$lib/api/repository-wiki';

  type Snapshot = { history: WikiHistory; revision: string };
  let { revision, load }: { revision: string; load: (signal: AbortSignal) => Promise<Snapshot> } = $props();

  const panelHeading = $props.id();
  let result = $state<Snapshot>();
  let loading = $state(true);
  let error = $state('');
  let retry = $state(0);

  $effect(() => {
    void retry;
    const abort = new AbortController();
    loading = true;
    error = '';
    void load(abort.signal).then((value) => {
      if (!abort.signal.aborted) result = value;
    }).catch(() => {
      if (!abort.signal.aborted) error = 'Could not verify wiki history. Try again.';
    }).finally(() => {
      if (!abort.signal.aborted) loading = false;
    });
    return () => abort.abort();
  });

  const time = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
</script>

<section class="history" aria-labelledby={panelHeading}>
  <h3 id={panelHeading}>Recent page history</h3>
  {#if loading}
    <p role="status">Checking native revisions…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => { retry += 1; }}>Retry history</button>
  {:else if result && result.revision !== revision}
    <p role="status">The wiki advanced. Refresh the wiki to show the history for its latest revision.</p>
  {:else if result}
    {#if result.history.entries.length}
      <ol>
        {#each result.history.entries as entry (entry.revision)}
          <li>
            <strong>{entry.summary}</strong>
            <span><code title={entry.revision}>{entry.revision.slice(0, 12)}</code>
              {#if entry.committed_at}<time datetime={entry.committed_at}>{time.format(new Date(entry.committed_at))}</time>{/if}
            </span>
          </li>
        {/each}
      </ol>
    {:else}
      <p>No changes to this path were found in the verified revisions.</p>
    {/if}
    {#if !result.history.complete}
      <p>Showing changes found in {result.history.examined} verified revisions; older changes are not shown.</p>
    {/if}
    <small>Follows the first parent at this exact path, not past names.</small>
  {/if}
</section>

<style>
  .history { display: grid; gap: var(--space-2); padding-block: var(--space-3); min-width: 0; overflow-wrap: anywhere; }
  ol { display: grid; gap: var(--space-2); padding-inline-start: var(--space-4); }
  li > span { display: flex; flex-wrap: wrap; gap: var(--space-2); color: var(--color-ink-2); }
  small { color: var(--color-ink-2); }
  button { justify-self: start; }
</style>
