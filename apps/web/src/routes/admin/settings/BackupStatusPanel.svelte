<script lang="ts">
  import { ReadTimeoutError } from '$lib/api/read-deadline';
  import { fetchAdminBackupStatus, type BackupStatus } from '$lib/api/admin-backups';

  let { revision, schedule = 'optional' }: { revision: string; schedule?: 'database' | 'optional' } = $props();
  const headingID = $derived(schedule === 'database' ? 'database-backup-status-title' : 'backup-status-title');
  const title = $derived(schedule === 'database' ? 'Database backup status' : 'Backup status');
  let status = $state<BackupStatus>();
  let loading = $state(true);
  let error = $state<string>();
  let refresh = $state(0);

  const outcomes: Record<BackupStatus['result'], string> = {
    never: 'No backup attempted',
    running: 'No completion recorded',
    failed: 'Last attempt failed',
    verified: 'Last backup verified',
  };

  const attemptOutcome = $derived(status?.result === 'running' && status.attempt_activity === 'lock_held'
    ? 'Backup runner holds the lock'
    : status?.result === 'running' && status.attempt_activity === 'no_runner'
      ? 'Attempt ended without a recorded outcome'
      : status ? outcomes[status.result] : '');

  const archivePresence: Record<NonNullable<BackupStatus['archive_presence']>, string> = {
    matches_record: 'Found at the configured destination. File metadata matches the verification record.',
    missing: 'Not found at the configured destination. Check the backup storage for a usable copy.',
    changed: 'The archive no longer matches the verification record. Verify it again before relying on it.',
    unavailable: 'Could not check the configured destination. Check the backup mount and permissions.',
    not_checked: 'No matching verification record for the configured destination.',
  };

  const formatter = new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC',
  });

  function datetime(value: string | null | undefined, fallback: string): string {
    if (!value) return fallback;
    const timestamp = Date.parse(value);
    if (Number.isNaN(timestamp)) return fallback;
    return `${formatter.format(timestamp)} UTC`;
  }

  $effect(() => {
    void revision;
    void refresh;
    const controller = new AbortController();
    loading = true;
    error = undefined;
    void fetchAdminBackupStatus(controller.signal, schedule)
      .then((result) => { if (!controller.signal.aborted) status = result; })
      .catch((cause: unknown) => {
        if (controller.signal.aborted) return;
        status = undefined;
        error = cause instanceof ReadTimeoutError ? cause.message : 'SourceLab couldn’t check backup status. Refresh to try again.';
      })
      .finally(() => { if (!controller.signal.aborted) loading = false; });
    return () => controller.abort();
  });
</script>

<section class="backup-status" aria-labelledby={headingID} aria-busy={loading}>
  <div class="heading">
    <h2 id={headingID}>{title}</h2>
    <button type="button" disabled={loading} onclick={() => { refresh += 1; }}>Refresh status</button>
  </div>
  {#if error}
    <p role="status">{error}</p>
  {:else if loading || !status}
    <p role="status">Checking backup status…</p>
  {:else}
    <dl>
      <div><dt>Schedule</dt><dd>{status.enabled ? 'Enabled' : 'Disabled'}</dd></div>
      <div><dt>Backup method</dt><dd>{status.mode === 'incremental' ? 'Incremental (restic)' : 'Full archive (compressed tar)'}</dd></div>
      <div><dt>Runner</dt><dd>{status.runner === 'offline_host' ? 'Host scheduler (SourceLab stopped)' : 'SourceLab (online)'}</dd></div>
      <div><dt>Outcome</dt><dd>{attemptOutcome}</dd></div>
      <div><dt>Next scheduled time</dt><dd>{datetime(status.next_run_at, 'Not scheduled')}</dd></div>
      <div><dt>Last attempted</dt><dd>{datetime(status.last_attempt_at, 'Never')}</dd></div>
      <div><dt>Last verified</dt><dd>{datetime(status.last_success_at, 'Never')}</dd></div>
      {#if status.archive}<div><dt>Last verified backup</dt><dd><code>{status.archive}</code></dd></div>{/if}
      {#if status.archive_presence}
        <div><dt>Archive availability</dt><dd>{archivePresence[status.archive_presence]}</dd></div>
      {/if}
    </dl>
    {#if schedule === 'database'}
      <p>Automatic database archives do not include Lore repository history. Keep an off-host copy for disaster recovery.</p>
    {/if}
    {#if status.runner === 'offline_host'}
      <p>A host scheduler must be configured. It stops SourceLab before copying Lore storage and restarts it afterwards.</p>
    {/if}
    {#if status.mode === 'incremental'}
      <p>Incremental backups require restic, an initialized backup repository, and a password file configured on the server.</p>
    {/if}
    {#if status.message}<p role="status">{status.message}</p>{/if}
  {/if}
</section>

<style>
  .backup-status { display: grid; gap: var(--space-3); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .heading { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: var(--space-3); }
  h2, dl, dd, p { margin: 0; }
  h2 { color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); }
  dl { display: grid; gap: var(--space-2) var(--space-4); grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); }
  dl > div { min-width: 0; }
  dt, p { color: var(--color-ink-2); }
  dt { font: var(--type-caption) var(--font-ui); }
  dd, p { font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  button { min-height: 40px; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; }
  button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 3px; }
</style>
