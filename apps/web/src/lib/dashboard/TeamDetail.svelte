<script lang="ts">
  import { resolve } from '$app/paths';
  import { tick, untrack, type Snippet } from 'svelte';
  import {
    addTeamMember, changeTeamMemberRole, editableTeamRoles, fetchTeam, fetchAccessGroups,
    fetchTeamMembers, removeTeamMember, transferTeamOwnership, type EditableTeamRole, type Team, type TeamMembership,
  } from '$lib/api/teams';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import WebhookSettings from '$lib/components/WebhookSettings.svelte';
  import { authState } from '$lib/auth.svelte';
  import DashboardSubpage from './DashboardSubpage.svelte';
  import TeamMergeGovernance from './TeamMergeGovernance.svelte';
  import TeamIssueBoard from './TeamIssueBoard.svelte';
  import TeamProjectBoard from './TeamProjectBoard.svelte';
  import TeamMilestones from './TeamMilestones.svelte';
  import AccessGroups from './AccessGroups.svelte';
  import RepositoryCreationPolicy from './RepositoryCreationPolicy.svelte';
  import TeamIssueDefaults from './TeamIssueDefaults.svelte';
  import TeamIssueIntake from './TeamIssueIntake.svelte';
  import TeamDeletionPolicy from './TeamDeletionPolicy.svelte';
  import TeamMirroringPolicy from './TeamMirroringPolicy.svelte';
  import TeamVisibilityDefaults from './TeamVisibilityDefaults.svelte';
  import TeamReportingTokens from './TeamReportingTokens.svelte';
  import TeamRepositoryQuota from './TeamRepositoryQuota.svelte';

  let { id, children, standalone = false, createAccessGroup = false, onAccessGroupRequestHandled }:
    { id: string; children: Snippet; standalone?: boolean; createAccessGroup?: boolean; onAccessGroupRequestHandled?: () => void } = $props();
  let currentTeam = $state<Team>();
  let members = $state<TeamMembership[]>([]);
  let loading = $state(true);
  let error = $state('');
  let actionError = $state('');
  let message = $state('');
  let teamNotice = $state('');
  let hasOwnedTeams = $state(false);
  let busy = $state(false);
  let section = $state<'repositories' | 'board' | 'project-board' | 'milestones' | 'members' | 'teams' | 'creation' | 'webhooks' | 'governance' | 'mirroring' | 'deletion' | 'reporting-tokens'>('repositories');
  let username = $state('');
  let role = $state<EditableTeamRole>('guest');
  let edits = $state<Record<string, EditableTeamRole>>({});
  let removal = $state<TeamMembership>();
  let removalDialog = $state<HTMLDialogElement>();
  let removalCancel = $state<HTMLButtonElement>();
  let membersButton = $state<HTMLButtonElement>();
  let removalTrigger: HTMLButtonElement | undefined;
  const dialogId = $props.id();
  let transfer = $state<string>();
  let confirmation = $state('');
  let transferInput = $state<HTMLInputElement>();
  let returnFocus: HTMLButtonElement | undefined;
  let generation = 0;
  const currentRole = $derived(members.find(({ user_id }) => user_id === authState.user?.id)?.role);
  const canManage = $derived(currentRole === 'owner');
  const roleDescription: Record<TeamMembership['role'], string> = {
    owner: 'Manages the team and its members.',
    maintainer: 'Manages projects and administers repositories.',
    developer: 'Pushes to repositories and contributes to issues.',
    reporter: 'Creates and comments on issues.',
    guest: 'Views the team and its repositories.',
  };

  async function load(teamId: string, epoch: number) {
    loading = true;
    error = '';
    try {
      const [details, accounts] = await Promise.all([fetchTeam(teamId), fetchTeamMembers(teamId)]);
      if (epoch !== generation) return;
      currentTeam = details;
      members = accounts;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not load this team.';
    } finally {
      if (epoch === generation) loading = false;
    }
  }

  $effect(() => {
    const teamId = id;
    const epoch = ++generation;
    currentTeam = undefined;
    members = [];
    section = 'repositories';
    edits = {};
    untrack(() => removalDialog?.close());
    removal = undefined;
    removalTrigger = undefined;
    transfer = undefined;
    returnFocus = undefined;
    confirmation = '';
    actionError = '';
    message = '';
    teamNotice = '';
    busy = false;
    untrack(() => void load(teamId, epoch));
    return () => { generation++; };
  });

  $effect(() => {
    if (!createAccessGroup || !currentTeam || loading || !authState.user) return;
    if (canManage) {
      teamNotice = '';
      section = 'teams';
    } else {
      teamNotice = 'Only current team owners can create access groups here.';
      onAccessGroupRequestHandled?.();
    }
  });

  $effect(() => {
    const teamId = id;
    const role = currentRole;
    const epoch = generation;
    hasOwnedTeams = false;
    let current = true;
    if (role && role !== 'owner') {
      void fetchAccessGroups(teamId, true).then(({ access_groups }) => {
        if (current && epoch === generation) hasOwnedTeams = access_groups.length > 0;
      }).catch(() => { /* Non-owners have no team navigation until verified. */ });
    }
    return () => { current = false; };
  });

  function label(entry: TeamMembership) {
    return entry.username || 'Unavailable account';
  }

  async function mutate(task: () => Promise<string>) {
    if (!canManage || busy) return;
    const epoch = generation;
    actionError = '';
    message = '';
    busy = true;
    try {
      const status = await task();
      if (epoch === generation) message = status;
    } catch (cause) {
      if (epoch === generation) actionError = cause instanceof Error ? cause.message : 'Could not update the membership.';
    } finally {
      if (epoch === generation) busy = false;
    }
  }

  async function add(event: SubmitEvent) {
    event.preventDefault();
    if (!username.trim()) return;
    const epoch = generation;
    await mutate(async () => {
      const added = await addTeamMember(id, username.trim(), role);
      if (epoch === generation) {
        members = [...members, added];
        username = '';
        role = 'guest';
      }
      return `Added ${label(added)}.`;
    });
  }

  async function change(entry: TeamMembership) {
    const next = edits[entry.id];
    if (!next || next === entry.role) return;
    const epoch = generation;
    await mutate(async () => {
      const found = await changeTeamMemberRole(id, entry.id, next);
      if (epoch === generation) {
        members = members.map((account) => account.id === entry.id ? { ...account, ...found } : account);
        delete edits[entry.id];
      }
      return `Updated ${label(entry)}’s role to ${next}.`;
    });
  }

  async function startRemoval(entry: TeamMembership, trigger: HTMLButtonElement) {
    if (!canManage || busy || removalDialog?.open) return;
    void cancelTransfer();
    actionError = '';
    message = '';
    removal = entry;
    removalTrigger = trigger;
    const epoch = generation;
    await tick();
    if (epoch === generation) removalDialog?.showModal();
  }

  function finishRemoval() {
    if (removalDialog?.open) return;
    removal = undefined;
    actionError = '';
    if (removalTrigger?.isConnected) removalTrigger.focus();
    else if (removalTrigger) membersButton?.focus();
    removalTrigger = undefined;
  }

  async function remove(event: SubmitEvent) {
    event.preventDefault();
    if (!canManage || busy || !removal || !removalDialog?.open) return;
    const entry = removal;
    const epoch = generation;
    await mutate(async () => {
      await removeTeamMember(id, entry.id);
      if (epoch === generation) members = members.filter(({ id: memberId }) => memberId !== entry.id);
      return `Removed ${label(entry)} from the team.`;
    });
    if (epoch !== generation) return;
    await tick();
    if (epoch !== generation || !removalDialog?.open) return;
    if (actionError) removalCancel?.focus();
    else removalDialog.close();
  }

  async function startTransfer(entry: TeamMembership, trigger: HTMLButtonElement) {
    confirmation = '';
    transfer = entry.id;
    returnFocus = trigger;
    await tick();
    if (transfer === entry.id) transferInput?.focus();
  }

  async function cancelTransfer(restoreFocus = false) {
    const trigger = returnFocus;
    transfer = undefined;
    confirmation = '';
    returnFocus = undefined;
    if (restoreFocus && trigger) {
      await tick();
      document.getElementById(trigger.id)?.focus();
    }
  }

  async function transferOwnership(event: SubmitEvent, entry: TeamMembership) {
    event.preventDefault();
    if (!entry.username || confirmation !== entry.username) return;
    const epoch = generation;
    await mutate(async () => {
      const { previous_owner, new_owner } = await transferTeamOwnership(id, entry.id, confirmation);
      if (epoch === generation) {
        members = members.map((member) => {
          if (member.id === previous_owner.id) return { ...member, ...previous_owner };
          if (member.id === new_owner.id) return { ...member, ...new_owner };
          return member;
        });
        edits = {};
        void cancelTransfer();
      }
      return `Transferred team ownership to ${label(new_owner)}. Your team role is now guest.`;
    });
  }
</script>

{#snippet details()}
  {#if !standalone}<p><a href={resolve('/dashboard/directory')}>All teams</a></p>{/if}
  {#if loading && !currentTeam}
    <p role="status">Loading team…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => void load(id, generation)}>Try again</button>
  {:else if currentTeam}
    {#if teamNotice}<p role="alert">{teamNotice}</p>{/if}
    <fieldset class="sections" aria-label="Team sections">
      <button type="button" aria-pressed={section === 'repositories'} onclick={() => { section = 'repositories'; }}>Repositories</button>
      <button type="button" aria-pressed={section === 'board'} onclick={() => { section = 'board'; }}>Issue board</button>
      <button type="button" aria-pressed={section === 'project-board'} onclick={() => { section = 'project-board'; }}>Project board</button>
      <button type="button" aria-pressed={section === 'milestones'} onclick={() => { section = 'milestones'; }}>Milestones</button>
      <button type="button" bind:this={membersButton} aria-pressed={section === 'members'} onclick={() => { section = 'members'; }}>Members</button>
      {#if canManage || hasOwnedTeams}
        <button type="button" aria-pressed={section === 'teams'} onclick={() => { section = 'teams'; }}>Access groups</button>
        <button type="button" aria-pressed={section === 'creation'} onclick={() => { section = 'creation'; }}>Repository creation</button>
      {/if}
      {#if canManage}
        <button type="button" aria-pressed={section === 'governance'} onclick={() => { section = 'governance'; }}>Merge policies</button>
        <button type="button" aria-pressed={section === 'deletion'} onclick={() => { section = 'deletion'; }}>Deletion policy</button>
        <button type="button" aria-pressed={section === 'mirroring'} onclick={() => { section = 'mirroring'; }}>Mirroring policy</button>
        <button type="button" aria-pressed={section === 'reporting-tokens'} onclick={() => { section = 'reporting-tokens'; }}>Reporting tokens</button>
        <button type="button" aria-pressed={section === 'webhooks'} onclick={() => { section = 'webhooks'; }}>Webhooks</button>
      {/if}
    </fieldset>
    {#if section === 'repositories'}
      {@render children()}
    {:else if section === 'board'}
      {#if canManage}{#key id}<TeamIssueIntake teamId={id} />{/key}{/if}
      {#key id}<TeamIssueBoard teamId={id} />{/key}
    {:else if section === 'project-board'}
      {#key id}<TeamProjectBoard teamId={id} />{/key}
    {:else if section === 'milestones'}
      {#key id}<TeamMilestones teamId={id} />{/key}
    {:else if section === 'governance' && canManage}
      {#key id}<TeamMergeGovernance teamId={id} />{/key}
    {:else if section === 'deletion' && canManage}
      {#key id}<TeamDeletionPolicy teamId={id} />{/key}
    {:else if section === 'mirroring' && canManage}
      {#key id}<TeamMirroringPolicy teamId={id} />{/key}
    {:else if section === 'reporting-tokens' && canManage}
      {#key id}<TeamReportingTokens teamId={id} />{/key}
    {:else if section === 'webhooks' && canManage}
      {#key id}<WebhookSettings webhookScope={{ kind: 'team', id }} />{/key}
    {:else if section === 'creation' && (canManage || hasOwnedTeams)}
      {#if canManage}{#key id}<TeamIssueDefaults teamId={id} /><TeamVisibilityDefaults teamId={id} /><TeamRepositoryQuota teamId={id} />{/key}{/if}
      {#key id}<RepositoryCreationPolicy teamId={id} />{/key}
    {:else if section === 'teams' && (canManage || hasOwnedTeams)}
      <AccessGroups {id} {members} ownedOnly={!canManage} {createAccessGroup} onCreateRequestHandled={onAccessGroupRequestHandled} />
    {:else}
      <section class="members" aria-labelledby="members-heading">
        <h2 id="members-heading">Team members</h2>
        <p>Roles apply across projects in this team. Only owners can manage memberships.</p>
        {#if canManage}
          <form class="add-member" onsubmit={add}>
            <h3>Add an existing account</h3>
            <div class="fields">
              <label>Username
                <input bind:value={username} placeholder="Exact SourceLab username" required maxlength="255" disabled={busy} />
              </label>
              <label>New member role
                <select bind:value={role} disabled={busy}>
                  {#each editableTeamRoles as option (option)}<option value={option}>{option}</option>{/each}
                </select>
              </label>
              <button class="accent" type="submit" disabled={busy || !username.trim()}>Add member</button>
            </div>
            <p>{roleDescription[role]}</p>
          </form>
        {/if}
        {#if actionError && !removal}<p role="alert">{actionError}</p>{/if}
        {#if message}<p role="status">{message}</p>{/if}
        <ul class="member-list">
          {#each members as entry (entry.id)}
            {@const who = label(entry)}
            <li>
              <div>
                <strong>{who}</strong>
                {#if entry.user_id === authState.user?.id}<span class="you">You</span>{/if}
                <span class="description">{roleDescription[entry.role]}</span>
              </div>
              {#if canManage && entry.role !== 'owner'}
                <div class="member-actions">
                  <select aria-label={`Role for ${who}`} value={edits[entry.id] ?? entry.role}
                    onchange={(event) => { const next = editableTeamRoles[event.currentTarget.selectedIndex]; if (next) edits[entry.id] = next; }} disabled={busy}>
                    {#each editableTeamRoles as option (option)}<option value={option}>{option}</option>{/each}
                  </select>
                  {#if edits[entry.id] && edits[entry.id] !== entry.role}
                    <button type="button" disabled={busy} onclick={() => void change(entry)}>Save role</button>
                  {/if}
                  <button type="button" aria-haspopup="dialog" disabled={busy}
                    onclick={(event) => void startRemoval(entry, event.currentTarget)}>Remove {who}</button>
                  {#if entry.username && entry.active !== false}
                    {#if transfer === entry.id}
                      <form class="ownership" aria-label={`Transfer ownership to ${who}`} onsubmit={(event) => transferOwnership(event, entry)}>
                        <p><strong>{who}</strong> will become a team owner. You’ll become a guest. Existing access group grants, direct repository access and repository ownership do not change.</p>
                        <label>Type <strong>{who}</strong> to confirm
                          <input bind:this={transferInput} bind:value={confirmation} disabled={busy} maxlength="255" required spellcheck="false" autocomplete="off" />
                        </label>
                        <div class="fields">
                          <button type="button" disabled={busy} onclick={() => void cancelTransfer(true)}>Cancel transfer</button>
                          <button type="submit" class="danger" disabled={busy || confirmation !== entry.username}>Confirm ownership transfer</button>
                        </div>
                      </form>
                    {:else}
                      <button type="button" disabled={busy} id={`transfer-ownership-${entry.id}`} onclick={(event) => void startTransfer(entry, event.currentTarget)}>Transfer ownership to {who}</button>
                    {/if}
                  {/if}
                </div>
              {:else}
                <span class="role">{entry.role}</span>
              {/if}
            </li>
          {/each}
        </ul>
      </section>
    {/if}
  {/if}
{/snippet}

{#if standalone}
  {#if currentRole}<p class="role-note">Your role: <strong>{currentRole}</strong></p>{/if}
  {@render details()}
{:else}
  <DashboardSubpage title={currentTeam?.name ?? 'Team'} intro={currentTeam ? `${currentTeam.slug}${currentRole ? ` · Your role: ${currentRole}` : ''}` : undefined}>
    {@render details()}
  </DashboardSubpage>
{/if}

{#if canManage}
  <dialog class="settings-dialog settings-controls overlay-glass" use:dismissOnBackdrop bind:this={removalDialog}
    aria-labelledby={`${dialogId}-remove-title`} aria-describedby={`${dialogId}-remove-description`}
    closedby={busy ? 'none' : 'closerequest'} oncancel={(event) => { if (busy) event.preventDefault(); }} onclose={finishRemoval}>
    {#if removal}
      <form onsubmit={remove}>
        <h2 id={`${dialogId}-remove-title`}>Remove {label(removal)}?</h2>
        <p id={`${dialogId}-remove-description`}>This removes access granted through this team.</p>
        {#if actionError}<p role="alert">{actionError}</p>{/if}
        <div class="settings-actions">
          <button type="button" bind:this={removalCancel} disabled={busy} onclick={() => removalDialog?.close()}>Cancel</button>
          <button type="submit" class="settings-danger" disabled={busy}>{busy ? 'Removing…' : 'Confirm removal'}</button>
        </div>
      </form>
    {/if}
  </dialog>
{/if}

<style>
  a { color: var(--color-signal-1); }
  .sections, .fields, .member-actions { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; }
  .sections { min-width: 0; margin: 0 0 var(--space-4); padding: 0; border: 0; }
  .sections button[aria-pressed='true'], .accent { background: var(--color-surface-selected); color: var(--color-signal-1); }
  h2, h3, p { margin-block: 0 var(--space-2); overflow-wrap: anywhere; }
  h2, h3 { font: 650 var(--type-subheading) var(--font-ui); }
  p, .description { color: var(--color-ink-2); }
  p[role='alert'], .danger { color: var(--color-status-error); }
  .add-member { margin-block: var(--space-3); padding: var(--space-3); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  .fields { align-items: end; }
  .fields label { display: grid; gap: var(--space-1); min-width: 0; }
  .fields label:first-child { flex: 1 1 12rem; }
  .add-member p { margin-block: var(--space-2) 0; }
  .member-list { list-style-type: none; padding: 0; margin: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  li { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); min-width: 0; padding: var(--space-3); overflow-wrap: anywhere; }
  li + li { border-top: var(--border-width) solid var(--color-line-1); }
  .description { display: block; margin-block-start: var(--space-1); font: var(--type-meta) var(--font-ui); }
  .you, .role { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-pill); padding: var(--space-1) var(--space-2); }
  .you { margin-inline-start: var(--space-2); }
  .ownership { flex: 1 1 100%; min-width: 0; display: grid; gap: var(--space-2); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-3); }
  .ownership label { display: grid; gap: var(--space-1); }
  button, select, input { max-width: 100%; min-width: 0; box-sizing: border-box; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: var(--type-body) var(--font-ui); padding: var(--space-2) var(--space-3); }
  button { cursor: pointer; }
  button:disabled { opacity: .6; cursor: not-allowed; }
</style>
