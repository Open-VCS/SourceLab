<script lang="ts">
  import { fetchFileLock, updateFileLock, type FileLockState } from '$lib/api/file-locks';

  let { repoId, branch = '', revision, path }: {
    repoId: string; branch?: string; revision: string; path: string;
  } = $props();
  let expanded = $state(false);
  let busy = $state(false);
  let failure = $state('');
  let status = $state<FileLockState>();

  async function run(action?: 'acquire' | 'release') {
    if (busy) return;
    busy = true;
    failure = '';
    try {
      const pin = { branch: status?.branch ?? branch, revision, path };
      status = action ? await updateFileLock(repoId, pin, action) : await fetchFileLock(repoId, pin);
    } catch (error) {
      status = undefined;
      failure = error instanceof Error ? error.message : 'Unable to verify the native file lock.';
    } finally {
      busy = false;
    }
  }
</script>

<section aria-label="Native file lock">
  <button type="button" aria-expanded={expanded} onclick={() => {
    expanded = !expanded;
    if (expanded) void run();
  }}>{expanded ? 'Hide file lock' : 'File lock'}</button>
  {#if expanded}
    <div class="lock-detail">
      <p class="hint">Advisory lock: tells collaborators that you’re working on this file. Stock Lore can still accept pushes from other users.</p>
      {#if busy}<p role="status">Checking the native file lock…</p>{/if}
      {#if failure}<p role="alert">{failure}</p>{/if}
      {#if status}
        {#if status.locked}
          <p role="status"><strong>{status.held_by_you ? 'Locked by you' : `Locked by ${status.owner ?? 'Lore user'}`}</strong>
            {#if status.locked_at}<span> · {new Date(status.locked_at).toLocaleString()}</span>{/if}
          </p>
        {:else}
          <p role="status"><strong>Unlocked</strong></p>
        {/if}
      {/if}
      <div class="lock-actions">
        {#if status?.can_acquire}
          <button type="button" disabled={busy} onclick={() => { void run('acquire'); }}>Acquire lock</button>
        {/if}
        {#if status?.can_release}
          <button type="button" disabled={busy} onclick={() => { void run('release'); }}>Release my lock</button>
        {/if}
        <button type="button" disabled={busy} onclick={() => { void run(); }}>Refresh lock status</button>
      </div>
    </div>
  {/if}
</section>

<style>
  section { min-width: 0; display: grid; gap: var(--space-2); padding: var(--space-2) var(--space-3); }
  .lock-detail { display: grid; gap: var(--space-2); padding: var(--space-2) var(--space-3);
    border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); }
  .lock-actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  button { justify-self: start; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-1) var(--space-2);
    min-height: 2.25rem; background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-caption) var(--font-ui); }
  p { margin: 0; overflow-wrap: anywhere; font: var(--type-caption) var(--font-ui); }
  .hint { color: var(--color-ink-2); }
  [role="alert"] { color: var(--color-status-error); }
</style>
