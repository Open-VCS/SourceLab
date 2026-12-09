<script lang="ts">
  import { tick, untrack } from 'svelte';
  import SharedRunnerRegistry from '$lib/ci/SharedRunnerRegistry.svelte';
  import {
    deleteOrganisationTeam, fetchOrganisationTeams, saveOrganisationTeam, type OrganisationMembership,
    type OrganisationTeam, type OrganisationTeamRepository,
  } from '$lib/api/organisations';

  let { id, members, createTeam = false, onCreateRequestHandled }:
    { id: string; members: OrganisationMembership[]; createTeam?: boolean; onCreateRequestHandled?: () => void } = $props();
  let teams = $state<OrganisationTeam[]>([]);
  let repositories = $state<OrganisationTeamRepository[]>([]);
  let editing = $state<OrganisationTeam>();
  let runnerTeam = $state('');
  let removing = $state<OrganisationTeam>();
  let form = $state(false);
  let name = $state('');
  let membershipIds = $state<string[]>([]);
  let repositoryIds = $state<string[]>([]);
  let memberFilter = $state('');
  let repoFilter = $state('');
  let loading = $state(true);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state('');
  let status = $state('');
  let heading = $state<HTMLHeadingElement>();
  let nameInput = $state<HTMLInputElement>();
  let generation = 0;

  async function load(orgId: string, epoch: number) {
    loading = true;
    error = '';
    try {
      const result = await fetchOrganisationTeams(orgId);
      if (epoch === generation) {
        teams = result.teams;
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
    runnerTeam = '';
    const epoch = ++generation;
    void load(id, epoch);
    return () => { generation++; };
  });

  $effect(() => {
    if (!createTeam || !loaded || loading) return;
    untrack(() => {
      // Preserve a draft already open in this organisation.
      if (!form) open();
      void tick().then(() => {
        nameInput?.focus();
        onCreateRequestHandled?.();
      });
    });
  });

  function open(item?: OrganisationTeam) {
    editing = item;
    removing = undefined;
    name = item?.name ?? '';
    membershipIds = [...(item?.membership_ids ?? [])];
    repositoryIds = [...(item?.repository_ids ?? [])];
    memberFilter = '';
    repoFilter = '';
    error = '';
    status = '';
    form = true;
    void tick().then(() => nameInput?.focus());
  }

  function closeForm() {
    form = false;
    heading?.focus();
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (busy || !name.trim()) return;
    const epoch = generation;
    busy = true;
    error = '';
    status = '';
    try {
      const saved = await saveOrganisationTeam(id, name.trim(), membershipIds, repositories.filter(({ id }) => repositoryIds.includes(id)), editing);
      if (epoch !== generation) return;
      teams = [...teams.filter(({ id }) => id !== saved.id), saved].sort((a, b) => a.name.localeCompare(b.name));
      status = editing ? `Saved ${saved.name}.` : `Created ${saved.name}.`;
      closeForm();
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not save this team.';
    } finally {
      if (epoch === generation) busy = false;
    }
  }

  async function remove() {
    if (busy || !removing) return;
    const selected = removing;
    const epoch = generation;
    busy = true;
    error = '';
    status = '';
    try {
      await deleteOrganisationTeam(id, selected);
      if (epoch !== generation) return;
      teams = teams.filter(({ id }) => id !== selected.id);
      removing = undefined;
      if (runnerTeam === selected.id) runnerTeam = '';
      status = `Deleted ${selected.name}.`;
      heading?.focus();
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not delete this team.';
    } finally {
      if (epoch === generation) busy = false;
    }
  }

  const filteredMembers = $derived(members.filter((item) =>
    membershipIds.includes(item.id) || (item.username ?? '').toLowerCase().includes(memberFilter.trim().toLowerCase())));
  const filteredRepositories = $derived(repositories.filter((item) =>
    repositoryIds.includes(item.id) || `${item.project}/${item.slug}`.toLowerCase().includes(repoFilter.trim().toLowerCase())));
</script>

<section class="teams" aria-labelledby="organisation-teams-heading">
  <header>
    <div>
      <h2 id="organisation-teams-heading" tabindex="-1" bind:this={heading}>Organisation teams</h2>
      <p>Give existing organisation members write access to selected repositories. Their organisation-wide read access and any direct permissions stay the same. Teams do not grant administrator rights or bypass protected branches.</p>
    </div>
    {#if loaded && !form}
      <button type="button" onclick={() => open()} disabled={busy}>New team</button>
    {/if}
  </header>

  {#if loading}
    <p role="status">Loading teams…</p>
  {/if}
  {#if status}
    <p role="status">{status}</p>
  {/if}
  {#if error}
    <p role="alert">{error}</p>
    <button type="button" disabled={busy || loading} onclick={() => {
      form = false; removing = undefined; void load(id, generation);
    }}>Reload teams</button>
  {/if}

  {#if form}
    <form onsubmit={save}>
      <h3>{editing ? `Edit ${editing.name}` : 'Create team'}</h3>
      <p>Archiving or transferring a repository removes its team grants. Re-adding someone to the organisation does not restore previous team assignments.</p>
      <fieldset disabled={busy}>
        <label for="organisation-team-name">Team name</label>
        <input id="organisation-team-name" bind:this={nameInput} bind:value={name} required maxlength="80" />
        <div class="choices">
          <fieldset>
            <legend>Members ({membershipIds.length})</legend>
            <label>Find members <input type="search" bind:value={memberFilter} /></label>
            <div class="options">
              {#each filteredMembers as member (member.id)}
                <label><input type="checkbox" value={member.id} bind:group={membershipIds} /> {member.username ?? 'Unavailable account'} <small>{member.role}</small></label>
              {:else}
                <p>No matching organisation members.</p>
              {/each}
            </div>
          </fieldset>
          <fieldset>
            <legend>Repositories with write access ({repositoryIds.length})</legend>
            <label>Find repositories <input type="search" bind:value={repoFilter} /></label>
            <div class="options">
              {#each filteredRepositories as repository (repository.id)}
                <label><input type="checkbox" value={repository.id} bind:group={repositoryIds} /> {repository.project}/{repository.slug}</label>
              {:else}
                <p>No matching active repositories.</p>
              {/each}
            </div>
          </fieldset>
        </div>
        <div class="actions">
          <button type="submit">{editing ? 'Save team' : 'Create team'}</button>
          <button type="button" onclick={closeForm}>Cancel</button>
        </div>
      </fieldset>
    </form>
  {/if}

  {#if loaded}
    {#if teams.length === 0 && !form}
      <p>No teams yet.</p>
    {/if}
    <ul>
      {#each teams as team (team.id)}
        <li>
          <div><strong>{team.name}</strong><small>{team.membership_ids.length} {team.membership_ids.length === 1 ? 'member' : 'members'} · {team.repository_ids.length} {team.repository_ids.length === 1 ? 'repository' : 'repositories'}</small></div>
          <div class="actions">
            {#if removing?.id === team.id}
              <span>Remove this team and its write grants?</span>
              <button type="button" onclick={() => void remove()} disabled={busy}>Confirm deletion</button>
              <button type="button" onclick={() => { removing = undefined; }} disabled={busy}>Cancel deletion</button>
            {:else}
              <button type="button" aria-label={`Runners for ${team.name}`} aria-expanded={runnerTeam === team.id}
                onclick={() => { runnerTeam = runnerTeam === team.id ? '' : team.id; }} disabled={busy}>Runners</button>
              <button type="button" aria-label={`Edit ${team.name}`} onclick={() => open(team)} disabled={busy}>Edit</button>
              <button type="button" aria-label={`Delete ${team.name}`} onclick={() => { removing = team; form = false; }} disabled={busy}>Delete</button>
            {/if}
          </div>
          {#if runnerTeam === team.id}
            <div class="team-runners">
              <h3>Runners for {team.name}</h3>
              <SharedRunnerRegistry registrationScope={{ kind: 'team', organisationId: id, teamId: team.id }} />
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .teams { display: grid; gap: 0.85rem; min-width: 0; overflow-wrap: anywhere; }
  header, li, .actions { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; }
  header { justify-content: space-between; }
  header > div { flex: 1 1 25rem; }
  h2, h3, p, ul { margin: 0; }
  small { display: block; color: var(--color-ink-2); }
  form, li { padding: 0.9rem; border: 1px solid var(--color-line-1); border-radius: 0.6rem; }
  form, fieldset, label, ul { display: grid; gap: 0.55rem; min-width: 0; }
  form > fieldset { padding: 0; border: 0; margin: 0; }
  li { justify-content: space-between; }
  ul { padding: 0; }
  .team-runners { width: 100%; min-width: 0; display: grid; gap: var(--space-3); }
  .choices { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); gap: 0.7rem; }
  .choices fieldset { margin: 0; border: 1px solid var(--color-line-1); border-radius: 0.45rem; align-content: start; }
  .options { max-height: 15rem; overflow: auto; }
  .options label { display: flex; align-items: start; padding-block: 0.35rem; }
  input:not([type="checkbox"]) { box-sizing: border-box; width: 100%; min-height: 2.4rem; }
  button { min-height: 2.35rem; }
</style>
