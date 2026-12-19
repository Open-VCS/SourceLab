<script lang="ts">
  import { getTeamDeletionPolicy, updateTeamDeletionPolicy } from '$lib/api/team-deletion-policy';
  import TeamDefaultField from './TeamDefaultField.svelte';

  let { teamId }: { teamId: string } = $props();
</script>

<TeamDefaultField {teamId}
  title="Managed deletion"
  description="Pause deletion of repositories owned by this Team through SourceLab. Archiving is unaffected. A Team cannot override an instance pause."
  label="Managed deletion policy"
  noun="managed deletion"
  setting="policy"
  options={[{ value: 'inherit', label: 'Inherit instance default' }, { value: 'paused', label: 'Pause managed deletion' }]}
  fetchDefault={getTeamDeletionPolicy}
  updateDefault={updateTeamDeletionPolicy}
  unavailable={(view) => view.applicable ? undefined : 'Deletion policy applies to shared Teams, not personal namespaces.'}
  formatPolicy={(view) => ({ instance: view.instance_deletion, effective: view.effective_deletion })}
/>
