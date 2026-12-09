<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { untrack } from 'svelte';
  import {
    answerOrganisationInvitation, fetchInvitations, revokeOrganisationInvitation,
    sendOrganisationInvitation, type OrganisationInvitation,
  } from '$lib/api/organisation-invitations';
  import {
    editableOrganisationRoles, fetchOrganisationTeams, fetchOwnedOrganisations, type EditableOrganisationRole,
    type Organisation, type OrganisationTeam,
  } from '$lib/api/organisations';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import DashboardSubpage from '$lib/dashboard/DashboardSubpage.svelte';

  initialiseAuth();

  let owned = $state<Organisation[]>([]);
  let inbox = $state<OrganisationInvitation[]>([]);
  let outbox = $state<OrganisationInvitation[]>([]);
  let teams = $state<OrganisationTeam[]>([]);
  let selected = $state('');
  let teamId = $state('');
  let username = $state('');
  let role = $state<EditableOrganisationRole>('guest');
  let notice = $state('');
  let error = $state('');
  let busy = $state(false);
  let ready = $state(false);
  let acceptedOrganisation = $state('');
  let generation = 0;

  const requested = $derived(page.url.searchParams.get('organisation') ?? '');

  function details(invite: OrganisationInvitation) {
    const scope = invite.role ? `Organisation role: ${invite.role}` : 'Existing organisation role stays the same';
    if (invite.team_name) return `${scope} · Team: ${invite.team_name}`;
    return invite.team_id ? `${scope} · Team no longer available` : scope;
  }

  async function run(task: (current: () => boolean) => Promise<void>) {
    if (busy) return;
    const epoch = generation;
    const current = () => epoch === generation;
    busy = true;
    notice = '';
    error = '';
    acceptedOrganisation = '';
    try {
      await task(current);
    } catch (cause) {
      if (current()) error = cause instanceof Error ? cause.message : 'Could not update invitations.';
    } finally {
      if (current()) busy = false;
    }
  }

  async function refreshOutgoing(id: string, current: () => boolean) {
    if (!id) return;
    const [invites, index] = await Promise.all([fetchInvitations(id), fetchOrganisationTeams(id)]);
    if (!current()) return;
    outbox = invites;
    teams = index.teams;
  }

  async function load(preferred: string) {
    await run(async (current) => {
      const [received, organisations] = await Promise.all([fetchInvitations(), fetchOwnedOrganisations()]);
      if (!current()) return;
      inbox = received;
      owned = organisations;
      selected = preferred ? organisations.find((org) => org.id === preferred)?.id ?? '' : organisations[0]?.id ?? '';
      ready = true;
      teams = [];
      outbox = [];
      teamId = '';
      await refreshOutgoing(selected, current);
    });
  }

  $effect(() => {
    const preferred = requested;
    if (authState.status === 'anonymous') void goto(resolve('/sign-in'), { replaceState: true });
    else if (authState.isAuthenticated) {
      busy = false;
      untrack(() => void load(preferred));
    }
    return () => { generation++; };
  });

  async function selectOrganisation(id: string) {
    await run(async (current) => {
      selected = id;
      teams = [];
      outbox = [];
      teamId = '';
      await refreshOutgoing(id, current);
    });
  }

  async function send(event: SubmitEvent) {
    event.preventDefault();
    const org = selected;
    const recipient = username.trim();
    const team = teams.find(({ id }) => id === teamId);
    if (!org || !recipient || (teamId && !team)) return;
    await run(async (current) => {
      await sendOrganisationInvitation(org, recipient, role, team);
      if (!current()) return;
      username = '';
      role = 'guest';
      teamId = '';
      notice = `Sent an in-app invitation to ${recipient}.`;
      await refreshOutgoing(org, current);
    });
  }

  async function answer(invite: OrganisationInvitation, decision: 'accept' | 'decline') {
    await run(async (current) => {
      await answerOrganisationInvitation(invite.id, decision);
      if (!current()) return;
      inbox = inbox.filter(({ id }) => id !== invite.id);
      notice = decision === 'accept' ? `Accepted the invitation to ${invite.organisation_name}.` : `Declined the invitation to ${invite.organisation_name}.`;
      if (decision === 'accept') acceptedOrganisation = invite.organisation_id;
    });
  }

  async function revoke(invite: OrganisationInvitation) {
    await run(async (current) => {
      await revokeOrganisationInvitation(invite.organisation_id, invite.id);
      if (!current()) return;
      outbox = outbox.filter(({ id }) => id !== invite.id);
      notice = `Revoked the invitation for ${invite.recipient}.`;
    });
  }
</script>

<svelte:head><title>Organisation invitations · SourceLab</title></svelte:head>

<DashboardSubpage title="Organisation invitations" intro="Accept or decline invitations, or invite an existing account to an organisation you own.">
  <div class="links">
    <a href={resolve('/dashboard/directory')}>All organisations</a>
    <button type="button" disabled={busy} onclick={() => void load(selected || requested)}>Refresh invitations</button>
  </div>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if acceptedOrganisation}
    <p><a href={`${resolve('/dashboard/directory')}?view=organisation&id=${encodeURIComponent(acceptedOrganisation)}`}>Open organisation</a></p>
  {/if}

  <section aria-labelledby="incoming">
    <h2 id="incoming">Received invitations</h2>
    {#if !ready && busy}<p role="status">Loading invitations…</p>
    {:else if ready && !inbox.length}<p>No invitations waiting for you.</p>
    {:else if inbox.length}
      <ul aria-label="Received invitations">
        {#each inbox as invite (invite.id)}
          <li>
            <strong>{invite.organisation_name}</strong>
            <p>{details(invite)}</p>
            <p>Invited by {invite.inviter}. Expires {new Date(invite.expires_at * 1000).toLocaleString()}.</p>
            <div class="actions">
              {#if !invite.team_id || invite.team_name}
                <button type="button" class="primary" disabled={busy} onclick={() => void answer(invite, 'accept')}>Accept</button>
              {/if}
              <button type="button" disabled={busy} onclick={() => void answer(invite, 'decline')}>Decline</button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  {#if owned.length}
    <section aria-labelledby="sent">
      <h2 id="sent">Invite members</h2>
      <form onsubmit={send}>
        <label>Organisation
          <select value={selected} disabled={busy} onchange={(event) => void selectOrganisation(event.currentTarget.value)}>
            <option value="" disabled>Select an organisation</option>
            {#each owned as org (org.id)}<option value={org.id}>{org.name}</option>{/each}
          </select>
        </label>
        <label>Username
          <input bind:value={username} maxlength="255" autocomplete="off" required disabled={busy} />
        </label>
        <label>Role for new members
          <select bind:value={role} disabled={busy}>
            {#each editableOrganisationRoles as item (item)}<option value={item}>{item}</option>{/each}
          </select>
        </label>
        <label>Team (optional)
          <select bind:value={teamId} disabled={busy}>
            <option value="">No team</option>
            {#each teams as team (team.id)}<option value={team.id}>{team.name}</option>{/each}
          </select>
        </label>
        <p>The recipient must accept within seven days. Existing members keep their roles and can be invited to a team.</p>
        <button type="submit" class="primary" disabled={busy || !username.trim() || !selected}>Send invitation</button>
      </form>
      <h3>Sent invitations</h3>
      {#if !outbox.length}<p>No pending invitations for this organisation.</p>
      {:else}
        <ul aria-label="Sent invitations">
          {#each outbox as invite (invite.id)}
            <li>
              <strong>{invite.recipient}</strong>
              <p>{details(invite)}</p>
              <p>Expires {new Date(invite.expires_at * 1000).toLocaleString()}.</p>
              <button type="button" disabled={busy} onclick={() => void revoke(invite)}>Revoke invitation</button>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/if}
</DashboardSubpage>

<style>
  a { color: var(--color-signal-1); }
  button, input, select { color: var(--color-ink-1); background: var(--color-surface-1); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); font: inherit; min-width: 0; max-width: 100%; }
  button:disabled { opacity: .6; }
  .primary { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .links, .actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  section, ul, form, label { display: grid; gap: var(--space-2); min-width: 0; }
  section { margin-block: var(--space-4); }
  ul { list-style: none; padding: 0; }
  form, li { background: var(--color-surface-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); padding: var(--space-3); min-width: 0; overflow-wrap: anywhere; }
  li .actions { margin-block-start: var(--space-2); }
  h2, h3, p, ul { margin: 0; }
  p { color: var(--color-ink-2); }
  p[role='alert'] { color: var(--color-status-error); }
  form button { justify-self: start; }
</style>
