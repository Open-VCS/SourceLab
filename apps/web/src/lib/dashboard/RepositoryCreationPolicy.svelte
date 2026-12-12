<script lang="ts">
  import { fetchTeamProjects, type Project } from '$lib/api/projects';
  import { fetchAccessGroupCreationPolicy, saveAccessGroupCreationPolicy, type AccessGroupCreationPolicy } from '$lib/api/access-group-creation-policy';

  let { teamId }: { teamId: string } = $props();
  let projects = $state<Project[]>([]);
  let project = $state('');
  let team = $state('');
  let candidates = $state<AccessGroupCreationPolicy['eligible_members']>([]);
  let selected = $state<string[]>([]);
  let policy = $state<AccessGroupCreationPolicy>();
  let message = $state('');
  let error = $state('');
  let loading = $state(false);
  let saving = $state(false);
  let confirmation = $state(false);
  let ownerOptionsRequest: AbortController | undefined;
  const currentTeamName = $derived(policy?.access_groups.find((item) => item.id === policy?.access_group_id)?.name ?? 'Current governing access group');

  $effect(() => {
    const ownerTeamId = teamId;
    const c = new AbortController();
    void fetchTeamProjects(ownerTeamId, c.signal).then((items) => {
      if (!c.signal.aborted) projects = items;
    }).catch(() => { if (!c.signal.aborted) error = 'Could not load projects.'; });
    return () => c.abort();
  });

  function replaceDraft(view: AccessGroupCreationPolicy): void {
    policy = view;
    team = view.access_group_id;
    candidates = view.eligible_members;
    selected = view.allowed_membership_ids.filter((id) => candidates.some((candidate) => candidate.id === id));
    confirmation = false;
  }

  $effect(() => {
    const id = project;
    const ownerTeamId = teamId;
    ownerOptionsRequest?.abort();
    policy = undefined;
    error = '';
    loading = false;
    if (!id) return;
    const c = new AbortController();
    loading = true;
    void fetchAccessGroupCreationPolicy({ teamId: ownerTeamId, project: id, signal: c.signal }).then((view) => {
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
      const view = await fetchAccessGroupCreationPolicy({ teamId, project, team, signal: c.signal });
      if (c.signal.aborted) return;
      if (view.revision !== policy.revision) throw new Error('The policy changed. Select the project again to reload.');
      selected = view.allowed_membership_ids;
      candidates = view.eligible_members;
    } catch (cause) {
      if (!c.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not verify access group members.';
    } finally {
      if (!c.signal.aborted) loading = false;
    }
  }

  async function save(): Promise<void> {
    if (!policy || loading || saving || !confirmation || error) return;
    saving = true;
    const id = project;
    try {
      await saveAccessGroupCreationPolicy({ teamId, project: id, team, revision: policy.revision, members: selected });
      replaceDraft(await fetchAccessGroupCreationPolicy({ teamId, project: id }));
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
  <p>A governing access group can limit creation to named, active access group members. This does not change instance creation rules or grant access to existing repositories.</p>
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
    {#if policy.can_choose_access_group}
      <label>Governing access group
        <select value={team} onchange={choose} disabled={loading || saving}>
          <option value="">No governing access group (team roles)</option>
          {#each policy.access_groups as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
        </select>
      </label>
    {:else}
      <p>Governing access group: <strong>{currentTeamName}</strong>. Only a team owner can change this access group.</p>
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
        <p>{team ? 'Save these named creation permissions?' : 'Return this project to ordinary team creation rules? Existing governed repositories stay associated.'}</p>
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
