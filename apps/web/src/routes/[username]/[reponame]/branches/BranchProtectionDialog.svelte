<script lang="ts">
  import { tick } from 'svelte';
  import { setNativeBranchProtection } from '$lib/api/branch-actions';
  import type { RepositoryBranch } from '$lib/api/lore';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { branchName } from '$lib/repositories/branches';

  let { branch, repoId, onUpdated }: {
    branch: RepositoryBranch;
    repoId: string;
    onUpdated: (id: string, enabled: boolean) => void;
  } = $props();
  let dialog = $state<HTMLDialogElement>();
  let cancel = $state<HTMLButtonElement>();
  let expected = $state<boolean>();
  let pin = $state<RepositoryBranch>();
  let busy = $state(false);
  let error = $state('');

  export async function open(protectedState: boolean): Promise<void> {
    expected = protectedState;
    pin = { ...branch };
    error = '';
    dialog?.showModal();
    await tick();
    cancel?.focus();
  }

  async function change(): Promise<void> {
    if (expected === undefined || !pin || busy) return;
    busy = true;
    error = '';
    const id = pin.id;
    try {
      const updated = await setNativeBranchProtection({ repositoryId: repoId, branch: pin, current: expected, protectedState: !expected });
      dialog?.close();
      onUpdated(id, updated);
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not verify the requested protection setting. Refresh before retrying.';
    } finally {
      busy = false;
    }
  }
</script>

<dialog use:dismissOnBackdrop bind:this={dialog} aria-labelledby={`native-protection-${branch.id}`} aria-describedby={`native-protection-details-${branch.id}`}
  oncancel={(event) => { if (busy) event.preventDefault(); }}>
  <h2 id={`native-protection-${branch.id}`}>{expected ? 'Remove native protection?' : 'Protect this branch?'}</h2>
  <p id={`native-protection-details-${branch.id}`}>
    {#if expected}
      Users with write access will be able to push directly to <strong>{branchName(branch)}</strong> without Lore’s protected-push permission.
    {:else}
      Lore will restrict direct pushes to <strong>{branchName(branch)}</strong> to users with protected-push permission.
    {/if}
  </p>
  <p>Revision <code>{pin?.revision.slice(0, 12)}</code></p>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  <div class="actions">
    <button bind:this={cancel} type="button" disabled={busy} onclick={() => dialog?.close()}>Cancel</button>
    <button type="button" class:danger={expected} disabled={busy} onclick={() => void change()}>
      {busy ? 'Verifying…' : expected ? 'Confirm removal' : 'Protect branch'}
    </button>
  </div>
</dialog>

<style>
  dialog { width: min(28rem, calc(100% - var(--space-4) * 2)); padding: var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-1); background: var(--color-surface-2); overflow-wrap: anywhere; }
  dialog::backdrop { background: var(--glass-scrim); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  .actions { display: flex; gap: var(--space-2); align-items: center; justify-content: flex-end; flex-wrap: wrap; }
  button { min-height: 32px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); cursor: pointer; }
  button:disabled { cursor: wait; opacity: .65; }
  .danger, .error { color: var(--color-status-error); }
</style>
