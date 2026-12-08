<script lang="ts">
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { archiveRepositoryBranch, downloadBranchZip, type BranchActions } from '$lib/api/branch-actions';
  import type { RepositoryBranch } from '$lib/api/lore';
  import Icon from '$lib/components/Icon.svelte';
  import { branchName } from '$lib/repositories/branches';
  import BranchProtectionDialog from './BranchProtectionDialog.svelte';

  let {
    branch,
    repoId,
    repoSlug,
    details,
    browseHref,
    compareHref,
    pullHref,
    canArchive = false,
    canDownload = false,
    onArchived,
    canManageProtection = false,
    onProtectionUpdated,
  }: {
    branch: RepositoryBranch;
    repoId: string;
    repoSlug: string;
    details?: BranchActions;
    browseHref: string;
    compareHref?: string;
    pullHref?: string;
    canArchive?: boolean;
    canDownload?: boolean;
    onArchived: (id: string) => void;
    canManageProtection?: boolean;
    onProtectionUpdated: (id: string, enabled: boolean) => void;
  } = $props();

  let menu = $state<HTMLDetailsElement>();
  let confirm = $state<HTMLDialogElement>();
  let busy = $state(false);
  let downloading = $state(false);
  let archiveError = $state('');
  let downloadError = $state('');
  const name = $derived(branchName(branch));

  function dismiss(event: PointerEvent): void {
    if (menu?.open && event.target instanceof Node && !menu.contains(event.target))
      menu.open = false;
  }

  function leave(event: KeyboardEvent): void {
    if (event.key === 'Escape' && menu?.open) {
      menu.open = false;
      menu.querySelector('summary')?.focus();
    }
  }

  let protection = $state<{ open: (protectedState: boolean) => Promise<void> }>();

  function askProtection(): void {
    const current = details?.protected;
    if (typeof current !== 'boolean' || !canManageProtection) return;
    void protection?.open(current);
    if (menu) menu.open = false;
  }

  function askArchive(): void {
    archiveError = '';
    confirm?.showModal();
    if (menu) menu.open = false;
  }

  async function archive(): Promise<void> {
    if (!canArchive || busy) return;
    busy = true;
    archiveError = '';
    try {
      await archiveRepositoryBranch(repoId, branch);
      confirm?.close();
      onArchived(branch.id);
    } catch (cause) {
      archiveError = cause instanceof Error ? cause.message : 'Could not archive this branch.';
    } finally {
      busy = false;
    }
  }

  async function download(): Promise<void> {
    if (!canDownload || downloading) return;
    downloading = true;
    downloadError = '';
    try {
      const blob = await downloadBranchZip(repoId, branch);
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = `${repoSlug}-${branch.revision.slice(0, 12).toLowerCase()}.zip`;
      document.body.append(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (cause) {
      downloadError = cause instanceof Error ? cause.message : 'Could not download this snapshot.';
    } finally {
      downloading = false;
    }
  }
</script>

<svelte:window onpointerdown={dismiss} onkeydown={leave} />

<div class="row-actions">
  {#if details?.counts}
    <span class="counts" title="Behind / ahead of the default branch">
      <span><span class="sr-only">Behind </span>{details.counts.behind}</span>
      <span><span class="sr-only">Ahead </span>{details.counts.ahead}</span>
    </span>
  {/if}
  {#if pullHref}
    <a class="control" href={pullHref} aria-label={`New pull request from ${name}`}><Icon name="plus" /> New PR</a>
  {/if}
  {#if canDownload}
    <button class="control icon-control" type="button" onclick={() => { void download(); }} disabled={downloading}
      aria-label={`Download ZIP for ${name}`} title="Download ZIP">
      {#if downloading}<span role="status">…</span>{:else}<Icon name="download" />{/if}
    </button>
  {/if}
  <details bind:this={menu}>
    <summary class="control icon-control" aria-label={`Actions for ${name}`} title="Branch actions"><span class="ellipsis" aria-hidden="true">⋮</span></summary>
    <div class="action-items overlay-glass">
      <a href={browseHref}>Browse files</a>
      {#if compareHref}<a href={compareHref}>Compare</a>{/if}
      {#if canManageProtection && typeof details?.protected === 'boolean'}
        <button class:danger={details.protected} type="button" onclick={askProtection}>
          {details.protected ? 'Remove native protection' : 'Protect branch'}
        </button>
      {/if}
      {#if canArchive}<button class="danger" type="button" onclick={askArchive}>Archive branch</button>{/if}
    </div>
  </details>
  {#if downloadError}<span class="error" role="alert">{downloadError}</span>{/if}
</div>

{#if canArchive}
  <dialog use:dismissOnBackdrop bind:this={confirm} aria-labelledby={`archive-${branch.id}`}
    oncancel={(event) => { if (busy) event.preventDefault(); }}>
    <h2 id={`archive-${branch.id}`}>Archive branch?</h2>
    <p><strong>{name}</strong> will be removed from the active branch list. Lore retains the revision history. Pull requests using this branch may no longer be mergeable.</p>
    <p>Revision <code>{branch.revision.slice(0, 12)}</code></p>
    {#if archiveError}<p class="error" role="alert">{archiveError}</p>{/if}
    <div class="dialog-actions">
      <button type="button" class="control" disabled={busy} onclick={() => confirm?.close()}>Cancel</button>
      <button type="button" class="control danger" disabled={busy} onclick={() => { void archive(); }}>
        {busy ? 'Archiving…' : 'Archive branch'}
      </button>
    </div>
  </dialog>
{/if}

{#if canManageProtection}
  <BranchProtectionDialog {branch} {repoId} onUpdated={onProtectionUpdated} bind:this={protection} />
{/if}

<style>
  .row-actions, .dialog-actions { display: flex; gap: var(--space-2); align-items: center; justify-content: flex-end; flex-wrap: wrap; }
  .counts { display: inline-flex; color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); white-space: nowrap; }
  .counts > span { padding: 0 var(--space-1); }
  .counts > span + span { border-inline-start: 1px solid var(--color-line-2); }
  .sr-only { position: absolute; inline-size: 1px; block-size: 1px; white-space: nowrap; clip-path: inset(50%); overflow: hidden; }
  .control { min-height: 32px; display: inline-flex; align-items: center; justify-content: center; gap: var(--space-1); padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); cursor: pointer; text-decoration: none; white-space: nowrap; }
  .control:hover { color: var(--color-signal-1); }
  .control:disabled { cursor: wait; opacity: .65; }
  .icon-control { min-width: 36px; }
  details { position: relative; }
  summary { list-style: none; }
  summary::-webkit-details-marker { display: none; }
  .ellipsis { font-size: 1.1rem; line-height: 1; }
  .action-items { position: absolute; inset-block-start: calc(100% + var(--space-1)); inset-inline-end: 0; z-index: 3; display: grid; gap: 2px; min-width: 10rem; padding: var(--space-1); color: var(--color-ink-1); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); }
  .action-items :is(a, button) { display: block; width: 100%; padding: var(--space-2); border: 0; border-radius: var(--radius-control); background: transparent; color: inherit; font: var(--type-meta) var(--font-ui); text-decoration: none; text-align: start; cursor: pointer; }
  .action-items :is(a, button):hover { background: var(--color-surface-selected); }
  .danger, .error, .action-items .danger { color: var(--color-status-error); }
  .error { flex-basis: 100%; font: var(--type-caption) var(--font-ui); overflow-wrap: anywhere; }
  dialog { width: min(28rem, calc(100% - var(--space-4) * 2)); padding: var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-1); background: var(--color-surface-2); overflow-wrap: anywhere; }
  dialog::backdrop { background: rgb(0 0 0 / 65%); }
  dialog h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  @media (max-width: 640px) {
    .row-actions { position: relative; justify-content: flex-start; }
    details { position: static; }
    .action-items { inset-inline-end: auto; inset-inline-start: 0; }
    .icon-control { min-width: 42px; min-height: 38px; }
  }
</style>
