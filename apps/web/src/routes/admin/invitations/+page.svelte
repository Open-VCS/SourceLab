<script lang="ts">
  import { resolve } from '$app/paths';
  import {
    createRegistrationInvite,
    listRegistrationInvites,
    revokeRegistrationInvite,
    type CreatedRegistrationInvite,
    type RegistrationInvite,
    type RegistrationInviteList,
  } from '$lib/api/registration-invitations';
  import { RequestStatusError } from '$lib/api/request';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  initialiseAuth();
  const time = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  let list = $state<RegistrationInviteList>();
  let created = $state<CreatedRegistrationInvite>();
  let pendingRevoke = $state<RegistrationInvite>();
  let email = $state('');
  let busy = $state(false);
  let loading = $state(true);
  let error = $state('');
  let notice = $state('');

  let generation = 0;
  const adminId = () => authState.isAdmin ? authState.user?.id : undefined;
  const isCurrent = (actor: string | undefined, epoch: number) =>
    !!actor && actor === adminId() && epoch === generation;

  function clearInvitations() {
    generation += 1;
    list = undefined;
    created = undefined;
    pendingRevoke = undefined;
    email = '';
    notice = '';
    busy = false;
    loading = false;
  }

  function reportError(cause: unknown, fallback: string) {
    if (cause instanceof RequestStatusError && (cause.status === 401 || cause.status === 403))
      clearInvitations();
    error = cause instanceof Error ? cause.message : fallback;
  }

  async function load(cursor: string | null = null) {
    const actor = adminId();
    if (!actor) return;
    const epoch = generation;
    loading = true;
    error = '';
    try {
      const result = await listRegistrationInvites(cursor);
      if (isCurrent(actor, epoch))
        list = cursor && list ? { ...result, items: [...list.items, ...result.items] } : result;
    } catch (cause) {
      if (isCurrent(actor, epoch)) reportError(cause, 'Could not load invitations.');
    } finally {
      if (isCurrent(actor, epoch)) loading = false;
    }
  }

  $effect(() => {
    clearInvitations();
    error = '';
    if (adminId()) void load();
    return () => { generation += 1; };
  });

  async function create(event: SubmitEvent) {
    event.preventDefault();
    const actor = adminId();
    if (!actor || busy || loading || !list?.invitations_enabled || created || !email) return;
    const epoch = generation;
    busy = true;
    notice = '';
    error = '';
    try {
      const result = await createRegistrationInvite(email);
      if (isCurrent(actor, epoch)) {
        created = result;
        email = '';
        await load();
      }
    } catch (cause) {
      if (isCurrent(actor, epoch)) reportError(cause, 'Could not create invitation.');
    } finally {
      if (isCurrent(actor, epoch)) busy = false;
    }
  }

  async function revoke() {
    const actor = adminId();
    if (!actor || busy || loading || !pendingRevoke) return;
    const epoch = generation;
    busy = true;
    notice = '';
    error = '';
    try {
      await revokeRegistrationInvite(pendingRevoke.id);
      if (!isCurrent(actor, epoch)) return;
      pendingRevoke = undefined;
      notice = 'Invitation revoked.';
      await load();
    } catch (cause) {
      if (isCurrent(actor, epoch)) reportError(cause, 'Could not revoke invitation.');
    } finally {
      if (isCurrent(actor, epoch)) busy = false;
    }
  }
</script>

<svelte:head><title>Registration invitations · SourceLab</title></svelte:head>

<section class="invitations" aria-labelledby="invitations-heading">
  <header>
    {#if authState.isAdmin}<a href={resolve('/admin/users')}>Back to users</a>{/if}
    <h1 id="invitations-heading">Registration invitations</h1>
    <p>Create a single-use code to let someone register an account. No email is sent automatically.</p>
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only instance administrators can manage registration invitations.</p>
  {:else}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    {#if notice}<p role="status">{notice}</p>{/if}
    <button type="button" disabled={busy || loading} onclick={() => void load()}>Refresh invitations</button>
    {#if loading && !list}<p role="status">Loading invitations…</p>{/if}
    {#if created}
      <section class="card" aria-labelledby="new-invite-heading">
        <h2 id="new-invite-heading">Invitation created</h2>
        <p>Share this code privately with <strong>{created.email}</strong> and tell them to enter it on this instance’s <a href={resolve('/register')}>registration page</a>. The code expires {time.format(new Date(created.expires_unix * 1000))} and cannot be retrieved later.</p>
        <label>Invitation code <input type="text" value={created.code} readonly spellcheck="false" autocomplete="off" /></label>
        <button type="button" onclick={() => { created = undefined; }}>I’ve saved the code</button>
      </section>
    {/if}
    {#if list}
      {#if list.invitations_enabled}
        {#if list.public_registration}
          <p>Public registration is on. To require invitations, disable Public registration in <a href={resolve('/admin/settings')}>Server settings</a>.</p>
        {/if}
        <form class="card" onsubmit={create}>
          <label>Invitee’s email <input type="email" maxlength="254" required bind:value={email} disabled={busy || loading || !!created} /></label>
          <button type="submit" disabled={busy || loading || !!created}>Create invitation</button>
        </form>
      {:else}
        <p>Invitation redemption is disabled. Enable Registration invitations in <a href={resolve('/admin/settings')}>Server settings</a> before issuing invitations.</p>
      {/if}
      {#if list.items.length === 0}
        <p>No registration invitations yet.</p>
      {:else}
        <ul aria-label="Registration invitations">
          {#each list.items as invitation (invitation.id)}
            <li class="card">
              <div class="summary"><strong>{invitation.email}</strong><span class="badge">{invitation.status}</span></div>
              <p>Expires {time.format(new Date(invitation.expires_unix * 1000))}.</p>
              {#if pendingRevoke?.id === invitation.id}
                <p>Revoke this code? It won’t affect any existing account.</p>
                <div class="actions">
                  <button type="button" disabled={busy} onclick={() => { pendingRevoke = undefined; }}>Cancel</button>
                  <button type="button" disabled={busy || loading} onclick={() => void revoke()}>Confirm revocation</button>
                </div>
              {:else if invitation.status === 'active'}
                <button type="button" disabled={busy} onclick={() => { pendingRevoke = invitation; }}>Revoke invitation</button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      {#if list.next_before}<button type="button" disabled={loading || busy} onclick={() => void load(list?.next_before)}>Load older invitations</button>{/if}
    {/if}
  {/if}
</section>

<style>
  .invitations { display: grid; gap: var(--space-4); width: min(100%, 62rem); margin-inline: auto; padding: var(--space-4); overflow-wrap: anywhere; }
  header, .card, label, ul { display: grid; gap: var(--space-2); min-width: 0; }
  .card { padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .summary, .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .badge { border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); padding: var(--space-1) var(--space-2); text-transform: capitalize; }
  h1, h2, p, ul { margin: 0; }
  ul { padding: 0; list-style: none; }
  a { color: var(--color-signal-1); }
  input, button { min-width: 0; min-height: 44px; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); padding: var(--space-2) var(--space-3); }
  button { justify-self: start; }
  .error { color: var(--color-status-error); }
</style>
