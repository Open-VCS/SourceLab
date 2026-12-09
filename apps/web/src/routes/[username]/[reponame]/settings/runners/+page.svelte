<script lang="ts">
  import SharedRunnerRegistry from '$lib/ci/SharedRunnerRegistry.svelte';
  import RunnerGrants from '$lib/ci/RunnerGrants.svelte';
  import SettingsPage from '../SettingsPage.svelte';
  import SettingsSection from '../SettingsSection.svelte';
  import ProjectRunners from './ProjectRunners.svelte';
</script>

<SettingsPage title="Runners" description="Manage repository runners and choose which shared runners can claim jobs.">
  {#snippet children(session)}
    {@const canRegister = session.settings.repository.provisioning_state === 'active' && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)}
    <SettingsSection id="repository-docker-runners" title="Repository Docker runners">
      <SharedRunnerRegistry registrationScope={{ kind: 'repository', repositoryId: session.repositoryId }} {canRegister} />
    </SettingsSection>
    <SettingsSection id="shared-runner-access" title="Shared runner access">
      <RunnerGrants repositoryId={session.repositoryId} canConfigure={canRegister} />
    </SettingsSection>
    <ProjectRunners repoId={session.repositoryId} repoPath={session.repositoryPath} {canRegister} />
  {/snippet}
</SettingsPage>
