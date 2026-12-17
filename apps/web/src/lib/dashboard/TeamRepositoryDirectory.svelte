<script lang="ts">
  import { untrack } from 'svelte';
  import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
  import { fetchWorkDirectory, type TeamRepositoryArchive, type WorkDirectoryEntry } from '$lib/api/work';
  import { authState } from '$lib/auth.svelte';

  let { teamId }: { teamId: string } = $props();
  type Query = { id: string; archive: TeamRepositoryArchive; signal: AbortSignal };
  let current: Query | undefined;
  let archive = $state<TeamRepositoryArchive>('all');
  let supported = $state(false);
  let repositories = $state<WorkDirectoryEntry[]>([]);
  let next = $state<number | null>(null);
  let pending = $state(true);
  let error = $state('');
  const emptyMessage: Record<TeamRepositoryArchive, string> = {
    all: 'No repositories to show in this team.',
    active: 'No active repositories to show in this team.',
    archived: 'No archived repositories to show in this team.',
  };

  function fetchPage(query: Query, offset: number) {
    return fetchWorkDirectory('team', query.id, offset, { archive: query.archive, signal: query.signal });
  }

  async function load(query: Query, offset: number) {
    pending = true;
    error = '';
    try {
      let result = await fetchPage(query, offset);
      if (query.signal.aborted) return;
      if (offset > 0 && !result.items.length) {
        // Losing Team membership is intentionally indistinguishable from having
        // no repositories. Recheck from the start instead of keeping old rows.
        repositories = [];
        next = null;
        offset = 0;
        result = await fetchPage(query, offset);
        if (query.signal.aborted) return;
      }
      // An older API ignored the new parameter. Never label its unfiltered
      // results as active or archived during a rolling upgrade.
      if ((result.archive_filter ?? 'all') !== query.archive) {
        repositories = [];
        next = null;
        error = 'The server could not apply this repository status. Choose All to see repositories.';
        return;
      }
      supported = result.archive_filter !== undefined;
      repositories = offset === 0 ? result.items : [...repositories, ...result.items];
      next = result.next_offset;
    } catch (cause: unknown) {
      if (query.signal.aborted) return;
      if (isRequestAccessDenied(cause) || (cause instanceof RequestStatusError && cause.status === 404)) {
        repositories = [];
        next = null;
      }
      error = cause instanceof Error ? cause.message : 'Could not load repositories.';
    } finally {
      if (!query.signal.aborted) pending = false;
    }
  }

  function continueListing() {
    if (current && !pending) void load(current, next ?? 0);
  }

  $effect(() => {
    const id = teamId;
    const filter = archive;
    const identity = authState.user?.id;
    repositories = [];
    next = null;
    error = '';
    if (!id || !identity) {
      current = undefined;
      supported = false;
      pending = false;
      return;
    }
    const controller = new AbortController();
    const query = { id, archive: filter, signal: controller.signal };
    current = query;
    untrack(() => void load(query, 0));
    return () => { controller.abort(); };
  });
</script>

<section class="directory" aria-label="Team repositories">
  {#if supported}
    <label>
      Repository status
      <select bind:value={archive}>
        <option value="all">All</option>
        <option value="active">Active</option>
        <option value="archived">Archived</option>
      </select>
    </label>
  {/if}
  {#if repositories.length}
    <ul>
      {#each repositories as repo (repo.id)}
        <li>
          <div class="repository">
            <a href={repo.href}>{repo.title}</a>
            <p>{repo.context}{repo.description ? ` · ${repo.description}` : ''}</p>
          </div>
          <div class="badges">
            <span>{repo.state}</span>
            {#if repo.archived}<span>Archived</span>{/if}
          </div>
        </li>
      {/each}
    </ul>
  {:else if !pending && !error}
    <p role="status">{emptyMessage[archive]}</p>
  {/if}
  {#if pending}<p role="status">Loading repositories…</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if next !== null || error}
    <button type="button" aria-disabled={pending} onclick={continueListing}>{error ? 'Try again' : 'Load more repositories'}</button>
  {/if}
</section>

<style>
  .directory { display: grid; gap: var(--space-3); min-width: 0; }
  label { display: flex; gap: var(--space-2); flex-wrap: wrap; align-items: center; color: var(--color-ink-2); }
  select, button { color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); }
  button { justify-self: start; cursor: pointer; }
  button[aria-disabled='true'] { opacity: .6; cursor: wait; }
  ul { list-style: none; margin: 0; padding: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  li { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-3); padding: var(--space-3); overflow-wrap: anywhere; }
  li + li { border-top: var(--border-width) solid var(--color-line-1); }
  .repository { flex: 1 1 12rem; min-width: 0; }
  a { color: var(--color-signal-1); font-weight: 650; }
  p { color: var(--color-ink-2); margin: 0; }
  .badges { display: flex; gap: var(--space-1); flex-wrap: wrap; }
  .badges span { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-pill); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
</style>
