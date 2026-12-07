<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import RepositoryControls from '../RepositoryControls.svelte';
  import RepositoryDanger from '../RepositoryDanger.svelte';
</script>

<SettingsPage title="Repository settings" description="Manage repository visibility, available features, branches, and lifecycle.">
  {#snippet children(session)}
    <RepositoryControls {session} />
    <RepositoryDanger {session} />
  {/snippet}
</SettingsPage>
