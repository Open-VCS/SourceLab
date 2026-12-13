<script lang="ts">
  import { listAdminTeams, type DirectoryTeam } from '$lib/api/admin-team-directory';
  import { RequestStatusError } from '$lib/api/request';
  import { authState } from '$lib/auth.svelte';
  import { resolve } from '$app/paths';

  const counts = new Intl.NumberFormat();
  const searchLimit = 128;
  let query = $state('');
  let criteria = $state('');
  let teams = $state<DirectoryTeam[]>([]);
  let next = $state<string | null>(null);
  let loading = $state(true);
  let error = $state('');
  let searchError = $state('');
  let request: AbortController | undefined;

  $effect(() => {
    if (authState.isAdmin) void load('', null);
    return () => request?.abort();
  });

  async function load(search: string, cursor: string | null) {
    request?.abort();
    const current = new AbortController();
    request = current;
    loading = true;
    error = '';
    if (!cursor) {
      teams = [];
      next = null;
    }
    try {
      const page = await listAdminTeams(search, cursor, current.signal);
      if (current.signal.aborted) return;
      if (cursor) {
        const visible = new Set(teams.map(({ id }) => id));
        teams = [...teams, ...page.items.filter(({ id }) => !visible.has(id))];
      } else {
        teams = page.items;
      }
      next = page.next_after;
    } catch (cause) {
      if (current.signal.aborted) return;
      if (cause instanceof RequestStatusError && (cause.status === 401 || cause.status === 403)) {
        // A failed later page must not leave already displayed admin-only data.
        teams = [];
        next = null;
      }
      error = cause instanceof Error ? cause.message : 'Could not load Teams.';
    } finally {
      if (!current.signal.aborted) loading = false;
    }
  }

  function search(event: SubmitEvent) {
    event.preventDefault();
    const value = query.trim();
    if (Array.from(value).length > searchLimit) {
      searchError = `Enter at most ${searchLimit} characters to search Teams.`;
      return;
    }
    searchError = '';
    criteria = value;
    void load(criteria, null);
  }
</script>

<svelte:head><title>Teams · Administration · SourceLab</title></svelte:head>

<section class="team-directory" aria-labelledby="teams-heading">
  <header>
    <h1 id="teams-heading">Teams</h1>
    <p>Browse repository-owning Teams across the instance. Personal namespaces are excluded.</p>
    <p>Directory access doesn’t grant membership or access to private repository files.</p>
  </header>
  {#if authState.isLoading}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can view the Team directory.</p>
  {:else}
    <form onsubmit={search}>
      <label>Find a Team
        <input type="search" bind:value={query} oninput={() => { searchError = ''; }}
          aria-invalid={searchError ? true : undefined} aria-describedby={searchError ? 'team-search-error' : undefined}
          placeholder="Name or slug" />
      </label>
      <button type="submit">Search</button>
    </form>
    {#if searchError}<p id="team-search-error" role="alert">{searchError}</p>{/if}
    {#if error}
      <p role="alert">{error}</p>
      <button type="button" onclick={() => void load(criteria, next)}>Try again</button>
    {:else if loading}
      <p role="status">Loading Teams…</p>
    {:else if !teams.length}
      <p role="status">{criteria ? 'No Teams match your search.' : 'No Teams found.'}</p>
    {/if}
    {#if teams.length}
      <ul aria-label="Instance Teams">
        {#each teams as team (team.id)}
          <li>
            <div>
              <h2>{team.name}</h2>
              <p>{team.slug}</p>
            </div>
            <dl>
              <div><dt>Active members</dt><dd>{counts.format(team.active_member_count)}</dd></div>
              <div><dt>Active owners</dt><dd>{counts.format(team.active_owner_count)}</dd></div>
              <div><dt>Repositories</dt><dd><a
                href={`${resolve('/admin/repositories')}?${new URLSearchParams({ team_id: team.id })}`}
                aria-label={`View repositories for ${team.name} (${team.slug})`}>{counts.format(team.repository_count)}</a></dd></div>
            </dl>
          </li>
        {/each}
      </ul>
    {/if}
    {#if next && !error}
      <button type="button" disabled={loading} onclick={() => void load(criteria, next)}>Load more Teams</button>
    {/if}
  {/if}
</section>

<style>
  .team-directory { display: grid; gap: var(--space-4); min-width: 0; padding: var(--space-5); }
  header, label { display: grid; gap: var(--space-2); }
  h1, h2, p, dl, dd { margin: 0; overflow-wrap: anywhere; }
  p, dt { color: var(--color-ink-2); }
  form { display: flex; flex-wrap: wrap; align-items: end; gap: var(--space-3); }
  button, input { min-height: 44px; padding-inline: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); }
  button { justify-self: start; }
  ul { display: grid; gap: var(--space-2); margin: 0; padding: 0; list-style: none; }
  li { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-3); padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h2 { font-size: var(--type-body); }
  dl { display: flex; flex-wrap: wrap; gap: var(--space-4); }
  dt { font-size: var(--type-caption); }
  dd { font-weight: 600; }
</style>
