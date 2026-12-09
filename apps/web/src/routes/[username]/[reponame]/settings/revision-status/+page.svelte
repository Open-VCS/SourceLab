<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import PullRunners from "./PullRunners.svelte";
  import StatusCredentials from './StatusCredentials.svelte';
</script>

<SettingsPage title="Revision status" description="Give an external CI system permission to report one check context for native Lore revisions in this repository. These checks can be required for web merges.">
  {#snippet children(session)}
    <PullRunners repoId={session.repositoryId}
      canIssue={session.settings.repository.provisioning_state === "active" && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)} />
    <StatusCredentials repoId={session.repositoryId}
      canIssue={session.settings.repository.provisioning_state === 'active' && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)} />
  {/snippet}
</SettingsPage>
