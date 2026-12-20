<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import { repositoryInventory, type AdminRepository } from '$lib/api/admin-repositories';
  import { createServiceAccount, disableServiceAccount, listServiceAccounts, type ServiceAccount } from '$lib/api/instance-service-accounts';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { authState } from '$lib/auth.svelte';

  let items = $state<ServiceAccount[]>([]);
  let after = $state<string | null>(null);
  let filter = $state('');
  let applied = $state('');
  let loading = $state(true);
  let accessDenied = $state(false);
  let listError = $state('');
  let actionError = $state('');
  let notice = $state('');
  let openCreate = $state(false);
  let repositoryQuery = $state('');
  let repositories = $state<AdminRepository[]>([]);
  let repoID = $state('');
  let finding = $state(false);
  let name = $state('');
  let disable = $state<ServiceAccount>();
  let busy = $state(false);
  let searchInput = $state<HTMLInputElement>();
  let request: AbortController | undefined;
  let repoRequest: AbortController | undefined;
  let mounted = true;

  const accountNamePattern = String.raw`[a-z0-9][a-z0-9_\-]{0,47}`;
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  const activeActor = (id: string | undefined) => mounted && !accessDenied && authState.isAdmin && authState.user?.id === id;
  const message = (error: unknown, fallback: string) => error instanceof Error ? error.message : fallback;

  onDestroy(() => { mounted = false; request?.abort(); repoRequest?.abort(); });
  $effect(() => {
    const actor = authState.isAdmin ? authState.user?.id : undefined;
    clearProtectedData();
    accessDenied = false;
    if (actor) void load('');
  });

  function clearProtectedData() {
    request?.abort();
    repoRequest?.abort();
    items = []; repositories = []; after = null;
    disable = undefined; openCreate = false; repoID = '';
    name = ''; repositoryQuery = ''; notice = '';
    listError = ''; actionError = ''; loading = false; finding = false;
  }

  function denied(error: unknown): boolean {
    if (!isRequestAccessDenied(error)) return false;
    accessDenied = true;
    clearProtectedData();
    return true;
  }

  async function load(q: string, cursor?: string) {
    request?.abort();
    const controller = new AbortController();
    request = controller;
    const actor = authState.user?.id;
    loading = true;
    listError = '';
    if (!cursor) { items = []; after = null; }
    try {
      const result = await listServiceAccounts(q, cursor, controller.signal);
      if (!controller.signal.aborted && activeActor(actor)) {
        items = cursor ? [...items, ...result.items] : result.items;
        after = result.next_after;
      }
    } catch (error) {
      if (!controller.signal.aborted && activeActor(actor) && !denied(error)) listError = message(error, 'Could not load service accounts.');
    } finally {
      if (!controller.signal.aborted && activeActor(actor)) loading = false;
    }
  }

  async function findRepositories() {
    repoRequest?.abort();
    const controller = new AbortController();
    repoRequest = controller;
    const actor = authState.user?.id;
    finding = true; actionError = ''; repoID = ''; repositories = [];
    try {
      const result = await repositoryInventory({ q: repositoryQuery.trim(), visibility: '', state: 'active' }, undefined, controller.signal);
      if (!controller.signal.aborted && activeActor(actor)) repositories = result.items;
    } catch (error) {
      if (!controller.signal.aborted && activeActor(actor) && !denied(error)) actionError = message(error, 'Could not load repositories.');
    } finally {
      if (!controller.signal.aborted && activeActor(actor)) finding = false;
    }
  }

  async function startCreate() {
    openCreate = true; disable = undefined; notice = ''; name = ''; repositoryQuery = '';
    await tick(); searchInput?.focus();
    await findRepositories();
  }

  async function create(event: SubmitEvent) {
    event.preventDefault();
    if (busy || !repoID) return;
    const actor = authState.user?.id;
    busy = true; actionError = '';
    try {
      const created = await createServiceAccount(repoID, name.trim());
      if (activeActor(actor)) {
        openCreate = false;
        notice = `Created ${created.name}. A repository administrator can issue its status-report credentials in the repository’s Settings → Revision status.`;
        await load(applied);
      }
    } catch (error) {
      if (activeActor(actor) && !denied(error)) actionError = message(error, 'Could not create the service account.');
    } finally { if (mounted) busy = false; }
  }

  async function confirmDisable() {
    if (!disable || busy) return;
    const actor = authState.user?.id;
    const target = disable;
    busy = true; actionError = '';
    try {
      await disableServiceAccount(target);
      if (activeActor(actor)) {
        disable = undefined;
        notice = `Disabled ${target.name} and revoked its status-report credentials.`;
        await load(applied);
      }
    } catch (error) {
      if (activeActor(actor) && !denied(error)) actionError = message(error, 'Could not disable the service account.');
    } finally { if (mounted) busy = false; }
  }
</script>

<svelte:head><title>Service accounts · SourceLab administration</title></svelte:head>

<section class="accounts" aria-labelledby="accounts-title">
  <header>
    <div>
      <p class="eyebrow">Instance administration</p>
      <h1 id="accounts-title">Service accounts</h1>
      <p>Manage non-human CI identities that can report revision status for one repository. They cannot sign in, clone, push, or administer repositories.</p>
    </div>
    {#if authState.isAdmin && !accessDenied}<button class="primary" type="button" onclick={startCreate} disabled={openCreate || busy}>Add service account</button>{/if}
  </header>
  {#if authState.isLoading}
    <p role="status">Checking instance administration access…</p>
  {:else if !authState.isAdmin || accessDenied}
    <p role="alert">Instance administrator access required.</p>
  {:else}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if openCreate}
      <section class="panel forms" aria-labelledby="new-account-title">
        <h2 id="new-account-title">Add a service account</h2>
        <p>Account creation does not issue a credential. A repository administrator can issue one from the repository’s Settings → Revision status.</p>
        <form class="search" onsubmit={(event) => { event.preventDefault(); void findRepositories(); }}>
          <label>Find a repository<input bind:this={searchInput} bind:value={repositoryQuery} type="search" maxlength="128" /></label>
          <button type="submit" disabled={finding || busy}>Find repositories</button>
        </form>
        {#if finding}<p role="status">Finding repositories…</p>{:else if repositories.length === 0}<p>No active repositories matched. Try a different name.</p>{/if}
        <form class="forms" onsubmit={create}>
          <label>Repository
            <select bind:value={repoID} required disabled={finding || busy}>
              <option value="">Choose a repository</option>
              {#each repositories as repo (repo.id)}<option value={repo.id}>{repo.owner ? `${repo.owner}/` : ''}{repo.slug}{repo.project ? ` · ${repo.project}` : ''}</option>{/each}
            </select>
          </label>
          <label>Service account name
            <input bind:value={name} required maxlength="48" pattern={accountNamePattern} placeholder="ci-build" disabled={busy} />
          </label>
          <div class="actions">
            <button class="primary" type="submit" disabled={finding || busy || !repoID}>Create service account</button>
            <button type="button" disabled={busy} onclick={() => { openCreate = false; repoRequest?.abort(); actionError = ''; }}>Cancel</button>
          </div>
        </form>
      </section>
    {/if}
    {#if disable}
      <section class="panel forms" aria-labelledby="disable-account-title">
        <h2 id="disable-account-title">Disable {disable.name}?</h2>
        <p>This permanently disables the service account and revokes its existing status-report credentials. Previous status reports retain their attribution.</p>
        <div class="actions">
          <button type="button" disabled={busy} onclick={confirmDisable}>Disable and revoke</button>
          <button type="button" disabled={busy} onclick={() => { disable = undefined; actionError = ''; }}>Cancel</button>
        </div>
      </section>
    {/if}
    {#if actionError}<p role="alert">{actionError}</p>{/if}
    <form class="search" onsubmit={(event) => { event.preventDefault(); applied = filter.trim(); void load(applied); }}>
      <label>Find a service account<input bind:value={filter} type="search" maxlength="128" /></label>
      <button type="submit" disabled={loading || busy}>Search</button>
    </form>
    {#if listError}<p role="alert">{listError}</p><button type="button" onclick={() => load(applied)}>Retry</button>{/if}
    {#if loading}<p role="status">Loading service accounts…</p>{/if}
    {#if items.length}
      <ul class="list panel" aria-label="Service accounts">
        {#each items as account (account.id)}
          <li>
            <div>
              <strong>{account.name}</strong>
              <p>{account.repository_owner ? `${account.repository_owner}/` : ''}{account.repository_slug}{account.repository_archived ? ' · Archived repository' : ''}</p>
              <small>Created {date.format(account.created_at * 1000)} · {account.disabled_at ? 'Disabled' : 'Active'}</small>
            </div>
            {#if !account.disabled_at}
              <button type="button" disabled={busy} onclick={() => { disable = account; openCreate = false; repoRequest?.abort(); notice = ''; actionError = ''; }}>Disable {account.name}</button>
            {/if}
          </li>
        {/each}
      </ul>
    {:else if !loading && !listError}
      <p>No service accounts{applied ? ' match your search' : ''}.</p>
    {/if}
    {#if after}<button type="button" disabled={loading || busy} onclick={() => load(applied, after ?? undefined)}>Load more</button>{/if}
  {/if}
</section>

<style>
  .accounts { max-width: 74rem; margin-inline: auto; padding: var(--space-5); display: grid; gap: var(--space-4); color: var(--color-ink-1); }
  header, .actions, .search { display: flex; gap: var(--space-3); flex-wrap: wrap; align-items: end; }
  header { justify-content: space-between; align-items: start; }
  h1, h2, p { margin: 0; }
  header div, .forms { display: grid; gap: var(--space-2); }
  .eyebrow { color: var(--color-signal-1); text-transform: uppercase; font: var(--type-caption) var(--font-mono); }
  p, small { color: var(--color-ink-2); overflow-wrap: anywhere; }
  .panel { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-3); background: var(--color-surface-1); }
  label { min-width: 0; display: grid; gap: var(--space-1); font-weight: 600; }
  .search label { flex: 1 1 12rem; }
  button, input, select {
    min-height: 40px; min-width: 0; max-width: 100%; border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); color: var(--color-ink-1);
    background: var(--color-surface-2); font: inherit;
  }
  button { justify-self: start; cursor: pointer; }
  button:hover:not(:disabled) { background: var(--color-surface-3); }
  button:disabled, select:disabled, input:disabled { opacity: .55; }
  button.primary { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  [role='alert'] { color: var(--color-danger-1, var(--color-ink-1)); }
  .list { margin: 0; padding-block: 0; list-style: none; }
  li { padding-block: var(--space-3); display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-2); overflow-wrap: anywhere; }
  li + li { border-top: var(--border-width) solid var(--color-line-1); }
  @media (max-width: 600px) { .accounts { padding-inline: var(--space-3); } }
</style>
