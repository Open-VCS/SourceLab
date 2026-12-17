<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import IssueFieldSettings from './IssueFieldSettings.svelte';
</script>

<SettingsPage title="Issue fields" description="Define optional fields that can be filled in on existing issues in this repository.">
  {#snippet children(session)}
    <IssueFieldSettings repositoryId={session.repositoryId} />
  {/snippet}
</SettingsPage>
