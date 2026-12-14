<script lang="ts">
  import { getTeamIssueDefaults, type TeamIssueDefaults, updateTeamIssueDefaults } from '$lib/api/team-issue-defaults';

  let { teamId }: { teamId: string } = $props();
  let snapshot = $state<TeamIssueDefaults>();
  let choice = $state<TeamIssueDefaults['default']>('inherit');
  let error = $state('');
  let loading = $state(true);
  let saving = $state(false);
  let saved = $state(false);
  const id = $props.id();
  let generation = 0;

  async function load(team: string) {
    const epoch = ++generation;
    loading = true;
    snapshot = undefined;
    error = '';
    try {
      const view = await getTeamIssueDefaults(team);
      if (epoch !== generation) return;
      snapshot = view;
      choice = view.default;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not load the team issue default.';
    } finally {
      if (epoch === generation) loading = false;
    }
  }

  $effect(() => {
    void load(teamId);
    return () => { generation++; };
  });

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!snapshot || snapshot.default === choice || saving) return;
    const epoch = generation;
    saving = true;
    error = '';
    saved = false;
    try {
      const view = await updateTeamIssueDefaults(teamId, choice);
      if (epoch !== generation) return;
      snapshot = view;
      choice = view.default;
      saved = true;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : 'Could not save the team issue default.';
    } finally {
      if (epoch === generation) saving = false;
    }
  }
</script>

<section aria-labelledby={`${id}-title`}>
  <h2 id={`${id}-title`}>Issues in new repositories</h2>
  <p>Choose the initial issue setting for new repositories in this team. Existing repositories and their settings are unchanged.</p>
  {#if loading}<p role="status">Loading team issue default…</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if !loading && !snapshot && error}<button type="button" onclick={() => void load(teamId)}>Retry</button>{/if}
  {#if snapshot}
    <form onsubmit={save}>
      <label for={`${id}-choice`}>Default issue setting</label>
      <select id={`${id}-choice`} bind:value={choice} disabled={saving} onchange={() => { saved = false; }}>
        <option value="inherit">Inherit instance default</option>
        <option value="enabled">Enabled</option>
        <option value="disabled">Disabled</option>
      </select>
      <p>Instance default: {snapshot.instance_enabled ? 'enabled' : 'disabled'}. <strong>Effective team default: {snapshot.effective_enabled ? 'enabled' : 'disabled'}.</strong></p>
      <button type="submit" disabled={saving || choice === snapshot.default}>Save issue default</button>
      {#if saved}<p role="status">Team issue default saved.</p>{/if}
      {#if choice !== snapshot.default && !saving}<p role="status">Unsaved issue default</p>{/if}
    </form>
  {/if}
</section>

<style>
  section, form { display: grid; gap: var(--space-3); min-width: 0; }
  section { margin-bottom: var(--space-5); }
  h2, p { margin: 0; }
  select, button { width: fit-content; max-width: 100%; padding: var(--space-2) var(--space-3); }
</style>
