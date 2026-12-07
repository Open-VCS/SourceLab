<script lang="ts">
  import { createRepositoryLabel, deleteRepositoryLabel, listRepositoryLabels, updateRepositoryLabel, type Label } from '$lib/api/labels';
  import SettingsSection from './SettingsSection.svelte';
  import type { RepositorySettingsSession } from './settings-session.svelte';

  let { session }: { session: RepositorySettingsSession } = $props();

  let loading = $state(true);
  let loadError = $state<string | null>(null);
  let labels = $state<Label[]>([]);
  // Labels
  let labelName = $state('');
  let labelColor = $state('#1f6feb');
  let labelDescription = $state('');
  let labelBusy = $state(false);
  let labelError = $state<string | null>(null);
  let labelMessage = $state<string | null>(null);
  let editingLabelId = $state<string | null>(null);
  let editLabelName = $state('');
  let editLabelColor = $state('#1f6feb');
  let editLabelDescription = $state('');

  const resetLabelForm = (): void => {
    labelName = '';
    labelColor = '#1f6feb';
    labelDescription = '';
  };

  const sortLabels = (items: Label[]): Label[] =>
    [...items].sort((a, b) => a.name.localeCompare(b.name));

  const createLabel = async (): Promise<void> => {
    if (labelBusy) return;
    labelBusy = true;
    labelError = null;
    labelMessage = null;
    try {
      const created = await createRepositoryLabel(session.repositoryId, {
        name: labelName,
        color: labelColor,
        description: labelDescription,
      });
      labels = sortLabels([...labels, created]);
      resetLabelForm();
      labelMessage = `Created label ${created.name}.`;
    } catch (cause: unknown) {
      labelError =
        cause instanceof Error ? cause.message : 'Failed to create label';
    } finally {
      labelBusy = false;
    }
  };

  const beginEditLabel = (label: Label): void => {
    editingLabelId = label.id;
    editLabelName = label.name;
    editLabelColor = label.color;
    editLabelDescription = label.description;
    labelError = null;
    labelMessage = null;
  };

  const cancelEditLabel = (): void => {
    editingLabelId = null;
    labelError = null;
  };

  const saveEditedLabel = async (): Promise<void> => {
    if (labelBusy || !editingLabelId) return;
    labelBusy = true;
    labelError = null;
    labelMessage = null;
    try {
      const updated = await updateRepositoryLabel(session.repositoryId, editingLabelId, {
        name: editLabelName,
        color: editLabelColor,
        description: editLabelDescription,
      });
      labels = sortLabels(
        labels.map((label) => (label.id === updated.id ? updated : label)),
      );
      editingLabelId = null;
      labelMessage = `Saved label ${updated.name}.`;
    } catch (cause: unknown) {
      labelError =
        cause instanceof Error ? cause.message : 'Failed to update label';
    } finally {
      labelBusy = false;
    }
  };

  const removeLabel = async (label: Label): Promise<void> => {
    if (labelBusy) return;
    labelBusy = true;
    labelError = null;
    labelMessage = null;
    try {
      await deleteRepositoryLabel(session.repositoryId, label.id);
      labels = labels.filter((item) => item.id !== label.id);
      if (editingLabelId === label.id) editingLabelId = null;
      labelMessage = `Deleted label ${label.name}.`;
    } catch (cause: unknown) {
      labelError =
        cause instanceof Error ? cause.message : 'Failed to delete label';
    } finally {
      labelBusy = false;
    }
  };


  $effect(() => {
    let active = true;
    loading = true;
    void listRepositoryLabels(session.repositoryId)
      .then((value) => { if (active) labels = sortLabels(value); })
      .catch((cause: unknown) => { if (active) loadError = cause instanceof Error ? cause.message : 'Failed to load labels'; })
      .finally(() => { if (active) loading = false; });
    return () => { active = false; };
  });
</script>

<SettingsSection id="repository-labels" title="Repository labels">
  {#if loading}
    <p class="section-intro" role="status">Loading labels…</p>
  {:else if loadError}
    <p class="message message--error" role="alert">{loadError}</p>
  {:else}
    <p class="section-intro">
      Labels group issues and appear on issue rows and detail pages. Names must be unique within this repository.
    </p>

    <form
      class="settings-form settings-form--inline"
      onsubmit={(event) => { event.preventDefault(); void createLabel(); }}
    >
      <label class="field">
        <span>Name</span>
        <input type="text" bind:value={labelName} maxlength="64" required placeholder="bug" />
      </label>
      <label class="field field--color">
        <span>Colour</span>
        <input type="color" bind:value={labelColor} aria-label="Label colour" />
      </label>
      <label class="field field--grow">
        <span>Description</span>
        <input type="text" bind:value={labelDescription} maxlength="255" placeholder="Optional description" />
      </label>
      <button type="submit" class="button button--primary" disabled={labelBusy || labelName.trim().length === 0}>
        {labelBusy ? 'Saving…' : 'Create label'}
      </button>
    </form>

    {#if labelError}
      <p class="message message--error" role="alert">{labelError}</p>
    {:else if labelMessage}
      <p class="message message--ok" role="status">{labelMessage}</p>
    {/if}

    {#if editingLabelId}
      <form
        class="settings-form settings-form--inline edit-panel"
        aria-label="Edit label"
        onsubmit={(event) => { event.preventDefault(); void saveEditedLabel(); }}
      >
        <label class="field">
          <span>Name</span>
          <input type="text" bind:value={editLabelName} maxlength="64" required />
        </label>
        <label class="field field--color">
          <span>Colour</span>
          <input type="color" bind:value={editLabelColor} aria-label="Edited label colour" />
        </label>
        <label class="field field--grow">
          <span>Description</span>
          <input type="text" bind:value={editLabelDescription} maxlength="255" />
        </label>
        <button type="submit" class="button button--primary" disabled={labelBusy}>Save</button>
        <button type="button" class="button" disabled={labelBusy} onclick={cancelEditLabel}>Cancel</button>
      </form>
    {/if}

    <div class="table-wrap">
      <table class="collaborator-table">
        <thead>
          <tr><th scope="col">Colour</th><th scope="col">Name</th><th scope="col">Description</th><th scope="col"><span class="visually-hidden">Actions</span></th></tr>
        </thead>
        <tbody>
          {#if labels.length === 0}
            <tr><td colspan="4" class="empty">No labels yet.</td></tr>
          {:else}
            {#each labels as label (label.id)}
              <tr>
                <td><span class="color-swatch" style="background: {label.color};"></span></td>
                <td>{label.name}</td>
                <td>{label.description || '—'}</td>
                <td class="row-actions">
                  <button type="button" class="button button--small" disabled={labelBusy} onclick={() => beginEditLabel(label)}>Edit</button>
                  <button type="button" class="button button--small button--danger" disabled={labelBusy} onclick={() => void removeLabel(label)}>Delete</button>
                </td>
              </tr>
            {/each}
          {/if}
        </tbody>
      </table>
    </div>
  {/if}
</SettingsSection>
