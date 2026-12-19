<script lang="ts">
  import { tick } from 'svelte';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { goto } from '$app/navigation';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { archiveRepository, deleteRepository, searchUsers, transferRepository, unarchiveRepository, type UserSummary } from '$lib/api/settings';
  import SettingsSection from './SettingsSection.svelte';
  import type { RepositorySettingsSession } from './settings-session.svelte';

  let { session }: { session: RepositorySettingsSession } = $props();
  const settings = $derived(session.settings);
  const readOnly = $derived(instanceInfo.readOnly);
  const deletionAllowed = $derived(!readOnly && settings.managed_deletion_allowed !== false);
  const deletionReason = $derived(settings.managed_deletion_pause_scope === 'team'
    ? 'Team policy pauses repository deletion through SourceLab.'
    : 'Instance policy pauses repository deletion through SourceLab.');
  // Dialogs
  type Dialog = 'archive' | 'unarchive' | 'transfer' | 'delete' | null;
  let dialog = $state<Dialog>(null);
  let confirmation = $state<HTMLDialogElement>();
  let cancelButton = $state<HTMLButtonElement>();
  let actionBusy = $state(false);
  let actionError = $state<string | null>(null);
  let transferQuery = $state('');
  let transferResults = $state<UserSummary[]>([]);
  let transferSearchAttempted = $state(false);
  let transferTarget = $state<UserSummary | null>(null);
  let transferSearching = $state(false);
  let deleteConfirm = $state('');

  const openDialog = async (next: NonNullable<Dialog>): Promise<void> => {
    if (readOnly || confirmation?.open || actionBusy || (next === 'delete' && !deletionAllowed)) return;
    actionError = null;
    deleteConfirm = '';
    transferQuery = '';
    transferResults = [];
    transferSearchAttempted = false;
    transferTarget = null;
    dialog = next;
    await tick();
    confirmation?.showModal();
    cancelButton?.focus();
  };

  const closeDialog = (): void => {
    if (!actionBusy) confirmation?.close();
  };

  const clearDialog = (): void => {
    // The native close event is queued; a rapid reopen must keep its new contents.
    if (confirmation?.open) return;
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
    if (readOnly || actionBusy) return;
    actionBusy = true;
    actionError = null;
    try {
      if (archived) {
        await archiveRepository(session.repositoryId);
      } else {
        await unarchiveRepository(session.repositoryId);
      }
      await session.refresh();
      confirmation?.close();
    } catch (cause: unknown) {
      actionError =
        cause instanceof Error ? cause.message : 'Failed to update archive state';
    } finally {
      actionBusy = false;
    }
  };

  const confirmTransfer = async (): Promise<void> => {
    if (readOnly || actionBusy || !transferTarget) return;
    const target = transferTarget;
    actionBusy = true;
    actionError = null;
    try {
      await transferRepository(session.repositoryId, target.id);
      confirmation?.close();
      // The caller may no longer administer the repository, so navigate to the
      // new owner's public route instead of re-reading admin-only settings.
      await goto(`/${encodeURIComponent(target.username)}/${encodeURIComponent(settings.repository.slug)}`);
    } catch (cause: unknown) {
      actionError =
        cause instanceof Error ? cause.message : 'Failed to transfer repository';
    } finally {
      actionBusy = false;
    }
  };

  const confirmDelete = async (): Promise<void> => {
    if (actionBusy || !deletionAllowed || deleteConfirm !== settings.repository.slug) return;
    actionBusy = true;
    actionError = null;
    try {
      await deleteRepository(session.repositoryId, deleteConfirm);
      confirmation?.close();
      await goto('/dashboard');
    } catch (cause: unknown) {
      actionError =
        cause instanceof Error ? cause.message : 'Failed to delete repository';
    } finally {
      actionBusy = false;
    }
  };

</script>

<SettingsSection id="danger" title="Danger zone" danger>
  {#if readOnly}
    <p id="repository-danger-readonly" class="section-intro" role="status">This SourceLab instance is read-only. Repositories cannot be archived, transferred, or deleted.</p>
  {/if}
  <div class="danger-row">
    <div>
      <strong>{settings.repository.archived ? 'Unarchive this repository' : 'Archive this repository'}</strong>
      <p>{settings.repository.archived
        ? 'Restores write access for authorised users and native clients.'
        : 'Makes the repository read-only. Authorised users keep read access, but no web or native changes are accepted.'}</p>
    </div>
    <button type="button" class="button" disabled={readOnly} aria-describedby={readOnly ? 'repository-danger-readonly' : undefined} onclick={() => openDialog(settings.repository.archived ? 'unarchive' : 'archive')}>
      {settings.repository.archived ? 'Unarchive' : 'Archive'}
    </button>
  </div>

  <div class="danger-row">
    <div>
      <strong>Transfer ownership</strong>
      <p>Moves repository administration to another registered SourceLab user. The native Lore remote name does not change.</p>
    </div>
    <button type="button" class="button" disabled={readOnly} aria-describedby={readOnly ? 'repository-danger-readonly' : undefined} onclick={() => openDialog('transfer')}>Transfer</button>
  </div>

  <div class="danger-row">
    <div>
      <strong>Delete this repository</strong>
      {#if deletionAllowed}
        <p>Permanently removes the native repository, its SourceLab metadata, issues, pull requests, collaborators, and access grants. This cannot be undone.</p>
      {:else if !readOnly}
        <p id="repository-deletion-policy">{deletionReason} You can still archive this repository.</p>
      {/if}
    </div>
    <button type="button" class="button button--danger" disabled={!deletionAllowed} aria-describedby={readOnly ? 'repository-danger-readonly' : !deletionAllowed ? 'repository-deletion-policy' : undefined} onclick={() => openDialog('delete')}>Delete repository</button>
  </div>
</SettingsSection>

<dialog use:dismissOnBackdrop={closeDialog} bind:this={confirmation} class="settings-dialog overlay-glass"
  aria-labelledby="dialog-title" aria-describedby="dialog-explanation" closedby={actionBusy ? 'none' : 'closerequest'}
  onclose={clearDialog} oncancel={(event) => { if (actionBusy) event.preventDefault(); }}>
  {#if dialog}
    <div class="confirmation-content">
      {#if dialog === 'delete'}
        <h2 id="dialog-title">Delete {settings.repository.slug}?</h2>
        <p id="dialog-explanation">{deletionAllowed
          ? 'This permanently deletes the repository and all associated data. Enter the full repository name to confirm.'
          : deletionReason}</p>
        <label class="field">
          <span>Repository name</span>
          <input type="text" bind:value={deleteConfirm} placeholder={settings.repository.slug} autocomplete="off" />
        </label>
        {#if actionError}<p class="message message--error" role="alert">{actionError}</p>{/if}
        <div class="actions">
          <button type="button" class="button" bind:this={cancelButton} onclick={closeDialog} disabled={actionBusy}>Cancel</button>
          <button type="button" class="button button--danger" disabled={actionBusy || !deletionAllowed || deleteConfirm !== settings.repository.slug} onclick={() => void confirmDelete()}>
            {actionBusy ? 'Deleting…' : 'Permanently delete'}
          </button>
        </div>
      {:else if dialog === 'transfer'}
        <h2 id="dialog-title">Transfer ownership</h2>
        <p id="dialog-explanation">The selected user becomes the repository owner with full administration. Clone URLs are unchanged because this only transfers ownership in SourceLab.</p>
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
        <div class="actions">
          <button type="button" class="button" bind:this={cancelButton} onclick={closeDialog} disabled={actionBusy}>Cancel</button>
          <button type="button" class="button button--primary" disabled={actionBusy || readOnly || !transferTarget} onclick={() => void confirmTransfer()}>
            {actionBusy ? 'Transferring…' : transferTarget ? `Transfer to ${transferTarget.username}` : 'Transfer'}
          </button>
        </div>
      {:else if dialog === 'archive' || dialog === 'unarchive'}
        <h2 id="dialog-title">{dialog === 'archive' ? 'Archive repository?' : 'Unarchive repository?'}</h2>
        <p id="dialog-explanation">{dialog === 'archive'
          ? 'Archived repositories remain readable, but SourceLab and native Lore clients will reject new changes until the repository is unarchived.'
          : 'Unarchiving restores write access for authorised users and native Lore clients.'}</p>
        {#if actionError}<p class="message message--error" role="alert">{actionError}</p>{/if}
        <div class="actions">
          <button type="button" class="button" bind:this={cancelButton} onclick={closeDialog} disabled={actionBusy}>Cancel</button>
          <button type="button" class="button button--primary" disabled={actionBusy || readOnly} onclick={() => void confirmArchive(dialog === 'archive')}>
            {actionBusy ? 'Working…' : dialog === 'archive' ? 'Archive' : 'Unarchive'}
          </button>
        </div>
      {/if}
    </div>
  {/if}
</dialog>

<style>
  .confirmation-content { display: grid; min-width: 0; gap: var(--space-4); font: var(--type-body) var(--font-ui); }
  .confirmation-content h2 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-heading) var(--font-ui); }
  .confirmation-content .actions { flex-wrap: wrap; }
  @media (max-width: 640px) {
    .confirmation-content .button, .confirmation-content input { min-height: 44px; }
  }
</style>
