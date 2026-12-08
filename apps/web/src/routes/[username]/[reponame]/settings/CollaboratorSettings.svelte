<script lang="ts">
  import { addCollaborator, removeCollaborator, searchUsers, updateCollaborator, type Collaborator, type CollaboratorRole, type UserSummary } from '$lib/api/settings';
  import SettingsSection from './SettingsSection.svelte';
  import type { RepositorySettingsSession } from './settings-session.svelte';

  let { session }: { session: RepositorySettingsSession } = $props();
  const settings = $derived(session.settings);
  // Collaborators
  let userQuery = $state('');
  let userResults = $state<UserSummary[]>([]);
  let userSearchAttempted = $state(false);
  let searching = $state(false);
  let collaboratorError = $state<string | null>(null);
  let collaboratorBusy = $state(false);

  const runUserSearch = async (): Promise<void> => {
    const query = userQuery.trim();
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
      await addCollaborator(session.repositoryId, user.id, 'read');
      await session.refresh();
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
      await updateCollaborator(session.repositoryId, collaborator.user_id, role);
      await session.refresh();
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
      await removeCollaborator(session.repositoryId, collaborator.user_id);
      await session.refresh();
    } catch (cause: unknown) {
      collaboratorError =
        cause instanceof Error ? cause.message : 'Failed to remove collaborator';
    } finally {
      collaboratorBusy = false;
    }
  };

</script>

<SettingsSection id="collaborators" title="Collaborators">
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
</SettingsSection>
