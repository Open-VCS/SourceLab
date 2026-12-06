<script lang="ts">
  // biome-ignore-all lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  import { goto } from '$app/navigation';
  import { page } from '$app/state';

  import { fetchRepositoryByOwnerAndSlug } from '$lib/api/repos';
  import {
    createRepositoryLabel,
    createRepositoryMilestone,
    deleteRepositoryLabel,
    deleteRepositoryMilestone,
    listRepositoryLabels,
    listRepositoryMilestones,
    updateRepositoryLabel,
    updateRepositoryMilestone,
    type Label,
    type Milestone,
    type MilestoneState,
  } from '$lib/api/labels';
  import {
    addCollaborator,
    archiveRepository,
    deleteRepository,
    fetchRepositorySettings,
    removeCollaborator,
    searchUsers,
    transferRepository,
    unarchiveRepository,
    updateCollaborator,
    updateRepositorySettings,
    type Collaborator,
    type CollaboratorRole,
    type RepositorySettings,
    type UserSummary,
  } from '$lib/api/settings';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  // biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
  import Icon from '$lib/components/Icon.svelte';
  // biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
  import RepositoryNav from '$lib/components/RepositoryNav.svelte';
  import { repositorySectionFromPath } from '$lib/repositories/navigation';

  initialiseAuth();

  const username = $derived(page.params.username);
  const reponame = $derived(page.params.reponame);

  let loading = $state(true);
  let error = $state<string | null>(null);
  let settings = $state<RepositorySettings | null>(null);
  let repositoryId = $state('');
  let labels = $state<Label[]>([]);
  let milestones = $state<Milestone[]>([]);

  // General form
  let slug = $state('');
  let description = $state('');
  let visibility = $state<'public' | 'private'>('private');
  let issuesEnabled = $state(true);
  let pullsEnabled = $state(true);
  let saving = $state(false);
  let saveMessage = $state<string | null>(null);
  let saveError = $state<string | null>(null);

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

  // Milestones
  let milestoneTitle = $state('');
  let milestoneDescription = $state('');
  let milestoneDueDate = $state('');
  let milestoneBusy = $state(false);
  let milestoneError = $state<string | null>(null);
  let milestoneMessage = $state<string | null>(null);
  let editingMilestoneId = $state<string | null>(null);
  let editMilestoneTitle = $state('');
  let editMilestoneDescription = $state('');
  let editMilestoneDueDate = $state('');
  let editMilestoneState = $state<MilestoneState>('open');

  // Collaborators
  let userQuery = $state('');
  let userResults = $state<UserSummary[]>([]);
  let userSearchAttempted = $state(false);
  let searching = $state(false);
  let collaboratorError = $state<string | null>(null);
  let collaboratorBusy = $state(false);

  // Dialogs
  type Dialog = 'archive' | 'unarchive' | 'transfer' | 'delete' | null;
  let dialog = $state<Dialog>(null);
  let actionBusy = $state(false);
  let actionError = $state<string | null>(null);
  let transferQuery = $state('');
  let transferResults = $state<UserSummary[]>([]);
  let transferSearchAttempted = $state(false);
  let transferTarget = $state<UserSummary | null>(null);
  let transferSearching = $state(false);
  let deleteConfirm = $state('');

  const formatBytes = (bytes: number): string => {
    if (bytes < 1024) return `${bytes} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = bytes / 1024;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
      value /= 1024;
      unit += 1;
    }
    return `${value.toFixed(1)} ${units[unit]}`;
  };

  const storageLabel = $derived(formatBytes(settings?.storage.storage_bytes ?? 0));
  const slugIsValid = $derived(slug.trim().length > 0 && slug.length <= 255);
  const isRepositoryArchived = $derived(settings?.repository.archived === true);
  const activeSection = $derived(repositorySectionFromPath(page.url.pathname));

  $effect(() => {
    if (authState.status === 'anonymous') {
      void goto('/sign-in', { replaceState: true });
    }
  });

  $effect(() => {
    if (!authState.isAuthenticated || !username || !reponame) return;
    void load();
  });

  const syncForm = (value: RepositorySettings): void => {
    slug = value.repository.slug;
    description = value.repository.description;
    visibility = value.repository.visibility;
    issuesEnabled = value.repository.issues_enabled;
    pullsEnabled = value.repository.pulls_enabled;
  };

  const load = async (): Promise<void> => {
    loading = true;
    error = null;
    try {
      const repository = await fetchRepositoryByOwnerAndSlug(
        username ?? '',
        reponame ?? '',
      );
      repositoryId = repository.id;
      const value = await fetchRepositorySettings(repository.id);
      settings = value;
      syncForm(value);
      [labels, milestones] = await Promise.all([
        listRepositoryLabels(repository.id),
        listRepositoryMilestones(repository.id),
      ]);
    } catch (cause: unknown) {
      error =
        cause instanceof Error
          ? cause.message
          : 'Failed to load repository settings';
    } finally {
      loading = false;
    }
  };

  const refreshSettings = async (): Promise<void> => {
    settings = await fetchRepositorySettings(repositoryId);
  };

  const saveGeneral = async (): Promise<void> => {
    if (!settings || !slugIsValid || saving) return;
    saving = true;
    saveError = null;
    saveMessage = null;
    const previousSlug = settings.repository.slug;
    try {
      await updateRepositorySettings(repositoryId, {
        slug,
        description,
        visibility,
        issues_enabled: issuesEnabled,
        pulls_enabled: pullsEnabled,
      });
      await refreshSettings();
      if (settings) syncForm(settings);
      saveMessage = 'Repository settings saved.';
      if (previousSlug !== settings?.repository.slug && settings) {
        await goto(`/${settings.owner.username}/${settings.repository.slug}/settings`);
      }
    } catch (cause: unknown) {
      saveError =
        cause instanceof Error ? cause.message : 'Failed to save settings';
    } finally {
      saving = false;
    }
  };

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
      const created = await createRepositoryLabel(repositoryId, {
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
      const updated = await updateRepositoryLabel(repositoryId, editingLabelId, {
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
      await deleteRepositoryLabel(repositoryId, label.id);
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

  const resetMilestoneForm = (): void => {
    milestoneTitle = '';
    milestoneDescription = '';
    milestoneDueDate = '';
  };

  const createMilestone = async (): Promise<void> => {
    if (milestoneBusy) return;
    milestoneBusy = true;
    milestoneError = null;
    milestoneMessage = null;
    try {
      const created = await createRepositoryMilestone(repositoryId, {
        title: milestoneTitle,
        description: milestoneDescription,
        due_date: milestoneDueDate === '' ? null : milestoneDueDate,
      });
      milestones = [created, ...milestones];
      resetMilestoneForm();
      milestoneMessage = `Created milestone ${created.title}.`;
    } catch (cause: unknown) {
      milestoneError =
        cause instanceof Error ? cause.message : 'Failed to create milestone';
    } finally {
      milestoneBusy = false;
    }
  };

  const beginEditMilestone = (milestone: Milestone): void => {
    editingMilestoneId = milestone.id;
    editMilestoneTitle = milestone.title;
    editMilestoneDescription = milestone.description;
    editMilestoneDueDate = milestone.due_date?.slice(0, 10) ?? '';
    editMilestoneState = milestone.state;
    milestoneError = null;
    milestoneMessage = null;
  };

  const cancelEditMilestone = (): void => {
    editingMilestoneId = null;
    milestoneError = null;
  };

  const saveEditedMilestone = async (): Promise<void> => {
    if (milestoneBusy || !editingMilestoneId) return;
    milestoneBusy = true;
    milestoneError = null;
    milestoneMessage = null;
    try {
      const updated = await updateRepositoryMilestone(
        repositoryId,
        editingMilestoneId,
        {
          title: editMilestoneTitle,
          description: editMilestoneDescription,
          due_date: editMilestoneDueDate === '' ? null : editMilestoneDueDate,
          state: editMilestoneState,
        },
      );
      milestones = milestones.map((milestone) =>
        milestone.id === updated.id ? updated : milestone,
      );
      editingMilestoneId = null;
      milestoneMessage = `Saved milestone ${updated.title}.`;
    } catch (cause: unknown) {
      milestoneError =
        cause instanceof Error ? cause.message : 'Failed to update milestone';
    } finally {
      milestoneBusy = false;
    }
  };

  const removeMilestone = async (milestone: Milestone): Promise<void> => {
    if (milestoneBusy) return;
    milestoneBusy = true;
    milestoneError = null;
    milestoneMessage = null;
    try {
      await deleteRepositoryMilestone(repositoryId, milestone.id);
      milestones = milestones.filter((item) => item.id !== milestone.id);
      if (editingMilestoneId === milestone.id) editingMilestoneId = null;
      milestoneMessage = `Deleted milestone ${milestone.title}.`;
    } catch (cause: unknown) {
      milestoneError =
        cause instanceof Error ? cause.message : 'Failed to delete milestone';
    } finally {
      milestoneBusy = false;
    }
  };

  const runUserSearch = async (): Promise<void> => {    const query = userQuery.trim();
    if (query.length === 0) {
      userResults = [];
      return;
    }
    searching = true;
    collaboratorError = null;
    userSearchAttempted = true;
    try {
      userResults = await searchUsers(query);
    } catch (cause: unknown) {
      collaboratorError =
        cause instanceof Error ? cause.message : 'User search failed';
      userResults = [];
    } finally {
      searching = false;
    }
  };

  const addSelectedUser = async (user: UserSummary): Promise<void> => {
    if (collaboratorBusy) return;
    collaboratorBusy = true;
    collaboratorError = null;
    try {
      await addCollaborator(repositoryId, user.id, 'read');
      await refreshSettings();
      userResults = userResults.filter((candidate) => candidate.id !== user.id);
    } catch (cause: unknown) {
      collaboratorError =
        cause instanceof Error ? cause.message : 'Failed to add collaborator';
    } finally {
      collaboratorBusy = false;
    }
  };

  const changeRole = async (
    collaborator: Collaborator,
    role: CollaboratorRole,
  ): Promise<void> => {
    if (collaboratorBusy || collaborator.role === role) return;
    collaboratorBusy = true;
    collaboratorError = null;
    try {
      await updateCollaborator(repositoryId, collaborator.user_id, role);
      await refreshSettings();
    } catch (cause: unknown) {
      collaboratorError =
        cause instanceof Error ? cause.message : 'Failed to update collaborator';
    } finally {
      collaboratorBusy = false;
    }
  };

  const removeSelectedCollaborator = async (
    collaborator: Collaborator,
  ): Promise<void> => {
    if (collaboratorBusy) return;
    collaboratorBusy = true;
    collaboratorError = null;
    try {
      await removeCollaborator(repositoryId, collaborator.user_id);
      await refreshSettings();
    } catch (cause: unknown) {
      collaboratorError =
        cause instanceof Error ? cause.message : 'Failed to remove collaborator';
    } finally {
      collaboratorBusy = false;
    }
  };

  const openDialog = (next: Dialog): void => {
    actionError = null;
    deleteConfirm = '';
    transferQuery = '';
    transferResults = [];
    transferTarget = null;
    dialog = next;
  };

  const closeDialog = (): void => {
    if (actionBusy) return;
    dialog = null;
    actionError = null;
  };

  const runTransferSearch = async (): Promise<void> => {
    const query = transferQuery.trim();
    if (query.length === 0) {
      transferResults = [];
      return;
    }
    transferSearching = true;
    actionError = null;
    transferSearchAttempted = true;
    try {
      transferResults = await searchUsers(query);
    } catch (cause: unknown) {
      actionError =
        cause instanceof Error ? cause.message : 'User search failed';
    } finally {
      transferSearching = false;
    }
  };

  const confirmArchive = async (archived: boolean): Promise<void> => {
    if (actionBusy) return;
    actionBusy = true;
    actionError = null;
    try {
      if (archived) {
        await archiveRepository(repositoryId);
      } else {
        await unarchiveRepository(repositoryId);
      }
      await refreshSettings();
      dialog = null;
    } catch (cause: unknown) {
      actionError =
        cause instanceof Error ? cause.message : 'Failed to update archive state';
    } finally {
      actionBusy = false;
    }
  };

  const confirmTransfer = async (): Promise<void> => {
    if (actionBusy || !transferTarget) return;
    const target = transferTarget;
    actionBusy = true;
    actionError = null;
    try {
      await transferRepository(repositoryId, target.id);
      dialog = null;
      // The caller may no longer administer the repository, so navigate to the
      // new owner's public route instead of re-reading admin-only settings.
      if (settings) {
        await goto(`/${target.username}/${settings.repository.slug}`);
      } else {
        await goto('/dashboard');
      }
    } catch (cause: unknown) {
      actionError =
        cause instanceof Error ? cause.message : 'Failed to transfer repository';
    } finally {
      actionBusy = false;
    }
  };

  const confirmDelete = async (): Promise<void> => {
    if (actionBusy || !settings) return;
    actionBusy = true;
    actionError = null;
    try {
      await deleteRepository(repositoryId, deleteConfirm);
      await goto('/dashboard');
    } catch (cause: unknown) {
      actionError =
        cause instanceof Error ? cause.message : 'Failed to delete repository';
    } finally {
      actionBusy = false;
    }
  };

  const handleEscape = (event: KeyboardEvent): void => {
    if (event.key === 'Escape' && dialog) closeDialog();
  };
</script>

<svelte:window onkeydown={handleEscape} />

<svelte:head>
  <title>{reponame} settings — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="state-page" role="status">Loading repository settings…</div>
{:else if error}
  <div class="state-page state-page--error" role="alert">
    <h1>Repository settings unavailable</h1>
    <p>{error}</p>
    <a class="text-link" href="/dashboard">Back to dashboard</a>
  </div>
{:else if settings}
  <main class="settings-page">
    <RepositoryNav
      owner={settings.owner.username}
      repo={settings.repository.slug}
      active={activeSection}
      issuesEnabled={settings.repository.issues_enabled}
      canAdmin={true}
    />

    <header class="settings-header">
      <h1><Icon name="settings" /> Repository settings</h1>
      <p class="settings-subtitle">
        Administration for {settings.owner.username}/{settings.repository.slug}.
        {#if settings.repository.archived}<span class="archived-pill">Archived</span>{/if}
      </p>
    </header>

    <div class="settings-layout">
      <nav class="settings-sidebar" aria-label="Repository settings sections">
        <a href="#general">General</a>
        <a href="#access">Access</a>
        <a href="#labels">Labels</a>
        <a href="#milestones">Milestones</a>
        <a href="#storage">Storage</a>
        <a class="danger" href="#danger">Danger zone</a>
      </nav>

      <div class="settings-content">
        <section id="general" class="settings-section" aria-labelledby="general-heading">
          <h2 id="general-heading">General</h2>
          <form class="settings-form" onsubmit={(event) => { event.preventDefault(); void saveGeneral(); }}>
            <label class="field">
              <span>Repository name</span>
              <input type="text" bind:value={slug} maxlength="255" required aria-describedby="name-help" />
              <span id="name-help" class="help">
                Changing the display name does not rename the native Lore remote. Stock Lore v0.15.0 returns UNIMPLEMENTED for repository rename, so clone URLs remain stable.
              </span>
            </label>

            <label class="field">
              <span>Description</span>
              <textarea bind:value={description} rows="3" maxlength="350" placeholder="Optional description"></textarea>
              <span class="help">{description.length} / 350 characters</span>
            </label>

            <label class="field">
              <span>Visibility</span>
              <select bind:value={visibility}>
                <option value="public">Public — visible to everyone</option>
                <option value="private">Private — visible to authorised users</option>
              </select>
            </label>

            <fieldset class="field field--checks">
              <legend>Repository features</legend>
              <label class="check"><input type="checkbox" bind:checked={issuesEnabled} /> Issues enabled</label>
            </fieldset>

            <div class="meta-grid">
              <div><span>Identifier</span><code>{settings.repository.id}</code></div>
              <div><span>Created</span><strong>{new Date(settings.repository.created_at).toLocaleString()}</strong></div>
              <div><span>Provisioning</span><strong>{settings.repository.provisioning_state}</strong></div>
              <div><span>Default branch</span><strong>{settings.default_branch_supported ? 'Configurable' : 'Not supported by Lore v0.15.0'}</strong></div>
            </div>

            {#if saveError}
              <p class="message message--error" role="alert">{saveError}</p>
            {:else if saveMessage}
              <p class="message message--ok" role="status">{saveMessage}</p>
            {/if}

            <div class="actions">
              <button type="submit" class="button button--primary" disabled={saving || !slugIsValid}>
                {saving ? 'Saving…' : 'Save changes'}
              </button>
            </div>
          </form>
        </section>

        <section id="access" class="settings-section" aria-labelledby="access-heading">
          <h2 id="access-heading">Access management</h2>
          <p class="section-intro">
            Owner: <strong>{settings.owner.username}</strong>. Read can browse and clone. Write can also push changes. Admin can also administer this repository.
          </p>

          <form class="search-row" onsubmit={(event) => { event.preventDefault(); void runUserSearch(); }}>
            <label class="field field--inline">
              <span class="visually-hidden">Search registered users</span>
              <input type="search" bind:value={userQuery} placeholder="Search by username" aria-label="Search registered users" />
            </label>
            <button type="submit" class="button" disabled={searching}>{searching ? 'Searching…' : 'Search users'}</button>
          </form>

          {#if userResults.length > 0}
            <ul class="search-results" aria-label="Matching users">
              {#each userResults as user (user.id)}
                <li>
                  <span>{user.username}</span>
                  <button type="button" class="button button--small" disabled={collaboratorBusy} onclick={() => void addSelectedUser(user)}>Add as reader</button>
                </li>
              {/each}
            </ul>
          {:else if userSearchAttempted && !searching}
            <p class="help" role="status">No registered users matched that search.</p>
          {/if}

          {#if collaboratorError}
            <p class="message message--error" role="alert">{collaboratorError}</p>
          {/if}

          <div class="table-wrap">
            <table class="collaborator-table">
              <thead>
                <tr><th scope="col">User</th><th scope="col">Permission</th><th scope="col"><span class="visually-hidden">Actions</span></th></tr>
              </thead>
              <tbody>
                {#if settings.collaborators.length === 0}
                  <tr><td colspan="3" class="empty">No collaborators yet. The repository owner and organisation members keep their existing access.</td></tr>
                {:else}
                  {#each settings.collaborators as collaborator (collaborator.id)}
                    <tr>
                      <td>{collaborator.username || collaborator.user_id}</td>
                      <td>
                        <select
                          aria-label={`Permission for ${collaborator.username || collaborator.user_id}`}
                          value={collaborator.role}
                          disabled={collaboratorBusy}
                          onchange={(event) => void changeRole(collaborator, event.currentTarget.value as CollaboratorRole)}
                        >
                          <option value="read">Read</option>
                          <option value="write">Write</option>
                          <option value="admin">Admin</option>
                        </select>
                      </td>
                      <td class="row-actions">
                        <button type="button" class="button button--small button--danger" disabled={collaboratorBusy} onclick={() => void removeSelectedCollaborator(collaborator)}>Remove</button>
                      </td>
                    </tr>
                  {/each}
                {/if}
              </tbody>
            </table>
          </div>
        </section>

        <section id="labels" class="settings-section" aria-labelledby="labels-heading">
          <h2 id="labels-heading">Labels</h2>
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
        </section>

        <section id="milestones" class="settings-section" aria-labelledby="milestones-heading">
          <h2 id="milestones-heading">Milestones</h2>
          <p class="section-intro">
            Milestones group issues around a target date. Closing a milestone keeps it available for existing issues.
          </p>

          <form
            class="settings-form settings-form--inline"
            onsubmit={(event) => { event.preventDefault(); void createMilestone(); }}
          >
            <label class="field field--grow">
              <span>Title</span>
              <input type="text" bind:value={milestoneTitle} maxlength="255" required placeholder="v1.0" />
            </label>
            <label class="field">
              <span>Due date</span>
              <input type="date" bind:value={milestoneDueDate} />
            </label>
            <label class="field field--grow">
              <span>Description</span>
              <input type="text" bind:value={milestoneDescription} maxlength="4096" placeholder="Optional description" />
            </label>
            <button type="submit" class="button button--primary" disabled={milestoneBusy || milestoneTitle.trim().length === 0}>
              {milestoneBusy ? 'Saving…' : 'Create milestone'}
            </button>
          </form>

          {#if milestoneError}
            <p class="message message--error" role="alert">{milestoneError}</p>
          {:else if milestoneMessage}
            <p class="message message--ok" role="status">{milestoneMessage}</p>
          {/if}

          {#if editingMilestoneId}
            <form
              class="settings-form settings-form--inline edit-panel"
              aria-label="Edit milestone"
              onsubmit={(event) => { event.preventDefault(); void saveEditedMilestone(); }}
            >
              <label class="field field--grow">
                <span>Title</span>
                <input type="text" bind:value={editMilestoneTitle} maxlength="255" required />
              </label>
              <label class="field">
                <span>Due date</span>
                <input type="date" bind:value={editMilestoneDueDate} />
              </label>
              <label class="field">
                <span>State</span>
                <select bind:value={editMilestoneState} aria-label="Milestone state">
                  <option value="open">Open</option>
                  <option value="closed">Closed</option>
                </select>
              </label>
              <label class="field field--grow">
                <span>Description</span>
                <input type="text" bind:value={editMilestoneDescription} maxlength="4096" />
              </label>
              <button type="submit" class="button button--primary" disabled={milestoneBusy}>Save</button>
              <button type="button" class="button" disabled={milestoneBusy} onclick={cancelEditMilestone}>Cancel</button>
            </form>
          {/if}

          <div class="table-wrap">
            <table class="collaborator-table">
              <thead>
                <tr><th scope="col">Title</th><th scope="col">Due</th><th scope="col">State</th><th scope="col"><span class="visually-hidden">Actions</span></th></tr>
              </thead>
              <tbody>
                {#if milestones.length === 0}
                  <tr><td colspan="4" class="empty">No milestones yet.</td></tr>
                {:else}
                  {#each milestones as milestone (milestone.id)}
                    <tr>
                      <td>{milestone.title}</td>
                      <td>{milestone.due_date ? new Date(milestone.due_date).toLocaleDateString() : '—'}</td>
                      <td>{milestone.state}</td>
                      <td class="row-actions">
                        <button type="button" class="button button--small" disabled={milestoneBusy} onclick={() => beginEditMilestone(milestone)}>Edit</button>
                        <button type="button" class="button button--small button--danger" disabled={milestoneBusy} onclick={() => void removeMilestone(milestone)}>Delete</button>
                      </td>
                    </tr>
                  {/each}
                {/if}
              </tbody>
            </table>
          </div>
        </section>

        <section id="storage" class="settings-section" aria-labelledby="storage-heading">
          <h2 id="storage-heading">Storage</h2>
          <div class="stat-grid">
            <div class="stat"><span>Storage used</span><strong>{storageLabel}</strong><small>Managed workspace</small></div>
            <div class="stat"><span>Revisions</span><strong>{settings.storage.stats_available ? settings.storage.revision_count : 'Unavailable'}</strong><small>From native Lore history</small></div>
            <div class="stat"><span>Latest revision</span><strong class="mono">{settings.storage.latest_revision ? settings.storage.latest_revision.slice(0, 12) : '—'}</strong><small>Native Lore</small></div>
            <div class="stat"><span>Provisioning</span><strong>{settings.repository.provisioning_state}</strong><small>SourceLab and Lore state</small></div>
          </div>
          <p class="section-intro">
            Storage figures come from the managed workspace. Lore history supplies revision statistics. Internal filesystem paths are never exposed.
          </p>
        </section>

        <section id="danger" class="settings-section settings-section--danger" aria-labelledby="danger-heading">
          <h2 id="danger-heading">Danger zone</h2>

          <div class="danger-row">
            <div>
              <strong>{settings.repository.archived ? 'Unarchive this repository' : 'Archive this repository'}</strong>
              <p>{settings.repository.archived
                ? 'Restores write access for authorised users and native clients.'
                : 'Makes the repository read-only. Authorised users keep read access, but no web or native changes are accepted.'}</p>
            </div>
            <button type="button" class="button" onclick={() => openDialog(isRepositoryArchived ? 'unarchive' : 'archive')}>
              {settings.repository.archived ? 'Unarchive' : 'Archive'}
            </button>
          </div>

          <div class="danger-row">
            <div>
              <strong>Transfer ownership</strong>
              <p>Moves repository administration to another registered SourceLab user. The native Lore remote name does not change.</p>
            </div>
            <button type="button" class="button" onclick={() => openDialog('transfer')}>Transfer</button>
          </div>

          <div class="danger-row">
            <div>
              <strong>Delete this repository</strong>
              <p>Permanently removes the native repository, its SourceLab metadata, issues, pull requests, collaborators, and access grants. This cannot be undone.</p>
            </div>
            <button type="button" class="button button--danger" onclick={() => openDialog('delete')}>Delete repository</button>
          </div>
        </section>
      </div>
    </div>
  </main>
{/if}

{#if dialog}
  <div class="modal-backdrop" role="presentation">
    <div class="modal" role="dialog" aria-modal="true" aria-labelledby="dialog-title">
      {#if dialog === 'delete' && settings}
        <h2 id="dialog-title">Delete {settings.repository.slug}?</h2>
        <p>This permanently deletes the repository and all associated data. Enter the full repository name to confirm.</p>
        <label class="field">
          <span>Repository name</span>
          <input type="text" bind:value={deleteConfirm} placeholder={settings.repository.slug} autocomplete="off" />
        </label>
        {#if actionError}<p class="message message--error" role="alert">{actionError}</p>{/if}
        <div class="modal-actions">
          <button type="button" class="button" onclick={closeDialog} disabled={actionBusy}>Cancel</button>
          <button type="button" class="button button--danger" disabled={actionBusy || deleteConfirm !== settings.repository.slug} onclick={() => void confirmDelete()}>
            {actionBusy ? 'Deleting…' : 'Permanently delete'}
          </button>
        </div>
      {:else if dialog === 'transfer'}
        <h2 id="dialog-title">Transfer ownership</h2>
        <p>The selected user becomes the repository owner with full administration. Clone URLs are unchanged because native Lore v0.15.0 does not support rename.</p>
        <form class="search-row" onsubmit={(event) => { event.preventDefault(); void runTransferSearch(); }}>
          <label class="field field--inline">
            <span class="visually-hidden">Search users</span>
            <input type="search" bind:value={transferQuery} placeholder="Search by username" aria-label="Search users to transfer to" />
          </label>
          <button type="submit" class="button" disabled={transferSearching}>{transferSearching ? 'Searching…' : 'Search'}</button>
        </form>
        {#if transferResults.length > 0}
          <ul class="search-results" aria-label="Matching users">
            {#each transferResults as user (user.id)}
              <li>
                <span>{user.username}</span>
                <button type="button" class="button button--small" onclick={() => { transferTarget = user; }}>
                  {transferTarget?.id === user.id ? 'Selected' : 'Select'}
                </button>
              </li>
            {/each}
          </ul>
        {:else if transferSearchAttempted && !transferSearching}
          <p class="help" role="status">No registered users matched that search.</p>
        {/if}
        {#if actionError}<p class="message message--error" role="alert">{actionError}</p>{/if}
        <div class="modal-actions">
          <button type="button" class="button" onclick={closeDialog} disabled={actionBusy}>Cancel</button>
          <button type="button" class="button button--primary" disabled={actionBusy || !transferTarget} onclick={() => void confirmTransfer()}>
            {actionBusy ? 'Transferring…' : transferTarget ? `Transfer to ${transferTarget.username}` : 'Transfer'}
          </button>
        </div>
      {:else if dialog === 'archive' || dialog === 'unarchive'}
        <h2 id="dialog-title">{dialog === 'archive' ? 'Archive repository?' : 'Unarchive repository?'}</h2>
        <p>{dialog === 'archive'
          ? 'Archived repositories remain readable, but SourceLab and native Lore clients will reject new changes until the repository is unarchived.'
          : 'Unarchiving restores write access for authorised users and native Lore clients.'}</p>
        {#if actionError}<p class="message message--error" role="alert">{actionError}</p>{/if}
        <div class="modal-actions">
          <button type="button" class="button" onclick={closeDialog} disabled={actionBusy}>Cancel</button>
          <button type="button" class="button button--primary" disabled={actionBusy} onclick={() => void confirmArchive(dialog === 'archive')}>
            {actionBusy ? 'Working…' : dialog === 'archive' ? 'Archive' : 'Unarchive'}
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .state-page { display: grid; min-height: 50vh; place-items: center; gap: var(--space-4); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); text-align: center; }
  .state-page h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .state-page--error { color: var(--color-status-error); }
  .text-link { color: var(--color-signal-1); }
  .settings-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .settings-header { margin-top: var(--space-4); padding-bottom: var(--space-5); border-bottom: 1px solid var(--color-line-1); }
  .settings-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .settings-header h1 :global(svg) { color: var(--color-signal-1); }
  .settings-subtitle { margin: var(--space-2) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .archived-pill { display: inline-block; margin-left: var(--space-2); padding: var(--space-1) var(--space-2); border: 1px solid var(--color-status-attention); border-radius: var(--radius-pill); color: var(--color-status-attention); font: 500 var(--type-caption) var(--font-ui); }
  .settings-layout { display: grid; grid-template-columns: 200px minmax(0, 1fr); gap: var(--space-8); padding-top: var(--space-6); }
  .settings-sidebar { position: sticky; top: var(--space-4); display: grid; align-self: start; gap: var(--space-1); }
  .settings-sidebar a { padding: var(--space-2) var(--space-3); border-radius: var(--radius-control); color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
  .settings-sidebar a:hover, .settings-sidebar a:focus-visible { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .settings-sidebar .danger { color: var(--color-status-error); }
  .settings-content { display: grid; gap: var(--space-8); min-width: 0; }
  .settings-section { padding: var(--space-6); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); scroll-margin-top: var(--space-4); }
  .settings-section h2 { margin: 0 0 var(--space-5); padding-bottom: var(--space-3); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .settings-section--danger { border-color: var(--color-status-error); }
  .settings-form { display: grid; gap: var(--space-5); }
  .settings-form--inline { display: flex; align-items: flex-end; gap: var(--space-3); flex-wrap: wrap; margin-bottom: var(--space-4); }
  .settings-form--inline .field { flex: 0 0 auto; }
  .settings-form--inline .field--grow { flex: 1 1 180px; }
  .settings-form--inline .field--color input { width: 56px; padding: 2px; }
  .settings-form--inline .button { flex: 0 0 auto; }
  .edit-panel { padding: var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  .row-actions { display: flex; gap: var(--space-2); justify-content: flex-end; flex-wrap: wrap; }
  .color-swatch { display: inline-block; width: 18px; height: 18px; border: 1px solid var(--color-line-2); border-radius: 4px; }
  .field { display: grid; gap: var(--space-2); }
  .field > span:first-child, .field legend { color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); }
  .field input, .field textarea, .field select { min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .field textarea { resize: vertical; }
  .field--inline { flex: 1; }
  .field--checks { display: grid; gap: var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-4); }
  .check { display: flex; align-items: center; gap: var(--space-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .check input { min-height: 0; width: 16px; height: 16px; }
  .help { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .meta-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); }
  .meta-grid > div { display: grid; gap: var(--space-1); }
  .meta-grid span { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .meta-grid strong, .meta-grid code { overflow-wrap: anywhere; color: var(--color-ink-1); font: var(--type-meta) var(--font-mono); }
  .message { margin: 0; font: var(--type-body) var(--font-ui); }
  .message--error { color: var(--color-status-error); }
  .message--ok { color: var(--color-signal-1); }
  .actions, .modal-actions { display: flex; justify-content: flex-end; gap: var(--space-3); }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 38px; padding: var(--space-2) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; cursor: pointer; }
  .button:hover:not(:disabled) { border-color: var(--color-line-2); background: var(--color-surface-3); }
  .button:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); }
  .button--primary:hover:not(:disabled) { background: var(--color-signal-2); }
  .button--danger { border-color: var(--color-status-error); color: var(--color-status-error); }
  .button--danger:hover:not(:disabled) { color: var(--color-canvas); background: var(--color-status-error); }
  .button--small { min-height: 30px; padding: var(--space-1) var(--space-3); font-size: var(--type-caption); }
  .search-row { display: flex; align-items: flex-end; gap: var(--space-3); margin-bottom: var(--space-4); }
  .search-results { display: grid; gap: var(--space-2); margin: 0 0 var(--space-4); padding: 0; list-style: none; }
  .search-results li { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .table-wrap { overflow-x: auto; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); }
  .collaborator-table { width: 100%; border-collapse: collapse; font: var(--type-body) var(--font-ui); }
  .collaborator-table th, .collaborator-table td { padding: var(--space-3); border-bottom: 1px solid var(--color-line-1); text-align: left; }
  .collaborator-table tr:last-child td { border-bottom: 0; }
  .collaborator-table th { color: var(--color-ink-3); font: 500 var(--type-caption) var(--font-ui); }
  .collaborator-table td { color: var(--color-ink-1); }
  .collaborator-table select { min-height: 32px; padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .empty { color: var(--color-ink-3); text-align: center; }
  .section-intro { margin: 0 0 var(--space-4); color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .stat-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: var(--space-3); margin-bottom: var(--space-4); }
  .stat { display: grid; gap: var(--space-1); padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  .stat span { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .stat strong { overflow-wrap: anywhere; color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .stat small { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .stat .mono { font-family: var(--font-mono); font-size: var(--type-body); }
  .danger-row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); padding: var(--space-4) 0; border-bottom: 1px solid var(--color-line-1); }
  .danger-row:last-child { border-bottom: 0; padding-bottom: 0; }
  .danger-row strong { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .danger-row p { margin: var(--space-1) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .modal-backdrop { position: fixed; inset: 0; z-index: 50; display: grid; place-items: center; padding: var(--space-4); background: rgba(4, 6, 8, 0.72); }
  .modal { display: grid; gap: var(--space-4); width: min(480px, 100%); max-height: calc(100vh - var(--space-8)); overflow-y: auto; padding: var(--space-6); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); box-shadow: 0 24px 64px rgba(0, 0, 0, 0.5); }
  .modal h2 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-heading) var(--font-ui); }
  .modal p { margin: 0; }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  @media (max-width: 900px) { .settings-layout { grid-template-columns: 1fr; } .settings-sidebar { position: static; display: flex; flex-wrap: wrap; } .stat-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (max-width: 640px) { .settings-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } .settings-section { padding: var(--space-4); } .meta-grid, .stat-grid { grid-template-columns: 1fr; } .danger-row, .search-row { align-items: stretch; flex-direction: column; } .modal-actions { display: grid; grid-template-columns: 1fr; } }
</style>
