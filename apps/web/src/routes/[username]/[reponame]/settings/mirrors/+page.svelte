<script lang="ts">
  import MirrorSettings from './MirrorSettings.svelte';
  import SettingsPage from '../SettingsPage.svelte';
</script>

<SettingsPage title="Mirrors" description="Keep branches in sync with an approved Git or Lore repository.">
  {#snippet children(session)}
    <MirrorSettings repositoryId={session.repositoryId} archived={session.settings.repository.archived} />
  {/snippet}
</SettingsPage>
