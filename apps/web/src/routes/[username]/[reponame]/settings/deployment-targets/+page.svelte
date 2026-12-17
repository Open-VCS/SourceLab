<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import DeploymentTargetSettings from './DeploymentTargetSettings.svelte';
</script>

<SettingsPage title="Deployment targets" description="Freeze or resume independent approvals for a named job on one protected Lore branch.">
  {#snippet children(session)}
    <DeploymentTargetSettings repoId={session.repositoryId} />
  {/snippet}
</SettingsPage>
