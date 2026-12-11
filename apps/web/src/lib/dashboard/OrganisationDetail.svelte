<script lang="ts">
  import { resolve } from '$app/paths';
  import { tick, untrack, type Snippet } from 'svelte';
  import {
    addOrganisationMember, changeOrganisationMemberRole, editableOrganisationRoles, fetchOrganisation, fetchOrganisationTeams,
    fetchOrganisationMembers, removeOrganisationMember, transferOrganisationOwnership, type EditableOrganisationRole, type Organisation, type OrganisationMembership,
  } from '$lib/api/organisations';
  import WebhookSettings from '$lib/components/WebhookSettings.svelte';
  import { authState } from '$lib/auth.svelte';
  import DashboardSubpage from './DashboardSubpage.svelte';
  import OrganisationMergeGovernance from './OrganisationMergeGovernance.svelte';
  import OrganisationTeams from './OrganisationTeams.svelte';
  import RepositoryCreationPolicy from './RepositoryCreationPolicy.svelte';

  let { id, children, standalone = false, createTeam = false, onTeamRequestHandled }:
    { id: string; children: Snippet; standalone?: boolean; createTeam?: boolean; onTeamRequestHandled?: () => void } = $props();
  let org = $state<Organisation>();
  let members = $state<OrganisationMembership[]>([]);
  let loading = $state(true);
  let error = $state('');
  let actionError = $state('');
  let message = $state('');
  let teamNotice = $state('');
  let hasOwnedTeams = $state(false);
  let busy = $state(false);
  let section = $state<'repositories' | 'members' | 'teams' | 'creation' | 'webhooks' | 'governance'>('repositories');
  let username = $state('');
  let role = $state<EditableOrganisationRole>('guest');
  let edits = $state<Record<string, EditableOrganisationRole>>({});
  let removal = $state<string>();
  let transfer = $state<string>();
  let confirmation = $state('');
  let transferInput = $state<HTMLInputElement>();
  let returnFocus: HTMLButtonElement | undefined;
  let generation = 0;
  const currentRole = $derived(members.find(({ user_id }) => user_id === authState.user?.id)?.role);
  const canManage = $derived(currentRole === 'owner');
  const roleDescription: Record<OrganisationMembership['role'], string> = {
    owner: 'Manages the organisation and its members.',
    maintainer: 'Manages projects and administers repositories.',
    developer: 'Pushes to repositories and contributes to issues.',
    reporter: 'Creates and comments on issues.',
    guest: 'Views the organisation and its repositories.',
  };

  async function load(orgId: string, epoch: number) {
    loading = true;
    error = '';
    try {
      const [details, accounts] = await Promise.all([fetchOrganisation(orgId), fetchOrganisationMembers(orgId)]);
      if (epoch !== generation) return;
      org = details;
      members = accounts;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not load this organisation.';
    } finally {
      if (epoch === generation) loading = false;
    }
  }

  $effect(() => {
    const orgId = id;
    const epoch = ++generation;
    org = undefined;
    members = [];
    section = 'repositories';
    edits = {};
    removal = undefined;
    transfer = undefined;
    returnFocus = undefined;
    confirmation = '';
    actionError = '';
    message = '';
    teamNotice = '';
    busy = false;
    untrack(() => void load(orgId, epoch));
    return () => { generation++; };
  });

  $effect(() => {
    if (!createTeam || !org || loading || !authState.user) return;
    if (canManage) {
      teamNotice = '';
      section = 'teams';
    } else {
      teamNotice = 'Only current organisation owners can create teams here.';
      onTeamRequestHandled?.();
    }
  });

  $effect(() => {
    const orgId = id;
    const role = currentRole;
    const epoch = generation;
    hasOwnedTeams = false;
    let current = true;
    if (role && role !== 'owner') {
      void fetchOrganisationTeams(orgId, true).then(({ teams }) => {
        if (current && epoch === generation) hasOwnedTeams = teams.length > 0;
      }).catch(() => { /* Non-owners have no team navigation until verified. */ });
    }
    return () => { current = false; };
  });

  function label(entry: OrganisationMembership) {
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
      const added = await addOrganisationMember(id, username.trim(), role);
      if (epoch === generation) {
        members = [...members, added];
        username = '';
        role = 'guest';
      }
      return `Added ${label(added)}.`;
    });
  }

  async function change(entry: OrganisationMembership) {
    const next = edits[entry.id];
    if (!next || next === entry.role) return;
    const epoch = generation;
    await mutate(async () => {
      const found = await changeOrganisationMemberRole(id, entry.id, next);
      if (epoch === generation) {
        members = members.map((account) => account.id === entry.id ? { ...account, ...found } : account);
        delete edits[entry.id];
      }
      return `Updated ${label(entry)}’s role to ${next}.`;
    });
  }

  async function remove(entry: OrganisationMembership) {
    const epoch = generation;
    await mutate(async () => {
      await removeOrganisationMember(id, entry.id);
      if (epoch === generation) {
        members = members.filter(({ id: memberId }) => memberId !== entry.id);
        removal = undefined;
      }
      return `Removed ${label(entry)} from the organisation.`;
    });
  }

  async function startTransfer(entry: OrganisationMembership, trigger: HTMLButtonElement) {
    removal = undefined;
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

  async function transferOwnership(event: SubmitEvent, entry: OrganisationMembership) {
    event.preventDefault();
    if (!entry.username || confirmation !== entry.username) return;
    const epoch = generation;
    await mutate(async () => {
      const { previous_owner, new_owner } = await transferOrganisationOwnership(id, entry.id, confirmation);
      if (epoch === generation) {
        members = members.map((member) => {
          if (member.id === previous_owner.id) return { ...member, ...previous_owner };
          if (member.id === new_owner.id) return { ...member, ...new_owner };
          return member;
        });
        edits = {};
        void cancelTransfer();
      }
      return `Transferred organisation ownership to ${label(new_owner)}. Your organisation role is now guest.`;
    });
  }
</script>

{#snippet details()}
  {#if !standalone}<p><a href={resolve('/dashboard/directory')}>All organisations</a></p>{/if}
  {#if loading && !org}
    <p role="status">Loading organisation…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => void load(id, generation)}>Try again</button>
  {:else if org}
    {#if teamNotice}<p role="alert">{teamNotice}</p>{/if}
    <fieldset class="sections" aria-label="Organisation sections">
      <button type="button" aria-pressed={section === 'repositories'} onclick={() => { section = 'repositories'; }}>Repositories</button>
      <button type="button" aria-pressed={section === 'members'} onclick={() => { section = 'members'; }}>Members</button>
      {#if canManage || hasOwnedTeams}
        <button type="button" aria-pressed={section === 'teams'} onclick={() => { section = 'teams'; }}>Teams</button>
        <button type="button" aria-pressed={section === 'creation'} onclick={() => { section = 'creation'; }}>Repository creation</button>
      {/if}
      {#if canManage}
        <button type="button" aria-pressed={section === 'governance'} onclick={() => { section = 'governance'; }}>Merge policies</button>
        <button type="button" aria-pressed={section === 'webhooks'} onclick={() => { section = 'webhooks'; }}>Webhooks</button>
      {/if}
    </fieldset>
    {#if section === 'repositories'}
      {@render children()}
    {:else if section === 'governance' && canManage}
      {#key id}<OrganisationMergeGovernance organisationId={id} />{/key}
    {:else if section === 'webhooks' && canManage}
      {#key id}<WebhookSettings webhookScope={{ kind: 'organisation', id }} />{/key}
    {:else if section === 'creation' && (canManage || hasOwnedTeams)}
      {#key id}<RepositoryCreationPolicy organisationId={id} />{/key}
    {:else if section === 'teams' && (canManage || hasOwnedTeams)}
      <OrganisationTeams {id} {members} ownedOnly={!canManage} {createTeam} onCreateRequestHandled={onTeamRequestHandled} />
    {:else}
      <section class="members" aria-labelledby="members-heading">
        <h2 id="members-heading">Organisation members</h2>
        <p>Roles apply across projects in this organisation. Only owners can manage memberships.</p>
        {#if canManage}
          <form class="add-member" onsubmit={add}>
            <h3>Add an existing account</h3>
            <div class="fields">
              <label>Username
                <input bind:value={username} placeholder="Exact SourceLab username" required maxlength="255" disabled={busy} />
              </label>
              <label>New member role
                <select bind:value={role} disabled={busy}>
                  {#each editableOrganisationRoles as option (option)}<option value={option}>{option}</option>{/each}
                </select>
              </label>
              <button class="accent" type="submit" disabled={busy || !username.trim()}>Add member</button>
            </div>
            <p>{roleDescription[role]}</p>
          </form>
        {/if}
        {#if actionError}<p role="alert">{actionError}</p>{/if}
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
                    onchange={(event) => { const next = editableOrganisationRoles[event.currentTarget.selectedIndex]; if (next) edits[entry.id] = next; }} disabled={busy}>
                    {#each editableOrganisationRoles as option (option)}<option value={option}>{option}</option>{/each}
                  </select>
                  {#if edits[entry.id] && edits[entry.id] !== entry.role}
                    <button type="button" disabled={busy} onclick={() => void change(entry)}>Save role</button>
                  {/if}
                  {#if removal !== entry.id}
                    <button type="button" disabled={busy} onclick={() => { void cancelTransfer(); removal = entry.id; }}>Remove {who}</button>
                  {:else}
                    <p class="confirm">Remove access granted through this organisation?</p>
                    <button type="button" disabled={busy} onclick={() => { removal = undefined; }}>Cancel</button>
                    <button type="button" class="danger" disabled={busy} onclick={() => void remove(entry)}>Confirm removal</button>
                  {/if}
                  {#if entry.username && entry.active !== false && removal !== entry.id}
                    {#if transfer === entry.id}
                      <form class="ownership" aria-label={`Transfer ownership to ${who}`} onsubmit={(event) => transferOwnership(event, entry)}>
                        <p><strong>{who}</strong> will become an organisation owner. You’ll become a guest. Existing team grants, direct repository access and repository ownership do not change.</p>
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
  <DashboardSubpage title={org?.name ?? 'Organisation'} intro={org ? `${org.slug}${currentRole ? ` · Your role: ${currentRole}` : ''}` : undefined}>
    {@render details()}
  </DashboardSubpage>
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
  .add-member { margin-block: var(--space-3); padding: var(--space-3); background: var(--color-surface-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  .fields { align-items: end; }
  .fields label { display: grid; gap: var(--space-1); min-width: 0; }
  .fields label:first-child { flex: 1 1 12rem; }
  .add-member p { margin-block: var(--space-2) 0; }
  .member-list { list-style-type: none; padding: 0; margin: 0; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  li { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); min-width: 0; padding: var(--space-3); overflow-wrap: anywhere; }
  li + li { border-top: 1px solid var(--color-line-1); }
  .description { display: block; margin-block-start: var(--space-1); font: var(--type-meta) var(--font-ui); }
  .you, .role { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); border: 1px solid var(--color-line-1); border-radius: var(--radius-pill); padding: var(--space-1) var(--space-2); }
  .you { margin-inline-start: var(--space-2); }
  .confirm { margin: 0; }
  .ownership { flex: 1 1 100%; min-width: 0; display: grid; gap: var(--space-2); background: var(--color-surface-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-3); }
  .ownership label { display: grid; gap: var(--space-1); }
  button, select, input { max-width: 100%; min-width: 0; box-sizing: border-box; color: var(--color-ink-1); background: var(--color-surface-1); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; padding: var(--space-2) var(--space-3); }
  button { cursor: pointer; }
  button:disabled { opacity: .6; cursor: not-allowed; }
</style>
