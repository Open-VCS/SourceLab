<script lang="ts">
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import {
    type AdminAccount, type AdminAccountPage, createAdminUser, deleteAdminUser,
    listAdminUsers, setAdminUserDisplayName, updateAdminUser,
  } from '$lib/api/admin-users';
  import { type AdminCredentialCapabilities, readAdminAccountSecurity } from '$lib/api/admin-account-security';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import AccountSecurityDialog from './AccountSecurityDialog.svelte';

  initialiseAuth();

  type Action = 'display-name' | 'suspend' | 'restore' | 'grant' | 'revoke' | 'delete';
  const actions = {
    'display-name': { label: 'Edit display name', detail: 'Changes the name shown on the profile. Username, login and repository URLs stay the same.', success: 'Display name updated.' },
    suspend: { label: 'Suspend account', detail: 'Blocks sign-in and ends existing sessions. Managed Lore tokens are revoked.', success: 'Account suspended.' },
    restore: { label: 'Restore access', detail: 'Allows sign-in again. Previously revoked tokens are not restored.', success: 'Account access restored.' },
    grant: { label: 'Grant administrator access', detail: 'Grants full instance administration, including user management and server settings.', success: 'Administrator access granted.' },
    revoke: { label: 'Remove administrator access', detail: 'Removes instance administrator access. The account can still sign in if active.', success: 'Administrator access removed.' },
    delete: { label: 'Delete account', detail: 'Permanently removes the account and its credentials. Authored issues, comments and pull requests remain.', success: 'Account deleted.' },
  } satisfies Record<Action, { label: string; detail: string; success: string }>;

  let search = $state('');
  let query = $state('');
  let page = $state(1);
  let reload = $state(0);
  let accounts = $state<AdminAccountPage | null>(null);
  let loading = $state(false);
  let listError = $state('');
  let notice = $state('');
  let securityAccount = $state<AdminAccount | null>(null);
  let dialog = $state<HTMLDialogElement>();
  let draft = $state<{ account: AdminAccount; action: Action } | null>(null);
  let username = $state('');
  let email = $state('');
  let displayName = $state('');
  let password = $state('');
  let admin = $state(false);
  let confirmation = $state('');
  let deletePassword = $state('');
  let deleteCode = $state('');
  let deleteCapabilities = $state<AdminCredentialCapabilities>();
  let deleteCheck: AbortController | undefined;
  let busy = $state(false);
  let formError = $state('');
  const pageCount = $derived(accounts ? Math.max(1, Math.ceil(accounts.total / accounts.per_page)) : 1);
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });

  $effect(() => {
    if (!authState.isAdmin) return;
    const request = new AbortController();
    void load(query, page, reload, request.signal);
    return () => request.abort();
  });

  async function load(filter: string, number: number, _version: number, signal: AbortSignal): Promise<void> {
    loading = true;
    listError = '';
    try {
      const result = await listAdminUsers(filter, number, signal);
      if (signal.aborted) return;
      const nextPage = Math.max(1, Math.ceil(result.total / result.per_page));
      if (number > nextPage) { page = nextPage; return; }
      accounts = result;
    } catch (cause) {
      if (!signal.aborted) listError = message(cause, 'Could not load users.');
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  function message(cause: unknown, fallback: string): string {
    return cause instanceof Error ? cause.message : fallback;
  }

  function applySearch(event: SubmitEvent): void {
    event.preventDefault();
    page = 1;
    query = search.trim();
    reload++;
  }

  function clearSearch(): void {
    search = '';
    query = '';
    page = 1;
    reload++;
  }

  async function openDialog(action?: Action, account?: AdminAccount): Promise<void> {
    if (account?.id === authState.user?.id || busy) return;
    draft = action && account ? { action, account } : null;
    confirmation = '';
    deletePassword = '';
    deleteCode = '';
    deleteCapabilities = undefined;
    deleteCheck?.abort();
    formError = '';
    username = '';
    email = '';
    displayName = account?.display_name ?? '';
    password = '';
    admin = false;
    await tick();
    dialog?.showModal();
    if (action === 'delete' && account) {
      const request = new AbortController();
      deleteCheck = request;
      try {
        const result = await readAdminAccountSecurity(account.id, request.signal);
        if (!request.signal.aborted) deleteCapabilities = result;
      } catch (cause) {
        if (!request.signal.aborted) formError = message(cause, 'Could not check administrator reauthentication.');
      }
    }
  }

  function clearDialog(): void {
    deleteCheck?.abort();
    deletePassword = '';
    deleteCode = '';
    password = '';
    draft = null;
  }

  async function save(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !authState.isAdmin || (draft && draft.account.id === authState.user?.id)) return;
    const choice = draft;
    if (choice?.action === 'delete' && (confirmation !== choice.account.username || !deleteCapabilities?.actor_can_reauthenticate || !deletePassword || (deleteCapabilities.actor_requires_factor && !deleteCode))) return;
    busy = true;
    formError = '';
    notice = '';
    try {
      if (!choice) {
        const account = await createAdminUser({ username: username.trim(), email: email.trim(), password, is_admin: admin });
        notice = `Created @${account.username}.`;
      } else {
        const { action, account } = choice;
        if (action === 'display-name') await setAdminUserDisplayName(account.id, displayName);
        else if (action === 'delete') await deleteAdminUser(account.id, confirmation, deletePassword, deleteCode);
        else if (action === 'suspend' || action === 'restore') await updateAdminUser(account.id, { suspended: action === 'suspend' });
        else await updateAdminUser(account.id, { is_admin: action === 'grant' });
        notice = `@${account.username}: ${actions[action].success}`;
      }
      dialog?.close();
      reload++;
    } catch (cause) {
      formError = message(cause, 'Could not save the account change.');
    } finally {
      busy = false;
      deletePassword = '';
      deleteCode = '';
    }
  }
</script>

<svelte:head><title>Users · SourceLab administration</title></svelte:head>

<section class="users" aria-labelledby="users-title">
  <header class="heading">
    <div>

      <h1 id="users-title">Users</h1>
      <p>Manage accounts, sign-in access and instance administrator roles.</p>
      {#if authState.isAdmin}<a href={resolve('/admin/invitations')}>Registration invitations</a>{/if}
    </div>
    {#if authState.isAdmin}
      <button type="button" class="primary" onclick={() => openDialog()}>Create user</button>
    {/if}
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p class="alert" role="alert">Only instance administrators can manage users.</p>
  {:else}
    <form class="search" onsubmit={applySearch} aria-label="Find users">
      <label for="users-search">Search by username or email</label>
      <div class="search-controls">
        <input type="search" id="users-search" maxlength="100" bind:value={search} placeholder="Username or email" />
        <button type="submit">Search</button>
        {#if query}<button type="button" onclick={clearSearch}>Clear</button>{/if}
      </div>
    </form>
    {#if notice}<p class="notice" role="status">{notice}</p>{/if}
    {#if listError}
      <div class="alert" role="alert">{listError} <button type="button" onclick={() => reload++}>Try again</button></div>
    {:else if loading}
      <p role="status">Loading users…</p>
    {:else if accounts}
      <p class="summary">{accounts.total} {accounts.total === 1 ? 'account' : 'accounts'}{query ? ` matching “${query}”` : ''}</p>
      {#if accounts.users.length === 0}
        <p class="empty">{query ? 'No accounts match your search.' : 'No accounts found.'}</p>
      {:else}
        <ul class="accounts" aria-label="Accounts">
          {#each accounts.users as account (account.id)}
            {@const ownAccount = account.id === authState.user?.id}
            {@const created = new Date(account.created_at)}
            <li>
              <div class="identity">
                <strong>{account.display_name || `@${account.username}`}</strong>
                {#if account.display_name}<span class="muted">@{account.username}</span>{/if}
                <span class="muted">{account.email}</span>
              </div>
              <div class="chips">
                <span class:emphasis={account.is_admin}>{account.is_admin ? 'Administrator' : 'Member'}</span>
                <span class:warning={account.suspended}>{account.suspended ? 'Suspended' : 'Active'}</span>
                {#if ownAccount}<span>You</span>{/if}
              </div>
              <div class="muted metadata">
                <span>{account.owned_repository_count} owned {account.owned_repository_count === 1 ? 'repository' : 'repositories'}</span>
                {#if Number.isFinite(created.getTime())}<span>Joined <time datetime={account.created_at}>{date.format(created)}</time></span>{/if}
              </div>
              {#if ownAccount}
                <div class="row-actions">
                  <button type="button" onclick={() => { securityAccount = account; }}>Change username</button>
                </div>
              {:else}
                <fieldset class="row-actions" aria-label={`Actions for @${account.username}`}>
                  <button type="button" onclick={() => openDialog('display-name', account)}>Edit display name</button>
                  <button type="button" onclick={() => { securityAccount = account; }}>Account security</button>
                  <button type="button" onclick={() => openDialog(account.suspended ? 'restore' : 'suspend', account)}>{account.suspended ? 'Restore' : 'Suspend'}</button>
                  {#if !account.suspended || account.is_admin}
                    <button type="button" onclick={() => openDialog(account.is_admin ? 'revoke' : 'grant', account)}>{account.is_admin ? 'Remove admin' : 'Make admin'}</button>
                  {/if}
                  {#if account.owned_repository_count === 0}
                    <button type="button" class="danger" onclick={() => openDialog('delete', account)}>Delete</button>
                  {:else}
                    <span class="muted">Transfer or delete owned repositories before deleting this account.</span>
                  {/if}
                </fieldset>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      {#if pageCount > 1}
        <nav class="pager" aria-label="User pages">
          <button type="button" disabled={page <= 1} onclick={() => page--}>Previous</button>
          <span>Page {page} of {pageCount}</span>
          <button type="button" disabled={page >= pageCount} onclick={() => page++}>Next</button>
        </nav>
      {/if}
    {/if}

    {#if securityAccount}
      <AccountSecurityDialog account={securityAccount}
        close={() => { securityAccount = null; }}
        saved={(message) => { securityAccount = null; notice = message; reload++; }} />
    {/if}

    <dialog bind:this={dialog} onclose={clearDialog} oncancel={(event) => { if (busy) event.preventDefault(); }} aria-labelledby="user-dialog-title">
      <form onsubmit={save}>
        <h2 id="user-dialog-title">{draft ? actions[draft.action].label : 'Create user'}</h2>
        {#if draft}
          <p><strong>@{draft.account.username}</strong> <span class="muted">{draft.account.email}</span></p>
          <p>{actions[draft.action].detail}</p>
          {#if draft.action === 'display-name'}
            <label for="user-display-name">Display name</label>
            <input id="user-display-name" maxlength="80" bind:value={displayName} disabled={busy} />
            <p class="muted">Leave this blank to show the username instead.</p>
          {:else if draft.action === 'delete'}
            <label for="user-delete-confirm">Type the username to confirm: <strong>{draft.account.username}</strong></label>
            <input id="user-delete-confirm" autocomplete="off" bind:value={confirmation} disabled={busy} required />
            {#if deleteCapabilities?.actor_can_reauthenticate}
              <label for="user-delete-password">Your administrator password</label>
              <input id="user-delete-password" type="password" autocomplete="current-password" bind:value={deletePassword} disabled={busy} required />
              {#if deleteCapabilities.actor_requires_factor}
                <label for="user-delete-code">Your authenticator or recovery code</label>
                <input id="user-delete-code" autocomplete="one-time-code" bind:value={deleteCode} disabled={busy} required />
              {/if}
            {:else if deleteCapabilities}
              <p>Another administrator with a local password must perform this action.</p>
            {:else if !formError}
              <p role="status">Checking administrator reauthentication…</p>
            {/if}
          {/if}
        {:else}
          <label for="user-create-name">Username</label>
          <input id="user-create-name" maxlength="255" bind:value={username} autocomplete="off" required disabled={busy} />
          <label for="user-create-email">Email</label>
          <input id="user-create-email" type="email" maxlength="255" bind:value={email} autocomplete="off" required disabled={busy} />
          <label for="user-create-password">Initial password</label>
          <input id="user-create-password" type="password" bind:value={password} autocomplete="new-password" minlength={instanceInfo.minimumPasswordLength} maxlength="1024" required disabled={busy} />
          <p>Use at least {instanceInfo.minimumPasswordLength} characters.</p>
          <label class="check"><input type="checkbox" bind:checked={admin} disabled={busy} /> Grant full instance administrator access</label>
          <p class="muted">Creating an account does not send an invitation or email.</p>
        {/if}
        {#if formError}<p class="alert" role="alert">{formError}</p>{/if}
        <div class="dialog-actions">
          <button type="button" disabled={busy} onclick={() => dialog?.close()}>Cancel</button>
          <button class="primary" class:danger={draft?.action === 'delete'} type="submit" disabled={busy || (draft?.action === 'delete' && (confirmation !== draft.account.username || !deleteCapabilities?.actor_can_reauthenticate || !deletePassword || (deleteCapabilities.actor_requires_factor && !deleteCode)))}>
            {busy ? 'Saving…' : draft?.action === 'display-name' ? 'Save display name' : draft ? actions[draft.action].label : 'Create account'}
          </button>
        </div>
      </form>
    </dialog>
  {/if}
</section>

<style>
  .users { width: min(100% - 2rem, 74rem); margin: 2rem auto 4rem; color: var(--sl-text); }
  .heading, .search-controls, .pager, .dialog-actions, .row-actions, .chips, .metadata { display: flex; flex-wrap: wrap; gap: .65rem; align-items: center; }
  .heading { justify-content: space-between; align-items: end; margin-bottom: 1.4rem; gap: 1rem; }
  h1 { margin: .55rem 0 .3rem; font-size: clamp(1.5rem, 3vw, 2.2rem); }
  h2 { margin: 0; font-size: 1.25rem; }
  p { margin: 0; }
  .heading p, .summary, .muted { color: var(--sl-muted, #64748b); }
  .summary { margin: .95rem 0 .55rem; }
  .search { display: grid; gap: .4rem; }
  input:not([type='checkbox']), button { min-height: 2.35rem; border: 1px solid var(--sl-border, #64748b); border-radius: .55rem; padding: .4rem .65rem; font: inherit; color: inherit; background: var(--sl-surface-2, transparent); }
  input:not([type='checkbox']) { min-width: 0; width: 100%; }
  .search-controls input { flex: 1 1 min(100%, 17rem); }
  button { cursor: pointer; max-width: 100%; text-align: center; }
  button:disabled { cursor: not-allowed; opacity: .6; }
  .primary { background: var(--sl-primary-strong, #2356af); color: white; border-color: transparent; font-weight: 650; }
  button:not(:disabled):hover { filter: brightness(.93); }
  :where(button,input):focus-visible { outline: 2px solid var(--sl-primary, #3b82f6); outline-offset: 2px; }
  .accounts { display: grid; padding: 0; list-style: none; margin: 0; gap: .55rem; }
  li { display: grid; grid-template-columns: minmax(11rem, 1.2fr) minmax(9rem, .8fr) minmax(10rem, 1fr) minmax(13rem, 1.3fr); gap: .65rem 1rem; padding: .9rem; align-items: start; border: 1px solid var(--sl-border, #64748b); border-radius: .75rem; background: var(--sl-panel, var(--sl-surface-2)); }
  li > *, dialog p { min-width: 0; overflow-wrap: anywhere; }
  .identity { display: grid; gap: .25rem; }
  .metadata { flex-direction: column; align-items: start; gap: .3rem; }
  .chips { gap: .3rem; }
  .chips span { border: 1px solid var(--sl-border, #64748b); border-radius: 999px; padding: .15rem .5rem; font-size: .84rem; }
  .chips .emphasis { border-color: var(--sl-primary, #3b82f6); }
  .chips .warning, .danger { color: var(--sl-danger, #b91c1c); }
  .primary.danger { background: var(--sl-danger, #b91c1c); color: white; }
  .row-actions { margin: 0; padding: 0; border: 0; }
  .row-actions button { font-size: .88rem; }
  .pager { justify-content: center; margin-top: 1rem; }
  .notice, .alert, .empty { padding: .7rem; margin: .65rem 0; border: 1px solid var(--sl-border, #64748b); border-radius: .6rem; overflow-wrap: anywhere; }
  .alert { border-color: var(--sl-danger, #b91c1c); }
  dialog { width: min(31rem, calc(100% - 2rem)); max-width: calc(100% - 2rem); max-height: calc(100dvh - 2rem); overflow: auto; border: 1px solid var(--sl-border, #64748b); border-radius: .85rem; background: var(--sl-panel-solid, var(--sl-bg, #f8fafc)); color: var(--sl-text); padding: 1rem; }
  dialog::backdrop { background: rgb(0 0 0 / .45); }
  dialog form { display: grid; gap: .65rem; }
  .dialog-actions { justify-content: end; margin-top: .25rem; }
  .check { display: flex; gap: .45rem; align-items: center; }
  @media (max-width: 880px) { li { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (max-width: 480px) {
    .users { width: calc(100% - 1rem); margin-top: 1rem; }
    li { grid-template-columns: minmax(0, 1fr); }
    .row-actions button, .search-controls button, .pager button { min-height: 2.75rem; }
  }
</style>
