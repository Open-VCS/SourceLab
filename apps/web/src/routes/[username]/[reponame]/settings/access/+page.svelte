<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import CollaboratorSettings from '../CollaboratorSettings.svelte';
</script>

<SettingsPage title="Access management" description="Control who can use or administer this repository.">
  {#snippet children(session)}
    <CollaboratorSettings {session} />
  {/snippet}
</SettingsPage>
