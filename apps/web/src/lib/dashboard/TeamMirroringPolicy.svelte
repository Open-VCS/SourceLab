<script lang="ts">
  import { getTeamMirroringPolicy, updateTeamMirroringPolicy } from '$lib/api/team-mirroring-policy';
  import TeamDefaultField from './TeamDefaultField.svelte';

  let { teamId }: { teamId: string } = $props();
</script>

<TeamDefaultField {teamId}
  title="Managed mirroring"
  description="Pause managed mirroring for repositories owned by this Team. Destinations, branch mappings and sync history are preserved. The instance policy still applies."
  label="Managed mirroring policy"
  noun="managed mirroring"
  setting="policy"
  options={[{ value: 'inherit', label: 'Inherit instance default' }, { value: 'paused', label: 'Pause managed mirroring' }]}
  fetchDefault={getTeamMirroringPolicy}
  updateDefault={updateTeamMirroringPolicy}
  formatPolicy={(view) => ({ instance: view.instance_mirroring, effective: view.effective_mirroring })}
/>
