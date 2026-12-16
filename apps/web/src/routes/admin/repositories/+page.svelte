<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { onDestroy, tick, untrack } from 'svelte';
  import { repositoryInventory, setInventoryRepositoryArchived, type AdminRepository, type InventoryFilters } from '$lib/api/admin-repositories';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import IssueModerationDialog from './IssueModerationDialog.svelte';

  initialiseAuth();
  const defaults: InventoryFilters = { q: '', visibility: '', state: '' };
  const selectedTeam = $derived(page.url.searchParams.get('team_id') || undefined);
  let q = $state('');
  let visibility = $state<InventoryFilters['visibility']>('');
  let stateFilter = $state<InventoryFilters['state']>('');
  let filters = $state<InventoryFilters>({ ...defaults });
  let items = $state<AdminRepository[]>([]);
  let next = $state<string | null>(null);
  let loading = $state(true);
  let loadingError = $state('');
  let success = $state('');
  let actionError = $state('');
  let chosen = $state<AdminRepository>();
  let issueDialog = $state<ReturnType<typeof IssueModerationDialog>>();
  let confirmation = $state<HTMLButtonElement>();
  let trigger: HTMLButtonElement | undefined;
  let saving = $state(false);
  let controller: AbortController | undefined;
  let active = true;
  let scopeGeneration = 0;
  onDestroy(() => { active = false; controller?.abort(); });

  function clearInventory() {
    items = [];
    next = null;
    chosen = undefined;
    trigger = undefined;
    actionError = '';
    success = '';
  }

  $effect(() => {
    const actor = authState.user?.id;
    const team = selectedTeam;
    clearInventory();
    saving = false;
    loadingError = '';
    if (authState.status === 'anonymous') void goto(resolve('/sign-in'), { replaceState: true });
    else if (authState.isAdmin && actor) {
      const criteria = { ...untrack(() => ({ ...filters })), team_id: team };
      filters = criteria;
      void load(criteria);
    }
    return () => {
      scopeGeneration += 1;
      controller?.abort();
    };
  });

  async function load(criteria: InventoryFilters, after?: string) {
    controller?.abort();
    const request = new AbortController();
    controller = request;
    if (!after) { items = []; next = null; }
    loading = true;
    loadingError = '';
    try {
      const outcome = await repositoryInventory(criteria, after, request.signal);
      if (request.signal.aborted || !active) return;
      items = after ? [...items, ...outcome.items] : outcome.items;
      next = outcome.next_after;
    } catch (cause) {
      if (!request.signal.aborted && active) {
        if (isRequestAccessDenied(cause)) clearInventory();
        loadingError = cause instanceof Error ? cause.message : 'Could not load repositories.';
      }
    } finally {
      if (!request.signal.aborted && active) loading = false;
    }
  }

  function search(event: SubmitEvent) {
    event.preventDefault();
    filters = { q: q.trim(), visibility, state: stateFilter, team_id: selectedTeam };
    void load(filters);
  }

  async function choose(repo: AdminRepository, button: HTMLButtonElement) {
    chosen = repo;
    trigger = button;
    actionError = '';
    success = '';
    await tick();
    confirmation?.focus();
  }

  async function cancel() {
    chosen = undefined;
    actionError = '';
    await tick();
    trigger?.focus();
  }

  async function submitArchive() {
    if (!chosen || saving || loading) return;
    const repo = chosen;
    const generation = scopeGeneration;
    saving = true;
    actionError = '';
    try {
      await setInventoryRepositoryArchived(repo.id, !repo.archived);
      if (!active || generation !== scopeGeneration) return;
      chosen = undefined;
      success = `${repo.slug} ${repo.archived ? 'unarchived' : 'archived'}.`;
      if ((filters.state === 'active' && !repo.archived) || (filters.state === 'archived' && repo.archived)) {
        await load(filters);
      } else {
        items = items.map((item) => item.id === repo.id ? { ...item, archived: !repo.archived } : item);
        await tick();
        trigger?.focus();
      }
    } catch (cause) {
      if (active && generation === scopeGeneration) {
        const message = cause instanceof Error ? cause.message : 'Could not change repository archive status.';
        if (isRequestAccessDenied(cause)) {
          clearInventory();
          loadingError = message;
        } else actionError = message;
      }
    } finally {
      if (active && generation === scopeGeneration) saving = false;
    }
  }
</script>

<svelte:head><title>Repository administration · SourceLab</title></svelte:head>

<section class="inventory" aria-labelledby="inventory-title">

  <header>
    <p class="eyebrow">Instance administration</p>
    <h1 id="inventory-title">Repositories</h1>
    <p>Find and manage repositories across this instance, including private ones. This page doesn’t grant access to their files.</p>
    {#if authState.isAdmin}<a href={resolve('/admin/default-labels')}>Default labels</a>{/if}
  </header>
  {#if authState.isLoading}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can manage this inventory.</p>
  {:else}
    {#if selectedTeam}
      <p>Showing repositories for {items[0]?.team || 'the selected Team'}. <a href={resolve('/admin/repositories')}>Clear Team filter</a></p>
    {/if}
    <form class="filters" onsubmit={search}>
      <label class="search">Find a repository
        <input type="search" bind:value={q} maxlength="255" placeholder="Repository, owner, project or team" />
      </label>
      <label>Visibility
        <select bind:value={visibility}>
          <option value="">Any</option><option value="public">Public</option><option value="private">Private</option>
        </select>
      </label>
      <label>Status
        <select bind:value={stateFilter}>
          <option value="">Any</option><option value="active">Active</option><option value="archived">Archived</option><option value="unavailable">Unavailable</option>
        </select>
      </label>
      <button type="submit" disabled={saving}>Filter repositories</button>
    </form>
    {#if success}<p role="status">{success}</p>{/if}
    {#if loading && !items.length}
      <p role="status">Loading repositories…</p>
    {:else if !loadingError && !items.length}
      <p>No repositories match these filters.</p>
    {/if}
    {#if items.length}
      <ul class="repos" aria-label="Instance repositories">
        {#each items as repo (repo.id)}
          <li>
            <div class="repository">
              <h2>{repo.slug}</h2>
              <p>{repo.owner || 'Unknown owner'}{repo.team ? ` · ${repo.team}` : ''}{repo.project ? ` / ${repo.project}` : ''}</p>
            </div>
            <div class="tags">
              <span>{repo.visibility === 'private' ? 'Private' : repo.visibility === 'public' ? 'Public' : repo.visibility}</span>
              <span>{repo.state !== 'active' ? 'Unavailable' : repo.archived ? 'Archived' : 'Active'}</span>
            </div>
            {#if repo.state === 'active'}
              <div class="row-actions">
                <button type="button" disabled={loading || Boolean(chosen)} onclick={(event) => void choose(repo, event.currentTarget)}
                  aria-label={`${repo.archived ? 'Unarchive' : 'Archive'} ${repo.slug}`}>{repo.archived ? 'Unarchive' : 'Archive'}</button>
                {#if !repo.archived && repo.issues_enabled !== false && instanceInfo.repositoryWritesEnabled}
                  <button type="button" disabled={loading || Boolean(chosen)} aria-label={`Manage issue in ${repo.slug}`}
                    onclick={() => { success = ''; void issueDialog?.open(repo); }}>Manage issue</button>
                {/if}
              </div>
            {:else}
              <span class="hint">Unavailable repositories cannot be archived.</span>
            {/if}
            {#if chosen?.id === repo.id}
              <section class="confirmation" aria-label={`Confirm ${repo.archived ? 'unarchive' : 'archive'} for ${repo.slug}`}>
                <p>{repo.archived
                    ? 'Unarchiving reopens this repository for writes. Previously removed team access is not restored.'
                    : 'Archiving makes this repository read-only and removes its team repository grants. You’ll need to grant them again after unarchiving.'}</p>
                {#if actionError}<p role="alert">{actionError}</p>{/if}
                <button type="button" bind:this={confirmation} disabled={saving} onclick={() => void cancel()}>Cancel</button>
                <button type="button" disabled={saving || loading} onclick={() => void submitArchive()}>{saving ? 'Saving…' : repo.archived ? 'Unarchive repository' : 'Archive repository'}</button>
              </section>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    <IssueModerationDialog bind:this={issueDialog} onComplete={(message) => { success = message; }} />
    {#if loadingError}<p role="alert">{loadingError}</p>{/if}
    {#if next || loadingError}
      <button type="button" disabled={loading || saving} onclick={() => void load(filters, next ?? undefined)}>
        {loading ? 'Loading…' : loadingError ? 'Try again' : 'Load more repositories'}
      </button>
    {/if}
  {/if}
</section>

<style>
  .inventory { max-width: 82rem; margin-inline: auto; padding: clamp(1rem, 4vw, 2.5rem); display: grid; gap: var(--space-4); min-width: 0; }
  h1, h2, p { margin: 0; overflow-wrap: anywhere; }
  h1 { font: 650 var(--type-title) var(--font-ui); }
  h2 { font: 650 var(--type-body) var(--font-ui); }
  p { color: var(--color-ink-2); }
  .eyebrow { color: var(--color-signal-1); }
  .filters, .tags, .row-actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  .filters { align-items: end; padding-block: var(--space-3); border-block: var(--border-width) solid var(--color-line-1); }
  label { display: grid; gap: var(--space-1); min-width: 0; }
  .search { flex: 1 1 16rem; }
  button, select, input { padding: var(--space-2) var(--space-3); min-width: 0; max-width: 100%; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  button { cursor: pointer; justify-self: start; }
  button:disabled { opacity: .55; cursor: not-allowed; }
  .repos { margin: 0; padding: 0; list-style: none; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  .repos li { padding: var(--space-3); display: flex; justify-content: space-between; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .repos li + li { border-top: var(--border-width) solid var(--color-line-1); }
  .repository { flex: 1 1 16rem; min-width: 0; }
  .tags span, .hint { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .tags span { border: var(--border-width) solid var(--color-line-2); padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); }
  .confirmation { flex: 1 0 100%; min-width: 0; border-top: var(--border-width) solid var(--color-line-1); padding-block-start: var(--space-2); }
  .confirmation p { margin-block-end: var(--space-2); }
  p[role='alert'] { color: var(--color-status-error); }
</style>
