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
  const publicBlocked = $derived(settings.repository.visibility !== 'public' && !instanceInfo.canMakeRepositoryPublic);
  const dirty = $derived(visibility !== settings.repository.visibility || issuesEnabled !== settings.repository.issues_enabled);

  const save = createSettingsSave(async () => {
    if (!dirty || (publicBlocked && visibility === 'public')) return;
    const current = settings.repository;
    const draft = { visibility, issuesEnabled };
    const updated = await session.update({
      ...(draft.visibility !== current.visibility ? { visibility: draft.visibility } : {}),
      ...(draft.issuesEnabled !== current.issues_enabled ? { issues_enabled: draft.issuesEnabled } : {}),
    });
    if (visibility === draft.visibility) visibility = updated.repository.visibility;
    if (issuesEnabled === draft.issuesEnabled) issuesEnabled = updated.repository.issues_enabled;
  });
</script>

<SettingsSection id="visibility" title="Visibility and features">
  <form class="settings-form" onsubmit={(event) => { event.preventDefault(); void save.submit(); }}>
    <label class="field">
      <span id="repository-visibility-label">Visibility</span>
      <select aria-labelledby="repository-visibility-label" aria-describedby={publicBlocked ? 'repository-visibility-policy' : undefined} bind:value={visibility}>
        <option value="public" disabled={publicBlocked}>Public — visible to everyone</option>
        <option value="private">Private — visible to authorised users</option>
      </select>
      {#if publicBlocked}
        <small id="repository-visibility-policy">Only instance administrators can make repositories public on this instance.</small>
      {/if}
    </label>

    <fieldset class="field field--checks">
      <legend>Repository features</legend>
      <label class="check"><input type="checkbox" bind:checked={issuesEnabled} /> Issues enabled</label>
    </fieldset>

    <SettingsSave {save} disabled={!dirty || (publicBlocked && visibility === 'public')} label="Save visibility and features" />
  </form>
</SettingsSection>

<SettingsSection id="branches" title="Branches">
  <p class="section-intro">Browse development lines and use the repository’s native Lore branch actions.</p>
  <a class="button" href={`${session.repositoryPath}/branches`}>Manage branches</a>
</SettingsSection>
