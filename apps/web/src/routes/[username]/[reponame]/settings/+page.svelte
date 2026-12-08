<script lang="ts">
  import SettingsPage from './SettingsPage.svelte';
  import GeneralSettings from './GeneralSettings.svelte';
</script>

<SettingsPage title="General settings" description="Manage the repository’s name and About details.">
  {#snippet children(session)}
    <GeneralSettings {session} />
  {/snippet}
</SettingsPage>
