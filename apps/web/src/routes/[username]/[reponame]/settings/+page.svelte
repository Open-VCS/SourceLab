<script lang="ts">
  import SettingsPage from './SettingsPage.svelte';
  import RepositoryIconSettings from './RepositoryIconSettings.svelte';
  import RepositoryTemplateSettings from './RepositoryTemplateSettings.svelte';
  import GeneralSettings from './GeneralSettings.svelte';
</script>

<SettingsPage title="General settings" description="Manage the repository’s name, About details, and icon.">
  {#snippet children(session)}
    <GeneralSettings {session} />
    <RepositoryIconSettings {session} />
    {#if session.settings.repository.visibility === "public" && session.settings.repository.lore_remote_url}<RepositoryTemplateSettings {session} />{/if}
  {/snippet}
</SettingsPage>
