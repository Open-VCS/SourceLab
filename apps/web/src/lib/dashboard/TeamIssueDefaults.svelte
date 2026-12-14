<script lang="ts">
  import { getTeamIssueDefaults, updateTeamIssueDefaults } from '$lib/api/team-issue-defaults';
  import TeamDefaultField from './TeamDefaultField.svelte';

  let { teamId }: { teamId: string } = $props();
</script>

<TeamDefaultField {teamId}
  title="Issues in new repositories"
  description="Choose the initial issue setting for new repositories in this team. Existing repositories and their settings are unchanged."
  label="Default issue setting"
  noun="issue"
  options={[{ value: 'inherit', label: 'Inherit instance default' }, { value: 'enabled', label: 'Enabled' }, { value: 'disabled', label: 'Disabled' }]}
  fetchDefault={getTeamIssueDefaults}
  updateDefault={updateTeamIssueDefaults}
  formatPolicy={(view) => ({ instance: view.instance_enabled ? 'enabled' : 'disabled', effective: view.effective_enabled ? 'enabled' : 'disabled' })}
/>
