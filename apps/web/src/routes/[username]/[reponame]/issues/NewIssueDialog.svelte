<script lang="ts">
  import { tick } from 'svelte';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import Icon from '$lib/components/Icon.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import IssueComposer from '$lib/components/IssueComposer.svelte';

  const { repositoryId, issuesHref, canManage }: {
    repositoryId: string;
    issuesHref: string;
    canManage: boolean;
  } = $props();

  let composerDialog = $state<HTMLDialogElement>();
  let composerMounted = $state(false);
  let composerSubmitting = $state(false);

  async function openComposer(event: MouseEvent): Promise<void> {
    if (!instanceInfo.repositoryWritesEnabled || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || !composerDialog) return;
    event.preventDefault();
    if (composerDialog.open) return;
    composerMounted = true;
    await tick();
    if (!instanceInfo.repositoryWritesEnabled) return;
    if (!composerDialog?.open) composerDialog?.showModal();
    composerDialog?.querySelector<HTMLElement>('[data-issue-title]')?.focus();
  }

  function closeComposer(): void {
    composerDialog?.close();
  }
</script>

{#if instanceInfo.repositoryWritesEnabled}
  <a class="new-issue" href={`${issuesHref}/new`} aria-haspopup="dialog" onclick={(event) => { void openComposer(event); }}>
    <Icon name="plus" /> New issue
  </a>
{/if}

<dialog use:dismissOnBackdrop bind:this={composerDialog} aria-labelledby="new-issue-title"
  oncancel={(event) => { if (composerSubmitting) event.preventDefault(); }}>
  <div class="composer-header">
    <h2 id="new-issue-title">New issue</h2>
    <button type="button" class="composer-close" aria-label="Close new issue" disabled={composerSubmitting} onclick={closeComposer}>
      <Icon name="close" />
    </button>
  </div>
  {#if composerMounted}
    {#key repositoryId}
      <IssueComposer {repositoryId} {issuesHref}
        {canManage} bind:submitting={composerSubmitting}
        onCancel={closeComposer} onSaved={closeComposer} />
    {/key}
  {/if}
</dialog>

<style>
  .new-issue, .composer-close {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: var(--space-2);
    min-height: 38px;
    border: var(--border-width) solid var(--color-signal-1);
    border-radius: var(--radius-control);
    color: var(--color-surface-1);
    background: var(--color-signal-1);
    padding: var(--space-2) var(--space-4);
    font: 500 var(--type-body) var(--font-ui);
    text-decoration: none;
    cursor: pointer;
  }
  .composer-close { min-width: 36px; padding: var(--space-1); color: var(--color-ink-2); border-color: var(--color-line-2); background: var(--color-surface-1); }
  .new-issue:hover { background: var(--color-signal-2); }
  .new-issue:focus-visible, .composer-close:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .composer-close:disabled { color: var(--color-ink-disabled); cursor: not-allowed; }
  dialog { position: fixed; inset: 0; box-sizing: border-box; width: min(60rem, calc(100% - var(--space-6) * 2)); max-height: calc(100dvh - var(--space-6) * 2); overflow: auto; overscroll-behavior: contain; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); padding: var(--space-5); }
  dialog::backdrop { background: rgb(0 0 0 / 55%); }
  .composer-header { display: flex; gap: var(--space-3); align-items: center; justify-content: space-between; padding-bottom: var(--space-3); margin-bottom: var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  .composer-header h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  @media (max-width: 640px) { dialog { width: calc(100% - var(--space-2) * 2); max-height: calc(100dvh - var(--space-2) * 2); padding: var(--space-3); } }
</style>
