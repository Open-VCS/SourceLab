<script lang="ts">
  import { resolve } from '$app/paths';
  import {
    listRepositoryReports,
    type RepositoryReport,
    type ReportStatus,
    type ReportTarget,
    resolveRepositoryReport,
  } from '$lib/api/repository-reports';
  import { reportCategoryLabels } from '$lib/components/ModerationReportForm.svelte';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  initialiseAuth();
  const tabs = [
    { status: 'open', label: 'Open' },
    { status: 'resolved', label: 'Resolved' },
    { status: 'dismissed', label: 'Dismissed' },
  ] as const;
  let selectedStatus = $state<ReportStatus>('open');
  let selectedTarget = $state<ReportTarget>('all');
  let reports = $state<RepositoryReport[]>([]);
  let next = $state<string | null>(null);
  let loaded = $state(false);
  let loading = $state(false);
  let error = $state('');
  let lastAction = $state('');
  let resolving = $state(false);
  let draft = $state<{ report: RepositoryReport; status: 'resolved' | 'dismissed' } | null>(null);
  let generation = 0;
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  const formatDate = (value: string) => Number.isNaN(Date.parse(value)) ? value : date.format(new Date(value));

  $effect(() => {
    if (!authState.isAdmin) return;
    const selected = selectedStatus;
    void load(selected, selectedTarget);
    return () => { generation++; };
  });

  async function load(selected: ReportStatus, target: ReportTarget, after: string | null = null): Promise<void> {
    const request = ++generation;
    loading = true;
    if (!after) {
      reports = [];
      loaded = false;
      next = null;
    }
    error = '';
    try {
      const result = await listRepositoryReports(selected, after, target);
      if (request === generation) {
        reports = after ? [...reports, ...result.items] : result.items;
        next = result.next_after;
        loaded = true;
      }
    } catch (cause: unknown) {
      if (request === generation) error = cause instanceof Error ? cause.message : 'Could not load reports.';
    } finally {
      if (request === generation) loading = false;
    }
  }

  async function confirmResolution(): Promise<void> {
    if (!draft || resolving) return;
    const choice = draft;
    resolving = true;
    error = '';
    lastAction = '';
    try {
      await resolveRepositoryReport(choice.report.id, choice.status);
      draft = null;
      lastAction = choice.status === 'resolved' ? 'Report marked resolved.' : 'Report dismissed.';
      await load(selectedStatus, selectedTarget);
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Could not update the report.';
    } finally {
      resolving = false;
    }
  }
</script>

<svelte:head><title>Abuse reports · SourceLab</title></svelte:head>

<section class="queue" aria-labelledby="queue-title">
  <header>
    <a href={resolve('/admin/settings')}>Server settings</a>
    <h1 id="queue-title">Abuse reports</h1>
    <p>Review reports submitted to this instance. Closing a report records your decision but does not alter a repository or account, or notify anyone.</p>
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p class="error" role="alert">Only instance administrators can review abuse reports.</p>
  {:else}
    <nav aria-label="Report status">
      {#each tabs as tab (tab.status)}
        <button type="button" aria-pressed={selectedStatus === tab.status} disabled={resolving} onclick={() => {
          if (selectedStatus !== tab.status) {
            draft = null;
            lastAction = '';
            selectedStatus = tab.status;
          }
        }}>{tab.label}</button>
      {/each}
    </nav>
    <label class="target-filter">Report target
      <select bind:value={selectedTarget} disabled={resolving} onchange={() => { draft = null; lastAction = ''; }}>
        <option value="all">All targets</option>
        <option value="repository">Repositories</option>
        <option value="profile">Public profiles</option>
      </select>
    </label>
    {#if lastAction}<p role="status">{lastAction}</p>{/if}
    {#if error}
      <p class="error" role="alert">{error}</p>
      <button type="button" onclick={() => { draft = null; void load(selectedStatus, selectedTarget); }}>Reload reports</button>
    {/if}
    {#if loading && !loaded}<p role="status">Loading reports…</p>{/if}
    {#if loaded && !reports.length}<p>No {selectedStatus} reports.</p>{/if}
    <ol class="reports" aria-label="Reports">
      {#each reports as report (report.id)}
        <li>
          <article>
            <div class="card-header">
              <div>
                {#if report.profile_username !== undefined}
                  <h2>@{report.profile_username}</h2>
                  <p>Public profile</p>
                {:else}
                  <h2>{report.repository_path}</h2>
                  <p>Repository</p>
                {/if}
                <p><span class="badge">{reportCategoryLabels[report.category]}</span></p>
              </div>
              <time datetime={report.created_at}>{formatDate(report.created_at)}</time>
            </div>
            <p class="reason">{report.reason}</p>
            {#if report.resolved_at}
              <p class="closed">Closed <time datetime={report.resolved_at}>{formatDate(report.resolved_at)}</time></p>
            {/if}
            {#if report.status !== 'open'}
              <p class="closed">{report.resolved_by_username ? `Reviewed by @${report.resolved_by_username}` : 'Reviewer unavailable'}</p>
            {/if}
            {#if selectedStatus === 'open'}
              {#if draft?.report.id === report.id}
                <div class="actions confirmation">
                  <p>{draft.status === 'resolved' ? 'Mark this report resolved?' : 'Dismiss this report?'}</p>
                  <button type="button" disabled={resolving} onclick={() => { draft = null; }}>Cancel</button>
                  <button type="button" disabled={resolving} onclick={() => { void confirmResolution(); }}>
                    {resolving ? 'Saving…' : draft.status === 'resolved' ? 'Confirm resolution' : 'Confirm dismissal'}
                  </button>
                </div>
              {:else}
                <div class="actions">
                  <button type="button" disabled={resolving} onclick={() => { draft = { report, status: 'dismissed' }; }}>Dismiss</button>
                  <button type="button" disabled={resolving} onclick={() => { draft = { report, status: 'resolved' }; }}>Mark resolved</button>
                </div>
              {/if}
            {/if}
          </article>
        </li>
      {/each}
    </ol>
    {#if next}<button type="button" disabled={loading || resolving} onclick={() => { void load(selectedStatus, selectedTarget, next); }}>{loading ? 'Loading…' : 'Load more'}</button>{/if}
  {/if}
</section>

<style>
  .queue { width: min(64rem, calc(100% - 2 * var(--space-4))); margin: var(--space-8) auto; overflow-wrap: anywhere; }
  header { margin-bottom: var(--space-4); }
  header a { color: var(--color-signal-1); }
  h1 { margin: var(--space-2) 0; font: 700 var(--type-title) var(--font-ui); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  p { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .reason { white-space: pre-wrap; color: var(--color-ink-1); }
  nav, .actions, .card-header { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  nav { padding-bottom: var(--space-3); border-bottom: var(--border-width) solid var(--color-line-1); }
.target-filter { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); margin-top: var(--space-3); }
  button, select { min-height: 38px; padding: var(--space-1) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: 600 var(--type-body) var(--font-ui); cursor: pointer; }
  button[aria-pressed="true"], button:hover:not(:disabled) { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  button:disabled { cursor: not-allowed; opacity: .6; }
  :is(a, button):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .reports { display: grid; gap: var(--space-3); list-style: none; margin: var(--space-4) 0; padding: 0; }
  .reports article { padding: var(--space-4); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  .card-header { justify-content: space-between; }
  .card-header p { margin: var(--space-2) 0 0; }
  time { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .badge { display: inline-block; padding: 0 var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); font: var(--type-meta) var(--font-ui); }
  .actions { justify-content: end; align-items: center; }
  .confirmation p { margin: 0; }
  .closed { margin-bottom: 0; }
  .error { color: var(--color-status-error); }
</style>
