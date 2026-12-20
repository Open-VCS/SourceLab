<script lang="ts">
  import { getTeamIssueIntake, updateTeamIssueIntake } from '$lib/api/team-issue-intake';
  import TeamDefaultField from './TeamDefaultField.svelte';

  let { teamId }: { teamId: string } = $props();
</script>

<TeamDefaultField {teamId}
  title="New issue intake"
  description="Pause new issues across this team without changing existing issues. A team cannot reopen intake while the instance has paused it."
  label="New issue intake policy"
  noun="issue intake"
  setting="policy"
  options={[{ value: 'inherit', label: 'Inherit instance default' }, { value: 'paused', label: 'Pause new issues' }]}
  fetchDefault={getTeamIssueIntake}
  updateDefault={updateTeamIssueIntake}
  formatPolicy={(view) => ({ instance: view.instance_intake, effective: view.effective_intake })}
/>
