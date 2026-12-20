<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { untrack } from 'svelte';
  import {
    answerTeamInvitation, fetchInvitations, revokeTeamInvitation,
    sendTeamInvitation, type TeamInvitation,
  } from '$lib/api/team-invitations';
  import {
    editableTeamRoles, fetchAccessGroups, fetchOwnedTeams, type EditableTeamRole,
    type Team, type AccessGroup,
  } from '$lib/api/teams';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import DashboardSubpage from '$lib/dashboard/DashboardSubpage.svelte';
  import { formatDateTime } from '$lib/format-date';

  initialiseAuth();

  let owned = $state<Team[]>([]);
  let inbox = $state<TeamInvitation[]>([]);
  let outbox = $state<TeamInvitation[]>();
  let outgoingError = $state('');
  let sentHeading = $state<HTMLHeadingElement>();
  let teams = $state<AccessGroup[]>([]);
  let selected = $state('');
  let teamId = $state('');
  let username = $state('');
  let role = $state<EditableTeamRole>('guest');
  let notice = $state('');
  let error = $state('');
  let busy = $state(false);
  let ready = $state(false);
  let acceptedTeam = $state('');
  let generation = 0;

  const requested = $derived(page.url.searchParams.get('team') ?? '');

  function details(invite: TeamInvitation) {
    const scope = invite.role ? `Team role: ${invite.role}` : 'Existing team role stays the same';
    if (invite.access_group_name) return `${scope} · Access group: ${invite.access_group_name}`;
    return invite.access_group_id ? `${scope} · Access group no longer available` : scope;
  }

  async function run(task: (current: () => boolean) => Promise<void>) {
    if (busy) return;
    const epoch = generation;
    const current = () => epoch === generation;
    busy = true;
    notice = '';
    error = '';
    acceptedTeam = '';
    try {
      await task(current);
    } catch (cause) {
      if (current()) error = cause instanceof Error ? cause.message : 'Could not update invitations.';
    } finally {
      if (current()) busy = false;
    }
  }

  async function refreshOutgoing(id: string, current: () => boolean) {
    selected = id;
    teams = [];
    teamId = '';
    outbox = undefined;
    outgoingError = '';
    if (!id) return;
    try {
      const [invites, index] = await Promise.all([fetchInvitations(id), fetchAccessGroups(id)]);
      if (!current()) return;
      outbox = invites;
      teams = index.access_groups;
    } catch (cause) {
      if (current()) outgoingError = cause instanceof Error ? cause.message : 'Could not load sent invitations and access groups.';
    }
  }

  async function load(preferred: string) {
    await run(async (current) => {
      const [received, ownedTeams] = await Promise.all([fetchInvitations(), fetchOwnedTeams()]);
      if (!current()) return;
      inbox = received;
      owned = ownedTeams;
      const id = preferred ? ownedTeams.find((team) => team.id === preferred)?.id ?? '' : ownedTeams[0]?.id ?? '';
      ready = true;
      await refreshOutgoing(id, current);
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

  function selectTeam(id: string) {
    return run((current) => refreshOutgoing(id, current));
  }

  function retryOutgoing() {
    sentHeading?.focus();
    void selectTeam(selected);
  }

  async function send(event: SubmitEvent) {
    event.preventDefault();
    const selectedTeam = selected;
    const recipient = username.trim();
    const team = teams.find(({ id }) => id === teamId);
    if (!selectedTeam || !outbox || !recipient || (teamId && !team)) return;
    await run(async (current) => {
      await sendTeamInvitation(selectedTeam, recipient, role, team);
      if (!current()) return;
      username = '';
      role = 'guest';
      notice = `Sent an in-app invitation to ${recipient}.`;
      await refreshOutgoing(selectedTeam, current);
    });
  }

  async function answer(invite: TeamInvitation, decision: 'accept' | 'decline') {
    await run(async (current) => {
      await answerTeamInvitation(invite.id, decision);
      if (!current()) return;
      inbox = inbox.filter(({ id }) => id !== invite.id);
      notice = decision === 'accept' ? `Accepted the invitation to ${invite.team_name}.` : `Declined the invitation to ${invite.team_name}.`;
      if (decision === 'accept') acceptedTeam = invite.team_id;
    });
  }

  async function revoke(invite: TeamInvitation) {
    await run(async (current) => {
      await revokeTeamInvitation(invite.team_id, invite.id);
      if (!current()) return;
      outbox = outbox?.filter(({ id }) => id !== invite.id);
      notice = `Revoked the invitation for ${invite.recipient}.`;
    });
  }
</script>

<svelte:head><title>Team invitations · SourceLab</title></svelte:head>

<DashboardSubpage title="Team invitations" intro="Accept or decline invitations, or invite an existing account to a team you own.">
  <div class="links">
    <a href={resolve('/dashboard/directory')}>All teams</a>
    <button type="button" disabled={busy} onclick={() => void load(selected || requested)}>Refresh invitations</button>
  </div>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if acceptedTeam}
    <p><a href={`${resolve('/dashboard/directory')}?view=team&id=${encodeURIComponent(acceptedTeam)}`}>Open team</a></p>
  {/if}

  <section aria-labelledby="incoming">
    <h2 id="incoming">Received invitations</h2>
    {#if !ready && busy}<p role="status">Loading invitations…</p>
    {:else if ready && !inbox.length}<p>No invitations waiting for you.</p>
    {:else if inbox.length}
      <ul aria-label="Received invitations">
        {#each inbox as invite (invite.id)}
          <li>
            <strong>{invite.team_name}</strong>
            <p>{details(invite)}</p>
            <p>Invited by {invite.inviter}. Expires {formatDateTime(invite.expires_at * 1000)}.</p>
            <div class="actions">
              {#if !invite.access_group_id || invite.access_group_name}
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
        <label>Team
          <select value={selected} disabled={busy} onchange={(event) => void selectTeam(event.currentTarget.value)}>
            <option value="" disabled>Select a team</option>
            {#each owned as selectedTeam (selectedTeam.id)}<option value={selectedTeam.id}>{selectedTeam.name}</option>{/each}
          </select>
        </label>
        <label>Username
          <input bind:value={username} maxlength="255" autocomplete="off" required disabled={busy} />
        </label>
        <label>Role for new members
          <select bind:value={role} disabled={busy}>
            {#each editableTeamRoles as item (item)}<option value={item}>{item}</option>{/each}
          </select>
        </label>
        <label>Access group (optional)
          <select bind:value={teamId} disabled={busy || !outbox}>
            <option value="">{outbox ? 'No access group' : 'Access groups unavailable'}</option>
            {#each teams as team (team.id)}<option value={team.id}>{team.name}</option>{/each}
          </select>
        </label>
        <p>The recipient must accept before the expiry shown on the invitation. Existing members keep their roles and can be invited to an access group.</p>
        <button type="submit" class="primary" disabled={busy || !username.trim() || !outbox}>Send invitation</button>
      </form>
      <h3 bind:this={sentHeading} tabindex="-1">Sent invitations</h3>
      {#if !selected}<p>Select a team to view sent invitations.</p>
      {:else if outgoingError}
        <p role="alert">{outgoingError}</p>
        <div class="actions">
          <button type="button" disabled={busy} onclick={retryOutgoing}>Retry sent invitations</button>
        </div>
      {:else if !outbox}<p role="status">Loading sent invitations and access groups…</p>
      {:else if !outbox.length}<p>No pending invitations for this team.</p>
      {:else}
        <ul aria-label="Sent invitations">
          {#each outbox as invite (invite.id)}
            <li>
              <strong>{invite.recipient}</strong>
              <p>{details(invite)}</p>
              <p>Expires {formatDateTime(invite.expires_at * 1000)}.</p>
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
  button, input, select { color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); font: inherit; min-width: 0; max-width: 100%; }
  button:disabled { opacity: .6; }
  .primary { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .links, .actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  section, ul, form, label { display: grid; gap: var(--space-2); min-width: 0; }
  section { margin-block: var(--space-4); }
  ul { list-style: none; padding: 0; }
  form, li { background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); padding: var(--space-3); min-width: 0; overflow-wrap: anywhere; }
  li .actions { margin-block-start: var(--space-2); }
  h2, h3, p, ul { margin: 0; }
  p { color: var(--color-ink-2); }
  p[role='alert'] { color: var(--color-status-error); }
  form button { justify-self: start; }
</style>
