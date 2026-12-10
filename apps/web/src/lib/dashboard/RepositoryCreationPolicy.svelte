<script lang="ts">
  import { fetchOrganisationProjects, type Project } from '$lib/api/projects';
  import { fetchTeamCreationPolicy, saveTeamCreationPolicy, type TeamCreationPolicy } from '$lib/api/team-creation-policy';

  let { organisationId }: { organisationId: string } = $props();
  let projects = $state<Project[]>([]);
  let project = $state('');
  let team = $state('');
  let candidates = $state<TeamCreationPolicy['eligible_members']>([]);
  let selected = $state<string[]>([]);
  let policy = $state<TeamCreationPolicy>();
  let message = $state('');
  let error = $state('');
  let loading = $state(false);
  let saving = $state(false);
  let confirmation = $state(false);
  let ownerOptionsRequest: AbortController | undefined;
  const currentTeamName = $derived(policy?.teams.find((item) => item.id === policy?.team_id)?.name ?? 'Current governing team');

  $effect(() => {
    const org = organisationId;
    const c = new AbortController();
    void fetchOrganisationProjects(org, c.signal).then((items) => {
      if (!c.signal.aborted) projects = items;
    }).catch(() => { if (!c.signal.aborted) error = 'Could not load projects.'; });
    return () => c.abort();
  });

  function replaceDraft(view: TeamCreationPolicy): void {
    policy = view;
    team = view.team_id;
    candidates = view.eligible_members;
    selected = view.allowed_membership_ids.filter((id) => candidates.some((candidate) => candidate.id === id));
    confirmation = false;
  }

  $effect(() => {
    const id = project;
    const org = organisationId;
    ownerOptionsRequest?.abort();
    policy = undefined;
    error = '';
    loading = false;
    if (!id) return;
    const c = new AbortController();
    loading = true;
    void fetchTeamCreationPolicy(org, id, undefined, c.signal).then((view) => {
      if (!c.signal.aborted) replaceDraft(view);
    }).catch((cause) => {
      if (!c.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load the project policy.';
    }).finally(() => { if (!c.signal.aborted) loading = false; });
    return () => { c.abort(); ownerOptionsRequest?.abort(); };
  });

  async function choose(event: Event): Promise<void> {
    if (!policy || saving) return;
    team = (event.currentTarget as HTMLSelectElement).value;
    ownerOptionsRequest?.abort();
    selected = [];
    candidates = [];
    confirmation = false;
    error = '';
    if (!team) return;
    const c = new AbortController();
    ownerOptionsRequest = c;
    loading = true;
    try {
      const view = await fetchTeamCreationPolicy(organisationId, project, team, c.signal);
      if (c.signal.aborted) return;
      if (view.revision !== policy.revision) throw new Error('The policy changed. Select the project again to reload.');
      selected = view.allowed_membership_ids;
      candidates = view.eligible_members;
    } catch (cause) {
      if (!c.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not verify team members.';
    } finally {
      if (!c.signal.aborted) loading = false;
    }
  }

  async function save(): Promise<void> {
    if (!policy || loading || saving || !confirmation || error) return;
    saving = true;
    const id = project;
    try {
      await saveTeamCreationPolicy(organisationId, id, team, policy.revision, selected);
      replaceDraft(await fetchTeamCreationPolicy(organisationId, id));
      message = 'Repository creation policy saved.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not save the policy.';
    } finally {
      saving = false;
      confirmation = false;
    }
  }
</script>

<section class="card" aria-labelledby="creation-policy-heading">
  <h2 id="creation-policy-heading">Project repository creation</h2>
  <p>A governing team can limit creation to named, active team members. This does not change instance creation rules or grant access to existing repositories.</p>
  <label>Project
    <select bind:value={project} disabled={saving} onchange={() => { message = ''; }}>
      <option value="">Select a project</option>
      {#each projects as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
    </select>
  </label>
  {#if loading}<p role="status">Checking creation policy…</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if message}<p role="status">{message}</p>{/if}
  {#if policy}
    {#if policy.can_choose_team}
      <label>Governing team
        <select value={team} onchange={choose} disabled={loading || saving}>
          <option value="">No governing team (organisation roles)</option>
          {#each policy.teams as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
        </select>
      </label>
    {:else}
      <p>Governing team: <strong>{currentTeamName}</strong>. Only an organisation owner can change this team.</p>
    {/if}
    {#if team}
      <fieldset disabled={loading || saving || confirmation}>
        <legend>Who can create repositories</legend>
        {#each candidates as candidate (candidate.id)}
          <label class="choice"><input type="checkbox" value={candidate.id} bind:group={selected} />{candidate.username}</label>
        {:else}
          <p>No eligible active team contributors.</p>
        {/each}
      </fieldset>
      <p>An empty list blocks everyone from creating repositories here. New repositories are governed by this team and remain individually owned by their creators.</p>
    {/if}
    {#if confirmation}
      <div class="actions">
        <p>{team ? 'Save these named creation permissions?' : 'Return this project to ordinary organisation creation rules? Existing team repositories stay associated.'}</p>
        <button type="button" disabled={saving} onclick={() => void save()}>{saving ? 'Saving…' : 'Confirm policy change'}</button>
        <button type="button" disabled={saving} onclick={() => { confirmation = false; }}>Cancel</button>
      </div>
    {:else}
      <button type="button" disabled={loading || saving || Boolean(error)} onclick={() => { confirmation = true; }}>Review policy change</button>
    {/if}
  {/if}
</section>

<style>
  .card { display: grid; align-items: start; gap: .8rem; min-width: 0; }
  h2, p { margin: 0; overflow-wrap: anywhere; }
  label { display: grid; gap: .3rem; min-width: 0; }
  select { width: 100%; max-width: 28rem; min-height: 2.5rem; }
  button { justify-self: start; padding: .5rem .75rem; }
  fieldset { min-width: 0; max-height: 20rem; overflow-y: auto; }
  .choice { display: flex; align-items: center; min-height: 2rem; overflow-wrap: anywhere; }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: .7rem; }
</style>
