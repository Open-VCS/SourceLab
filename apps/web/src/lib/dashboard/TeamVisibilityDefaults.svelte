<script lang="ts">
  import { getTeamVisibilityDefaults, updateTeamVisibilityDefaults } from '$lib/api/team-visibility-defaults';
  import TeamDefaultField from './TeamDefaultField.svelte';

  let { teamId }: { teamId: string } = $props();
</script>

<TeamDefaultField {teamId}
  title="Visibility of new repositories"
  description="Choose the initial visibility for new repositories in this team. Existing repositories are unchanged. This default does not override the instance policy for who may make a repository public."
  label="Default repository visibility"
  noun="visibility"
  options={[{ value: 'inherit', label: 'Inherit instance default' }, { value: 'public', label: 'Public' }, { value: 'private', label: 'Private' }]}
  fetchDefault={getTeamVisibilityDefaults}
  updateDefault={updateTeamVisibilityDefaults}
  formatPolicy={(view) => ({ instance: view.instance_visibility, effective: view.effective_visibility })}
/>
