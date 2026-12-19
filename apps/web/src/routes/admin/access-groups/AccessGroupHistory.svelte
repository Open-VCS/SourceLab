<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { type AccessGroupHistory, type AdminAccessGroup, accessGroupHistory } from '$lib/api/admin-access-groups';
  import { RequestStatusError, isRequestAccessDenied } from '$lib/api/request';

  let { group, onclose }: { group: AdminAccessGroup; onclose: () => void } = $props();

  let items = $state<AccessGroupHistory['items']>([]);
  let next = $state<string | null>(null);
  let loading = $state(true);
  let failure = $state('');
  let request: AbortController | undefined;
  const labels = {
    rename: 'Access group renamed',
    transfer_owner: 'Ownership transferred',
    repair_owner: 'Ownership repaired',
  };
  const dates = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium', timeZone: 'UTC' });

  async function load(before: string | null = null) {
    request?.abort();
    const current = new AbortController();
    request = current;
    loading = true;
    failure = '';
    try {
      const page = await accessGroupHistory(group.id, before, current.signal);
      if (!current.signal.aborted) {
        items = before ? [...items, ...page.items] : page.items;
        next = page.next_before;
      }
    } catch (cause) {
      if (current.signal.aborted) return;
      if (isRequestAccessDenied(cause) || (cause instanceof RequestStatusError && cause.status === 404)) {
        items = [];
        next = null;
        failure = 'This access group is no longer available to you.';
      } else {
        failure = 'Could not load change history. Try again.';
      }
    } finally {
      if (!current.signal.aborted) loading = false;
    }
  }
  onMount(() => { void load(); });
  onDestroy(() => request?.abort());
</script>

<section class="history">
  <header>
    <h2 id="team-dialog-title">Access group history</h2>
    <p>{group.team} / {group.name}</p>
  </header>
  <p>Renames, ownership transfers and repairs made through instance administration. Times are in UTC.</p>
  {#if items.length}
    <ol aria-label="Recorded changes">
      {#each items as item (item.id)}
        <li>
          <strong>{labels[item.action]}</strong>
          <time datetime={item.occurred_at}>{dates.format(new Date(item.occurred_at))} UTC</time>
          <span>{item.actor_username ? `Administrator (current username): ${item.actor_username}` : `Administrator ID: ${item.actor_id}`}</span>
        </li>
      {/each}
    </ol>
  {:else if !loading && !failure}
    <p>No administrative changes have been recorded for this access group.</p>
  {/if}
  {#if loading}<p role="status">Loading change history…</p>{/if}
  {#if failure}<p role="alert">{failure}</p>{/if}
  <div class="settings-actions">
    {#if failure || next}
      <button type="button" disabled={loading} onclick={() => void load(next)}>{failure ? 'Retry' : 'Load older changes'}</button>
    {/if}
    <button type="button" onclick={onclose}>Close</button>
  </div>
</section>

<style>
  .history, header, ol, li { display: grid; gap: .45rem; min-width: 0; }
  .history { gap: 1rem; overflow-wrap: anywhere; }
  h2, p, ol { margin: 0; }
  header p, time, li span { color: var(--color-ink-2); }
  ol { list-style: none; padding: 0; }
  li { padding-block: .65rem; border-top: var(--border-width) solid var(--color-line-1); }
</style>
