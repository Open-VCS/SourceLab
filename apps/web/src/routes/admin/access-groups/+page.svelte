<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { type AdminAccessGroup, listAdminAccessGroups, type AccessGroupOwnerOption, accessGroupOwnerOptions, updateAdminAccessGroup } from '$lib/api/admin-access-groups';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  import { instanceInfo } from '$lib/instance-info.svelte';
  import AccessGroupHistory from './AccessGroupHistory.svelte';

  initialiseAuth();
  let teams = $state<AdminAccessGroup[]>([]);
  let input = $state('');
  let search = $state('');
  let next = $state<string | null>(null);
  let loading = $state(false);
  let loaded = $state(false);
  let saving = $state(false);
  let loadingOwners = $state(false);
  let message = $state('');
  let error = $state('');
  let editorError = $state('');
  let draft = $state<{ team: AdminAccessGroup; action: 'rename' | 'owner' | 'history' } | null>(null);
  let options = $state<AccessGroupOwnerOption[]>([]);
  let name = $state('');
  let owner = $state('');
  let listRequest: AbortController | undefined;
  let ownerRequest: AbortController | undefined;
  let dialog = $state<HTMLDialogElement>();

  $effect(() => {
    if (!authState.isAdmin) return;
    const q = search;
    void load(q);
    return () => listRequest?.abort();
  });
  onDestroy(() => ownerRequest?.abort());

  async function load(q: string, after: string | null = null): Promise<void> {
    listRequest?.abort();
    const request = new AbortController();
    listRequest = request;
    if (!after) {
      loaded = false;
      teams = [];
      next = null;
    }
    loading = true;
    error = '';
    try {
      const result = await listAdminAccessGroups(q, after, request.signal);
      if (request.signal.aborted) return;
      teams = after ? [...teams, ...result.items] : result.items;
      next = result.next_after;
      loaded = true;
    } catch {
      if (!request.signal.aborted) error = 'Could not load teams. Try again.';
    } finally {
      if (!request.signal.aborted) loading = false;
    }
  }

  function submitSearch(event: SubmitEvent): void {
    event.preventDefault();
    const q = input.trim();
    if (q === search) void load(q);
    else search = q;
  }

  function closeEditor(): void {
    if (!saving) dialog?.close();
  }

  function clearEditor(): void {
    // The native close event is queued; preserve a newly reopened editor.
    if (dialog?.open) return;
    ownerRequest?.abort();
    draft = null;
    editorError = '';
  }

  async function openEditor(team: AdminAccessGroup, action: 'rename' | 'owner' | 'history'): Promise<void> {
    if (saving || dialog?.open) return;
    ownerRequest?.abort();
    draft = { team, action };
    name = team.name;
    owner = '';
    options = [];
    loadingOwners = action === 'owner';
    editorError = '';
    message = '';
    await tick();
    dialog?.showModal();
    if (action !== 'owner') return;
    const request = new AbortController();
    ownerRequest = request;
    try {
      const choices = await accessGroupOwnerOptions(team.id, request.signal);
      if (request.signal.aborted) return;
      if (choices.revision !== team.revision) editorError = 'This team changed. Close this dialog and reload the directory.';
      else options = choices.items.filter((candidate) => candidate.membership_id !== team.owner_membership_id);
    } catch {
      if (!request.signal.aborted) editorError = 'Could not confirm eligible team members. Close this dialog and try again.';
    } finally {
      if (!request.signal.aborted) loadingOwners = false;
    }
  }

  async function saveEditor(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!draft || draft.action === 'history' || saving || editorError) return;
    const { team, action } = draft;
    if (action === 'owner' && !options.some((candidate) => candidate.membership_id === owner)) return;
    saving = true;
    try {
      const updated = await updateAdminAccessGroup(team, action === 'rename' ? { name } : { owner_membership_id: owner });
      teams = teams.map((row) => row.id === updated.id ? updated : row);
      message = action === 'rename' ? 'Access group renamed.' : 'Access group ownership updated.';
      dialog?.close();
    } catch (cause) {
      editorError = cause instanceof Error ? cause.message : 'Could not update the access group.';
    } finally {
      saving = false;
    }
  }
</script>

<svelte:head><title>Access groups · SourceLab administration</title></svelte:head>

<section class="directory" aria-labelledby="teams-title">
  <header>

    <h1 id="teams-title">Access groups</h1>
    <p>Find access groups across this instance, inspect their owners and review administrative changes.</p>
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only instance administrators can manage this directory.</p>
  {:else}
    <form class="search" onsubmit={submitSearch}>
      <label>Search access groups, teams, or owners<input type="search" bind:value={input} maxlength="128" /></label>
      <button type="submit">Search</button>
    </form>
    {#if instanceInfo.readOnly}<p>This instance is read-only. You can still view access group history.</p>{/if}
    {#if message}<p role="status">{message}</p>{/if}
    {#if error}<p role="alert">{error}</p><button type="button" onclick={() => void load(search)}>Reload access groups</button>{/if}
    {#if loading && !loaded}<p role="status">Loading access groups…</p>{/if}
    {#if loaded && !teams.length}<p>No matching access groups.</p>{/if}
    <ul aria-label="Access groups">
      {#each teams as team (team.id)}
        <li>
          <article>
            <div><h2>{team.name}</h2><p>{team.team} <span class="hint">/{team.team_slug}</span></p></div>
            <dl>
              <div><dt>Owner</dt><dd>{team.owner_username ?? 'No verified owner'}{team.owner_username && !team.owner_active ? ' (suspended)' : ''}</dd></div>
              <div><dt>Members</dt><dd>{team.active_member_count} active / {team.member_count} assigned</dd></div>
              <div><dt>Repository assignments</dt><dd>{team.repository_count}</dd></div>
            </dl>
            <div class="actions">
              <button type="button" onclick={() => void openEditor(team, 'history')}>View history</button>
              {#if instanceInfo.repositoryWritesEnabled}
                <button type="button" onclick={() => void openEditor(team, 'rename')}>Rename</button>
                <button type="button" onclick={() => void openEditor(team, 'owner')}>{team.owner_active ? 'Transfer ownership' : 'Repair ownership'}</button>
              {/if}
            </div>
          </article>
        </li>
      {/each}
    </ul>
    {#if next}<button type="button" disabled={loading} onclick={() => void load(search, next)}>{loading ? 'Loading…' : 'Load more access groups'}</button>{/if}
    <dialog use:dismissOnBackdrop={closeEditor} class="settings-dialog settings-controls overlay-glass" bind:this={dialog}
      aria-labelledby="team-dialog-title" closedby={saving ? 'none' : 'closerequest'} onclose={clearEditor} oncancel={(event) => { if (saving) event.preventDefault(); }}>
      {#if draft?.action === 'history'}
        <AccessGroupHistory group={draft.team} onclose={closeEditor} />
      {:else if draft}
        <form onsubmit={saveEditor}>
          <h2 id="team-dialog-title">{draft.action === 'rename' ? 'Rename access group' : 'Confirm access group ownership change'}</h2>
          <p>{draft.team.name} · {draft.team.team}</p>
          {#if draft.action === 'rename'}
            <label for="access-group-name">Access group name</label>
            <input id="access-group-name" bind:value={name} maxlength="80" required disabled={saving} />
          {:else}
            <p>Only active members already assigned to this team are eligible. This changes the owner; the previous owner remains a member. Repository assignments do not change.</p>
            {#if loadingOwners}
              <p role="status">Checking eligible members…</p>
            {:else if !editorError && !options.length}
              <p>No other active team members are eligible.</p>
            {:else if options.length}
              <label for="access-group-owner">New access group owner</label>
              <select id="access-group-owner" bind:value={owner} required disabled={saving}>
                <option value="">Select a team member</option>
                {#each options as candidate (candidate.membership_id)}<option value={candidate.membership_id}>{candidate.username}</option>{/each}
              </select>
            {/if}
          {/if}
          {#if editorError}<p role="alert">{editorError}</p><button type="button" disabled={saving} onclick={() => { dialog?.close(); void load(search); }}>Reload access groups</button>{/if}
          <div class="settings-actions">
            <button type="button" disabled={saving} onclick={closeEditor}>Cancel</button>
            <button type="submit" disabled={saving || Boolean(editorError) || (draft.action === 'owner' ? !owner || loadingOwners : !name || name === draft.team.name)}>{saving ? 'Saving…' : draft.action === 'rename' ? 'Save name' : 'Confirm ownership change'}</button>
          </div>
        </form>
      {/if}
    </dialog>
  {/if}
</section>

<style>
  .directory { max-width: 68rem; margin: auto; padding: clamp(1rem, 4vw, 2rem); min-width: 0; display: grid; gap: 1rem; }
  h1, h2, p, dl, dd, ul { margin: 0; }
  header { display: grid; gap: .5rem; }
  h2 { font-size: 1.1rem; }
  p, dd, h2 { overflow-wrap: anywhere; }
  ul { list-style: none; padding: 0; display: grid; gap: .75rem; }
  article { background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: 1rem; display: grid; gap: .8rem; }
  dl, .actions, .search { display: flex; flex-wrap: wrap; gap: .6rem 1rem; align-items: end; }
  dt, .hint { color: var(--color-ink-2); font-size: .875rem; }
  .search label { display: grid; gap: .3rem; min-width: 0; }
  .search input, button:not(dialog *) { min-height: 2.5rem; padding: .4rem .7rem; max-width: 100%; }
  .search input { width: 100%; min-width: 0; }
</style>
