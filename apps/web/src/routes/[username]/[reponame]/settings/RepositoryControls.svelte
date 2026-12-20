<script lang="ts">
  import { untrack } from 'svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import SettingsSave from './SettingsSave.svelte';
  import SettingsSection from './SettingsSection.svelte';
  import { createSettingsSave, type RepositorySettingsSession } from './settings-session.svelte';

  let { session }: { session: RepositorySettingsSession } = $props();
  const settings = $derived(session.settings);

  let visibility = $state(untrack(() => settings.repository.visibility));
  let issuesEnabled = $state(untrack(() => settings.repository.issues_enabled));
  let pauseNewIssues = $state(untrack(() => settings.issue_intake?.repository_paused ?? false));
  const readOnly = $derived(instanceInfo.readOnly);
  const publicBlocked = $derived(!readOnly && settings.repository.visibility !== 'public' && (settings.team_requires_private || !instanceInfo.canMakeRepositoryPublic));
  const dirty = $derived(visibility !== settings.repository.visibility || issuesEnabled !== settings.repository.issues_enabled ||
    (settings.issue_intake !== undefined && pauseNewIssues !== settings.issue_intake.repository_paused));

  const save = createSettingsSave(async () => {
    if (!dirty || readOnly || (publicBlocked && visibility === 'public')) return;
    const current = settings.repository;
    const draft = { visibility, issuesEnabled, pauseNewIssues };
    const updated = await session.update({
      ...(draft.visibility !== current.visibility ? { visibility: draft.visibility } : {}),
      ...(draft.issuesEnabled !== current.issues_enabled ? { issues_enabled: draft.issuesEnabled } : {}),
      ...(settings.issue_intake && draft.pauseNewIssues !== settings.issue_intake.repository_paused ? { pause_new_issues: draft.pauseNewIssues } : {}),
    });
    if (visibility === draft.visibility) visibility = updated.repository.visibility;
    if (issuesEnabled === draft.issuesEnabled) issuesEnabled = updated.repository.issues_enabled;
    if (pauseNewIssues === draft.pauseNewIssues && updated.issue_intake) pauseNewIssues = updated.issue_intake.repository_paused;
  });
</script>

<SettingsSection id="visibility" title="Visibility and features">
  {#if readOnly}
    <p id="repository-visibility-readonly" class="section-intro" role="status">This SourceLab instance is read-only. Repository visibility and features cannot be changed.</p>
  {/if}
  <form class="settings-form" onsubmit={(event) => { event.preventDefault(); void save.submit(); }}>
    <label class="field">
      <span id="repository-visibility-label">Visibility</span>
      <select aria-labelledby="repository-visibility-label" aria-describedby={readOnly ? 'repository-visibility-readonly' : publicBlocked ? 'repository-visibility-policy' : undefined} disabled={readOnly} bind:value={visibility}>
        <option value="public" disabled={publicBlocked}>Public — visible to everyone</option>
        <option value="private">Private — visible to authorised users</option>
      </select>
      {#if publicBlocked}
        <small id="repository-visibility-policy">{settings.team_requires_private ? "This Team requires private repositories." : "Only instance administrators can make repositories public on this instance."}</small>
      {/if}
    </label>

    <fieldset class="field field--checks" disabled={readOnly} aria-describedby={readOnly ? 'repository-visibility-readonly' : undefined}>
      <legend>Repository features</legend>
      <label class="check"><input type="checkbox" bind:checked={issuesEnabled} /> Issues enabled</label>
      {#if settings.issue_intake}
        <label class="check">
          <input type="checkbox" bind:checked={pauseNewIssues} aria-describedby="repository-issue-intake" /> Pause new issues
        </label>
        <small id="repository-issue-intake">
          {#if settings.issue_intake.inherited_restriction}
            {settings.issue_intake.inherited_restriction} Clearing the repository pause keeps that restriction.
          {:else}
            Clearing the repository pause inherits the Team and instance policy. Existing issues stay available while intake is paused.
          {/if}
        </small>
      {/if}
    </fieldset>

    <SettingsSave {save} disabled={!dirty || readOnly || (publicBlocked && visibility === 'public')} label="Save visibility and features" />
  </form>
</SettingsSection>

<SettingsSection id="branches" title="Branches">
  <p class="section-intro">Browse development lines and use the repository’s native Lore branch actions.</p>
  <a class="button" href={`${session.repositoryPath}/branches`}>Manage branches</a>
</SettingsSection>
