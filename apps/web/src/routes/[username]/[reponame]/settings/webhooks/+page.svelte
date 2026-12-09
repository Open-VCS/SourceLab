<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import WebhookSettings from '$lib/components/WebhookSettings.svelte';
</script>

<SettingsPage title="Webhooks" description="Send signed notifications to a public HTTPS receiver.">
  {#snippet children(session)}
    {#key session.repositoryId}
      <WebhookSettings webhookScope={{ kind: 'repository', id: session.repositoryId }} archived={session.settings.repository.archived} />
    {/key}
  {/snippet}
</SettingsPage>
