<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import SharedRunnerRegistry from '$lib/ci/SharedRunnerRegistry.svelte';
  import {
    deleteAccessGroup, fetchAccessGroups, renameOwnedAccessGroup, saveAccessGroup, type TeamMembership,
    type AccessGroup, type AccessGroupRepository,
  } from '$lib/api/teams';

  let { id, members, ownedOnly = false, createAccessGroup = false, onCreateRequestHandled }:
    { id: string; members: TeamMembership[]; ownedOnly?: boolean; createAccessGroup?: boolean; onCreateRequestHandled?: () => void } = $props();
  let teams = $state<AccessGroup[]>([]);
  let repositories = $state<AccessGroupRepository[]>([]);
  const sections = ['Members', 'Repositories', 'Runners', 'Settings'] as const;
  type Section = typeof sections[number];
  let selectedId = $state('');
  let section = $state<Section>('Members');
  let creating = $state(false);
  let removing = $state(false);
  const selected = $derived(teams.find((team) => team.id === selectedId));
  let name = $state('');
  let ownerId = $state('');
  let membershipIds = $state<string[]>([]);
  let repositoryIds = $state<string[]>([]);
  let memberFilter = $state('');
  let repoFilter = $state('');
  let loading = $state(true);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state('');
  let teamNotice = $state('');
  let heading = $state<HTMLHeadingElement>();
  let nameInput = $state<HTMLInputElement>();
  let generation = 0;

  async function load(teamId: string, epoch: number, owned = ownedOnly) {
    loading = true;
    error = '';
    try {
      const result = await fetchAccessGroups(teamId, owned);
      if (epoch === generation) {
        teams = result.access_groups;
        repositories = result.repositories;
        loaded = true;
      }
    } catch (cause) {
      if (epoch === generation) {
        loaded = false;
        error = cause instanceof Error ? cause.message : 'Could not load teams.';
      }
    } finally {
      if (epoch === generation) loading = false;
    }
  }

  $effect(() => {
    selectedId = '';
    creating = false;
    removing = false;
    busy = false;
    loaded = false;
    teamNotice = '';
    const epoch = ++generation;
    void load(id, epoch);
    return () => { generation++; };
  });

  $effect(() => {
    if (!createAccessGroup || !loaded || loading) return;
    untrack(() => {
      if (!creating) openCreate();
      void tick().then(() => {
        nameInput?.focus();
        onCreateRequestHandled?.();
      });
    });
  });

  function openCreate() {
    if (ownedOnly || !instanceInfo.canCreateAccessGroup) return;
    selectedId = '';
    creating = true;
    name = '';
    error = '';
    teamNotice = '';
    void tick().then(() => nameInput?.focus());
  }

  function openTeam(team: AccessGroup, view: Section = 'Members', confirmDelete = false) {
    selectedId = team.id;
    section = ownedOnly ? 'Settings' : view;
    creating = false;
    name = team.name;
    ownerId = team.owner_membership_id ?? '';
    membershipIds = [...team.membership_ids];
    repositoryIds = [...team.repository_ids];
    memberFilter = '';
    repoFilter = '';
    removing = confirmDelete;
    error = '';
    teamNotice = '';
    void tick().then(() => heading?.focus());
  }

  function showList() {
    selectedId = '';
    creating = false;
    removing = false;
    error = '';
    void tick().then(() => heading?.focus());
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if ((creating && !instanceInfo.canCreateAccessGroup) || busy || ((creating || section === 'Settings') && (!name || invalidName))) return;
    const team = selected;
    const view = section;
    if (!team && !creating) return;
    const epoch = generation;
    busy = true;
    error = '';
    teamNotice = '';
    try {
      const assignment = team && view === 'Settings' && ownerId !== (team.owner_membership_id ?? '') ? ownerId : undefined;
      const nextMembers = !team ? [] : view === 'Members' ? membershipIds : team.membership_ids;
      const saved = ownedOnly && team ? await renameOwnedAccessGroup(id, name, team) : await saveAccessGroup(
        id,
        !team || view === 'Settings' ? name : team.name,
        assignment && !nextMembers.includes(assignment) ? [...nextMembers, assignment] : nextMembers,
        repositories.filter(({ id }) => team && (view === 'Repositories' ? repositoryIds : team.repository_ids).includes(id)),
        team,
        assignment,
      );
      if (epoch !== generation) return;
      teams = [...teams.filter(({ id }) => id !== saved.id), saved].sort((a, b) => a.name.localeCompare(b.name));
      if (!team) openTeam(saved);
      else {
        name = saved.name;
        ownerId = saved.owner_membership_id ?? '';
        membershipIds = [...saved.membership_ids];
        repositoryIds = [...saved.repository_ids];
      }
      teamNotice = team ? `Saved ${saved.name}.` : `Created ${saved.name}.`;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not save this access group.';
    } finally {
      if (epoch === generation) busy = false;
    }
  }

  async function remove() {
    if (busy || !removing || !selected) return;
    const team = selected;
    const epoch = generation;
    busy = true;
    error = '';
    teamNotice = '';
    try {
      await deleteAccessGroup(id, team);
      if (epoch !== generation) return;
      teams = teams.filter(({ id }) => id !== team.id);
      showList();
      teamNotice = `Deleted ${team.name}.`;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not delete this access group.';
    } finally {
      if (epoch === generation) busy = false;
    }
  }

  function unchanged(before: string[], after: string[]) {
    return before.length === after.length && before.every((id) => after.includes(id));
  }

  const invalidName = $derived(name !== selected?.name && /\p{White_Space}/u.test(name));
  const dirty = $derived(selected && (!unchanged(selected.membership_ids, membershipIds)
    || !unchanged(selected.repository_ids, repositoryIds) || name !== selected.name
    || ownerId !== (selected.owner_membership_id ?? '')));

  function resetEdits() {
    if (!selected) return;
    name = selected.name;
    ownerId = selected.owner_membership_id ?? '';
    membershipIds = [...selected.membership_ids];
    repositoryIds = [...selected.repository_ids];
  }

  function ownerName(team: AccessGroup) {
    if (!team.owner_membership_id) return 'Not assigned';
    return members.find(({ id }) => id === team.owner_membership_id)?.username ?? 'Unavailable account';
  }

  function creatorName(team: AccessGroup) {
    if (!team.creator_user_id) return 'Not recorded';
    return members.find(({ user_id }) => user_id === team.creator_user_id)?.username ?? 'Former team member';
  }

  const filteredMembers = $derived(members.filter((item) =>
    membershipIds.includes(item.id) || (item.username ?? '').toLowerCase().includes(memberFilter.trim().toLowerCase())));
  const filteredRepositories = $derived(repositories.filter((item) =>
    repositoryIds.includes(item.id) || `${item.project}/${item.slug}`.toLowerCase().includes(repoFilter.trim().toLowerCase())));
</script>

{#snippet teamName()}
  <div class="field">
    <label for="team-team-name">Access group name</label>
    <input id="team-team-name" bind:this={nameInput} bind:value={name} required maxlength="80"
      aria-invalid={invalidName} aria-describedby="team-team-name-help" />
    <small id="team-team-name-help" class:error={invalidName}>
      {invalidName ? 'Remove whitespace from the access group name.' : 'New or changed names cannot contain spaces. Use hyphens to separate words.'}
    </small>
  </div>
{/snippet}

<section class="teams" aria-labelledby="access-groups-heading">
  {#if creating || selected}
    <button class="back" type="button" onclick={showList} disabled={busy || !!dirty}>
      <Icon name="arrow-left" /> All access groups
    </button>
  {/if}
  <header class="page-heading">
    <div>
      <h2 id="access-groups-heading" tabindex="-1" bind:this={heading}>
        {creating ? 'New access group' : selected?.name ?? 'Access groups'}
      </h2>
      <p>{creating
        ? 'Create an access group, then choose its members and repository access.'
        : selected
          ? ownedOnly ? 'Rename your access group. Team owners manage access, ownership and CI runners.' : 'Manage group access and CI runners.'
          : 'Use access groups to give team members write access to selected repositories.'}</p>
    </div>
    {#if loaded && !creating && !selected && !ownedOnly && instanceInfo.canCreateAccessGroup}
      <button class="control primary" type="button" onclick={openCreate} disabled={busy}>
        <Icon name="plus" /> New access group
      </button>
    {/if}
  </header>

  {#if !ownedOnly && !selected && !instanceInfo.canCreateAccessGroup}
    <p role="status">Only instance administrators can create access groups on this instance. You can still manage your existing groups.</p>
  {/if}

  {#if loading}
    <p role="status">Loading access groups…</p>
  {/if}
  {#if teamNotice}
    <p class="notice success" role="status">{teamNotice}</p>
  {/if}
  {#if error}
    <p class="notice error" role="alert">{error}</p>
    <button class="control retry" type="button" disabled={loading || busy} onclick={() => {
      showList();
      void load(id, generation);
    }}>{dirty ? 'Discard changes and reload access groups' : 'Reload access groups'}</button>
  {/if}

  {#if creating}
    <form class="panel" onsubmit={save}>
      <fieldset disabled={busy}>
        {@render teamName()}
        <div class="actions">
          <button class="control primary" type="submit" disabled={!name || invalidName || !instanceInfo.canCreateAccessGroup}>Create access group</button>
          <button class="control" type="button" onclick={showList}>Cancel</button>
        </div>
      </fieldset>
    </form>
  {:else if selected}
    <div class="workspace">
      <p class="identity">Owner: <strong>{ownerName(selected)}</strong> · Created by: <strong>{creatorName(selected)}</strong></p>
      {#if !ownedOnly}
      <nav class="sections" aria-label="Access group sections">
        {#each sections as view (view)}
          <button class="section" type="button" aria-pressed={section === view} disabled={busy || !!dirty && view !== section}
            onclick={() => { section = view; removing = false; error = ''; teamNotice = ''; }}>{view}</button>
        {/each}
      </nav>
      {/if}

      {#if section === 'Runners'}
        <section class="panel" aria-labelledby="team-runners-heading">
          <h3 id="team-runners-heading">Runners for {selected.name}</h3>
          {#key selected.id}
            <SharedRunnerRegistry registrationScope={{ kind: 'access_group', teamId: id, accessGroupId: selected.id }} />
          {/key}
        </section>
      {:else}
        <form class="panel" onsubmit={save}>
          <fieldset disabled={busy}>
            {#if section === 'Members'}
              <div>
                <h3>Access group members</h3>
                <p>Add existing team members to this group. Their team roles do not change.</p>
              </div>
              <label class="field">
                <span>Find members</span>
                <input type="search" placeholder="Search by username" bind:value={memberFilter} />
              </label>
              <ul class="options" aria-label="Team members">
                {#each filteredMembers as member (member.id)}
                  <li>
                    <label class="option">
                      <input type="checkbox" value={member.id} bind:group={membershipIds} disabled={member.id === selected.owner_membership_id} />
                      <span>{member.username ?? 'Unavailable account'}</span>
                      {#if member.id === selected.owner_membership_id}
                        <small class="badge owner-badge">Access group owner</small>
                      {/if}
                      <small class="badge">Team {member.role}</small>
                    </label>
                  </li>
                {:else}
                  <li class="empty">No matching team members.</li>
                {/each}
              </ul>
            {:else if section === 'Repositories'}
              <div>
                <h3>Repository access</h3>
                <p>Access group members get write access to selected repositories. This does not grant admin rights or bypass branch protection.</p>
              </div>
              <label class="field">
                <span>Find repositories</span>
                <input type="search" placeholder="Search by project or repository" bind:value={repoFilter} />
              </label>
              <ul class="options" aria-label="Team repositories">
                {#each filteredRepositories as repository (repository.id)}
                  <li>
                    <label class="option">
                      <input type="checkbox" value={repository.id} bind:group={repositoryIds} />
                      <span>{repository.project}/{repository.slug}</span>
                    </label>
                  </li>
                {:else}
                  <li class="empty">No matching active repositories.</li>
                {/each}
              </ul>
            {:else}
              <h3>General settings</h3>
              {@render teamName()}
              {#if !ownedOnly}
                <label class="field">
                  <span>Access group owner</span>
                  <select bind:value={ownerId} aria-describedby="team-owner-help">
                    {#if !selected.owner_membership_id}<option value="" disabled>Choose a team member</option>{/if}
                    {#each members.filter((member) => member.active !== false || member.id === selected?.owner_membership_id) as member (member.id)}
                      <option value={member.id}>{member.username ?? 'Unavailable account'}</option>
                    {/each}
                  </select>
                </label>
                <p id="team-owner-help">{selected.owner_membership_id
                  ? 'To remove the current owner, transfer ownership first. The new owner is added to the group if needed.'
                  : 'This older group has no recorded owner. Choose one explicitly to assign ownership and add them to the group.'}</p>
              {/if}
            {/if}
            <div class="actions">
              <button class="control primary" type="submit" disabled={!dirty || section === 'Settings' && (!name || invalidName) || section === 'Members' && !membershipIds.length}>
                {section === 'Members' ? 'Save members' : section === 'Repositories' ? 'Save repository access' : 'Save access group'}
              </button>
              {#if dirty}
                <p class="draft-notice">Save or discard changes before switching sections.</p>
                <button class="control" type="button" onclick={resetEdits}>Discard changes</button>
              {/if}
            </div>
          </fieldset>
        </form>
        {#if section === 'Settings' && !ownedOnly}
          <section class="panel danger-zone" aria-labelledby="team-delete-heading">
            <div>
              <h3 id="team-delete-heading">Delete access group</h3>
              <p>Access group deletion never deletes repositories. Delete any repositories created under this group’s governing policy first, even if archived. Ordinary repository access grants do not count as ownership.</p>
              {#if selected.governed_repository_count}
                <p role="status">{selected.governed_repository_count} governed {selected.governed_repository_count === 1 ? 'repository prevents' : 'repositories prevent'} deletion.</p>
              {/if}
            </div>
            <div class="actions">
              {#if removing}
                <button class="control danger" type="button" onclick={() => void remove()} disabled={busy || Boolean(selected.governed_repository_count)}>Confirm deletion</button>
                <button class="control" type="button" onclick={() => { removing = false; }} disabled={busy}>Cancel deletion</button>
              {:else}
                <button class="control danger" type="button" onclick={() => { removing = true; }} disabled={busy || !!dirty || Boolean(selected.governed_repository_count)}>
                  Delete {selected.name}
                </button>
              {/if}
            </div>
          </section>
        {/if}
      {/if}
    </div>
  {:else if loaded}
    {#if teams.length === 0}
      <div class="panel empty">
        <h3>No access groups yet</h3>
        <p>Create an access group to manage repository access for a group of members.</p>
      </div>
    {:else}
      <ul class="team-list" aria-label="Access groups">
        {#each teams as team (team.id)}
          <li>
            <button class="team-name" type="button" onclick={() => openTeam(team)} disabled={busy}>{team.name}</button>
            {#if !ownedOnly}
            <div class="team-meta">
              <span>{team.membership_ids.length} {team.membership_ids.length === 1 ? 'member' : 'members'}</span>
              <span>{team.repository_ids.length} {team.repository_ids.length === 1 ? 'repository' : 'repositories'}</span>
            </div>
            {/if}
            <span class="team-meta">Owner: {ownerName(team)}</span>
            {#if !ownedOnly}
            <button class="control" type="button" aria-label={`Runners for ${team.name}`} onclick={() => openTeam(team, 'Runners')} disabled={busy}>
              Runners
            </button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .teams, .workspace, fieldset, .panel { display: grid; gap: var(--space-4); min-width: 0; }
  .teams { overflow-wrap: anywhere; }
  .page-heading, .actions, .team-meta { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .page-heading { justify-content: space-between; }
  .page-heading > div { flex: 1 1 18rem; }
  h2, h3, p, ul { margin: 0; }
  h3 { font-size: 1rem; }
  h2:focus { outline: none; }
  p, .team-meta { color: var(--color-ink-2); }
  h2 + p, h3 + p { margin-block-start: var(--space-1); }
  fieldset { border: 0; padding: 0; margin: 0; }
  .panel, .team-list, .options { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  .panel, .notice { padding: var(--space-4); }
  .notice { border: var(--border-width) solid currentColor; border-radius: var(--radius-control); }
  .success { color: var(--color-signal-1); }
  .error, .control.danger { color: var(--color-status-error); }
  .danger-zone { border-inline-start: 2px solid var(--color-status-error); }
  .team-list, .options { padding: 0; list-style: none; }
  .options { max-block-size: 20rem; overflow: auto; }
  .team-list li { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-3); padding: var(--space-3) var(--space-4); }
  .team-list li + li, .options li + li { border-block-start: var(--border-width) solid var(--color-line-1); }
  .team-name { flex: 1 1 9rem; text-align: start; font-weight: 650; }
  .team-meta { font-size: 0.88rem; }
  .draft-notice { flex-basis: 100%; font-size: 0.88rem; }
  .option { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); min-height: 2.75rem; padding: var(--space-2) var(--space-3); cursor: pointer; }
  .option:hover { background: var(--color-surface-selected); }
  .option input { flex: none; inline-size: 1rem; block-size: 1rem; accent-color: var(--color-signal-1); }
  .option span { flex: 1 1 10rem; min-width: 0; }
  .badge { border: var(--border-width) solid var(--color-line-2); border-radius: 100vw; color: var(--color-ink-2); padding: 0 var(--space-2); }
  .empty { padding: var(--space-4); }
  .field { display: grid; gap: var(--space-1); max-width: 30rem; font-weight: 600; }
  .field input, .field select, .control { color: var(--color-ink-1); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); }
  .field small { font-weight: 400; }
  .field input, .field select { width: 100%; min-width: 0; box-sizing: border-box; font: inherit; font-weight: 400; }
  button { color: inherit; background: none; border: 0; font: inherit; cursor: pointer; }
  button:disabled { opacity: 0.55; cursor: not-allowed; }
  .control, .back, .section { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 2.5rem; }
  .back, .retry { justify-self: start; }
  .primary, .section[aria-pressed='true'] { background: var(--color-surface-selected); color: var(--color-signal-1); font-weight: 650; }
  .control.danger { border-color: currentColor; }
  .control:not(:disabled):hover { background: var(--color-surface-selected); border-color: currentColor; }
  .back:not(:disabled):hover, .team-name:hover { text-decoration: underline; }
  .back, .team-name { color: var(--color-signal-1); padding: 0; }
  .sections { display: flex; flex-wrap: wrap; gap: var(--space-1); border-block-end: var(--border-width) solid var(--color-line-1); }
  .section { padding: var(--space-2) var(--space-3); border-block-end: 2px solid transparent; }
  .section[aria-pressed='true'] { border-block-end-color: currentColor; }
  .owner-badge { background: var(--color-surface-selected); color: var(--color-signal-1); }
  .identity { font-size: 0.9rem; }
  input:focus-visible, select:focus-visible, button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
</style>
