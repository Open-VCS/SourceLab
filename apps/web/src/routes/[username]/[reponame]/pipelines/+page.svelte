<script lang="ts">
  import SettingsPage from '../settings/SettingsPage.svelte';
  import ManualPipelines from './ManualPipelines.svelte';
</script>

<SettingsPage title="Pipelines" description="Run repository pipelines manually and follow their results.">
  {#snippet children(session)}
    <ManualPipelines repoId={session.repositoryId} repoPath={session.repositoryPath}
      canRun={session.settings.repository.provisioning_state === 'active' && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)} />
  {/snippet}
</SettingsPage>
