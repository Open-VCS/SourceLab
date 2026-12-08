<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import LabelSettings from '../LabelSettings.svelte';
</script>

<SettingsPage title="Label settings" description="Manage labels for categorising work in this repository.">
  {#snippet children(session)}
    <LabelSettings {session} />
  {/snippet}
</SettingsPage>
