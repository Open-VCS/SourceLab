<script lang="ts">
  import { getTeamVisibilityDefaults, updateTeamVisibilityDefaults } from '$lib/api/team-visibility-defaults';
  import TeamDefaultField from './TeamDefaultField.svelte';

  let { teamId }: { teamId: string } = $props();
</script>

<TeamDefaultField {teamId}
  title="Repository visibility"
  description="Choose a default or require private repositories. The restriction blocks new public repositories and changes from private to public, including Team profile repositories. Existing public repositories stay public."
  restriction={{ label: "Require private repositories", enabled: (view) => view.require_private }}
  label="Default repository visibility"
  noun="visibility"
  options={[{ value: 'inherit', label: 'Inherit instance default' }, { value: 'public', label: 'Public' }, { value: 'private', label: 'Private' }]}
  fetchDefault={getTeamVisibilityDefaults}
  updateDefault={updateTeamVisibilityDefaults}
  formatPolicy={(view) => ({ instance: view.instance_visibility, effective: view.effective_visibility })}
/>
