<script lang="ts">
  import SettingsPage from '../SettingsPage.svelte';
  import SettingsSection from '../SettingsSection.svelte';
  import VariableSettings from './VariableSettings.svelte';
</script>

<SettingsPage title="CI/CD variables" description="Manage values available to supported runners when they check out a manual pipeline or a scheduled pipeline on a protected Lore branch.">
  {#snippet children(session)}
    <SettingsSection id="repository-ci-variables" title="Repository variables">
      <VariableSettings repoId={session.repositoryId}
        canConfigure={session.settings.repository.provisioning_state === 'active' && !session.settings.repository.archived && Boolean(session.settings.repository.lore_remote_url)} />
    </SettingsSection>
  {/snippet}
</SettingsPage>
