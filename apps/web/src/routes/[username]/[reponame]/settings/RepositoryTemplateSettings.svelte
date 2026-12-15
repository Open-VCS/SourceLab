<script lang="ts">
  import { fetchRepositoryTemplateSharing, type RepositoryTemplateSharing, saveRepositoryTemplateSharing } from '$lib/api/repository-templates';
  import SettingsSave from './SettingsSave.svelte';
  import SettingsSection from './SettingsSection.svelte';
  import { createSettingsSave, type RepositorySettingsSession } from './settings-session.svelte';

  let { session }: { session: RepositorySettingsSession } = $props();
  let current = $state<RepositoryTemplateSharing>();
  let enabled = $state(false);
  let error = $state('');
  let retry = $state(0);

  $effect(() => {
    const repository = session.repositoryId;
    void retry;
    const control = new AbortController();
    current = undefined;
    error = '';
    void fetchRepositoryTemplateSharing(repository, control.signal).then((result) => {
      if (control.signal.aborted) return;
      current = result;
      enabled = result.enabled;
    }).catch((reason) => {
      if (!control.signal.aborted) error = reason instanceof Error ? reason.message : 'Could not load sharing settings.';
    });
    return () => control.abort();
  });

  const save = createSettingsSave(async () => {
    if (!current || current.read_only || (!current.available && enabled)) return;
    current = await saveRepositoryTemplateSharing(session.repositoryId, enabled, current.generation);
    enabled = current.enabled;
  });
</script>

<SettingsSection id="repository-template" title="Repository template">
  <form class="settings-form" onsubmit={(event) => { event.preventDefault(); void save.submit(); }}>
    <p class="section-intro">Let signed-in users copy files from this public repository into a new repository. History, reviews and settings are not copied. Changing visibility or archiving the repository turns sharing off.</p>
    {#if error}
      <p role="alert">{error}</p>
      <button class="button button--secondary" type="button" onclick={() => { retry++; }}>Reload template settings</button>
    {:else if current}
      {#if current.read_only}
        <p role="status">This instance is read-only.</p>
      {:else if !current.available}
        <p role="status">Only active public Lore repositories can be shared as templates.</p>
      {/if}
      <label class="field">
        <span>Share as a template</span>
        <input type="checkbox" bind:checked={enabled} disabled={current.read_only || (!current.available && !enabled) || save.submitting} />
      </label>
      <SettingsSave {save} disabled={current.read_only || enabled === current.enabled} label="Save template sharing" />
      {#if save.failed}<button type="button" class="button button--secondary" onclick={() => { retry++; }}>Reload template settings</button>{/if}
    {:else}
      <p role="status">Loading template settings…</p>
    {/if}
  </form>
</SettingsSection>
