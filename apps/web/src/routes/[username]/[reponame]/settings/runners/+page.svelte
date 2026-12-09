<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import ProjectRunners from './ProjectRunners.svelte';
</script>

<SettingsPage title="Runners" description="Register project runners independently of branches and pipeline runs.">
  {#snippet children(session)}
    <ProjectRunners repoId={session.repositoryId} repoPath={session.repositoryPath}
      canRegister={session.settings.repository.provisioning_state === 'active' && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)} />
  {/snippet}
</SettingsPage>
