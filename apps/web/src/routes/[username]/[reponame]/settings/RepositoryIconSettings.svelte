<script lang="ts">
  import { resetRepositoryIcon, saveRepositoryIcon } from '$lib/api/repository-icon';
  import RepositoryAvatar from '$lib/components/RepositoryAvatar.svelte';
  import { readRepositoryIcon } from '$lib/repositories/icon-upload';
  import SettingsSection from './SettingsSection.svelte';
  import type { RepositorySettingsSession } from './settings-session.svelte';

  let { session }: { session: RepositorySettingsSession } = $props();
  const repo = $derived(session.settings.repository);
  let data = $state('');
  let filename = $state('');
  let busy = $state(false);
  let feedback = $state('');
  let error = $state('');

  async function select(input: HTMLInputElement): Promise<void> {
    const file = input.files?.[0];
    input.value = '';
    if (!file || busy) return;
    data = '';
    filename = '';
    error = '';
    feedback = '';
    busy = true;
    try {
      data = await readRepositoryIcon(file);
      filename = file.name;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not read the file.';
    } finally {
      busy = false;
    }
  }

  async function change(remove: boolean): Promise<void> {
    if (busy || (!remove && !data)) return;
    error = '';
    feedback = '';
    busy = true;
    try {
      if (remove) {
        await resetRepositoryIcon(session.repositoryId);
        session.applyIconVersion(undefined);
      } else {
        session.applyIconVersion(await saveRepositoryIcon(session.repositoryId, data));
      }
      data = '';
      filename = '';
      feedback = remove ? 'Repository icon removed.' : 'Repository icon saved.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Unable to save the repository icon.';
    } finally {
      busy = false;
    }
  }
</script>

<SettingsSection id="repository-icon" title="Repository icon">
  <div class="current">
    <span class="avatar" aria-hidden="true"><RepositoryAvatar slug={repo.slug} repositoryId={repo.id} version={repo.icon_version} /></span>
    <span>{repo.icon_version ? 'Using a custom icon' : 'Using repository initials'}</span>
  </div>
  <form class="settings-form" onsubmit={(event) => { event.preventDefault(); void change(false); }}>
    <label class="field">
      <span>Choose a repository icon</span>
      <input type="file" accept="image/png,image/jpeg,.png,.jpeg,.jpg" aria-describedby="repository-icon-constraints"
        onchange={(event) => void select(event.currentTarget)} disabled={busy} />
      <span class="help" id="repository-icon-constraints">
        PNG or JPEG only. Up to 64 KiB and 512 pixels on each side. Anyone who can view this repository can see its icon.
      </span>
    </label>
    {#if filename}<p class="help">Selected {filename}.</p>{/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    {#if feedback}<p role="status">{feedback}</p>{/if}
    <div class="icon-actions">
      <button class="button button--primary" type="submit" disabled={busy || !data}>Save icon</button>
      {#if repo.icon_version}
        <button class="button" type="button" disabled={busy} onclick={() => void change(true)}>Use repository initials</button>
      {/if}
    </div>
  </form>
</SettingsSection>

<style>
  .current, .icon-actions { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .current { margin-bottom: var(--space-4); }
  .avatar { width: 48px; height: 48px; display: grid; place-items: center; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-selected); color: var(--color-signal-1); font: 650 var(--type-subheading) var(--font-ui); }
  input { width: 100%; min-width: 0; max-width: 100%; }
  .error { color: var(--color-status-error); }
</style>
