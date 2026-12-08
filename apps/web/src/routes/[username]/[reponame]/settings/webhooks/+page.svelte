<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import WebhookSettings from './WebhookSettings.svelte';
</script>

<SettingsPage title="Webhooks" description="Send signed notifications to a public HTTPS receiver.">
  {#snippet children(session)}
    {#key session.repositoryId}
      <WebhookSettings repoId={session.repositoryId} archived={session.settings.repository.archived} />
    {/key}
  {/snippet}
</SettingsPage>
