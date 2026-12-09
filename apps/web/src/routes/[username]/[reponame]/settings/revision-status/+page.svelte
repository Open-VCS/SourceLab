<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import StatusCredentials from './StatusCredentials.svelte';
</script>

<SettingsPage title="Revision status" description="Manage CI service identities and credentials that report checks for exact native Lore revisions in this repository.">
  {#snippet children(session)}
    <StatusCredentials repoId={session.repositoryId}
      canIssue={session.settings.repository.provisioning_state === 'active' && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)} />
  {/snippet}
</SettingsPage>
