<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import PropertyEditor from './PropertyEditor.svelte';
</script>

<SettingsPage title="Custom properties" description="Add repository-defined metadata that readers can see on the repository’s About panel.">
  {#snippet children(session)}
    <PropertyEditor repoId={session.repositoryId} />
  {/snippet}
</SettingsPage>
