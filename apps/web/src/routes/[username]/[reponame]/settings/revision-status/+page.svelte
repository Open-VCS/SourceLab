<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import StatusCredentials from './StatusCredentials.svelte';
</script>

<SettingsPage title="Revision status" description="Give an external CI system permission to report one check context for native Lore revisions in this repository. These checks do not block merges.">
  {#snippet children(session)}
    <StatusCredentials repoId={session.repositoryId}
      canIssue={session.settings.repository.provisioning_state === 'active' && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)} />
  {/snippet}
</SettingsPage>
