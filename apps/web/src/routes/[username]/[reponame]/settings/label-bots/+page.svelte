<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import LabelBotSettings from './LabelBotSettings.svelte';
</script>

<SettingsPage title="Label bots" description="Give a separate machine identity permission to add one existing label to issues in this repository.">
  {#snippet children(session)}
    <LabelBotSettings repoId={session.repositoryId} repoPath={session.repositoryPath} />
  {/snippet}
</SettingsPage>
