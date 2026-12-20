<script lang="ts">
  import { resolve } from '$app/paths';
  import { canRetryInstanceStats, fetchInstanceResourceStats, fetchInstanceStats, type InstanceStats } from '$lib/api/instance-stats';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { formatBinaryBytes } from '$lib/format-bytes';
  import { untrack } from 'svelte';

  initialiseAuth();

  let stats = $state<InstanceStats>();
  let loading = $state(true);
  let failure = $state<'unavailable' | 'denied'>();
  let usage = $state<InstanceStats['resource_usage']>(null);
  let resourceDelayed = $state(false);
  let resourceIssue = $state<'unavailable' | 'failed'>();
  let requestFullRefresh = () => {};
  const resourceRefreshMs = 5000;
  const resourceDelayMs = 3 * resourceRefreshMs;
  const maximumInitialRetryMs = 60_000;
  const number = new Intl.NumberFormat();
  const percentage = new Intl.NumberFormat(undefined, { style: 'percent', maximumFractionDigits: 1 });
  const date = new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeStyle: 'medium',
    timeZone: 'UTC',
  });

  $effect(() => {
    if (!authState.isAdmin || authState.status !== 'authenticated') {
      stats = undefined;
      usage = null;
      resourceDelayed = false;
      resourceIssue = undefined;
      return;
    }
    const lifecycle = new AbortController();
    let current: 'full' | 'resources' | undefined;
    let fullQueued = false;
    let initialRetryAfter = Infinity;
    let initialRetryDelayMs = resourceRefreshMs;
    let lastSampleTime = -Infinity;
    let sampleObservedAt = 0;

    function checkResourceFreshness() {
      resourceDelayed = lastSampleTime !== -Infinity && performance.now() - sampleObservedAt >= resourceDelayMs;
    }

    function updateResources(sample: InstanceStats['resource_usage'], snapshotTime?: string) {
      resourceIssue = sample ? undefined : 'unavailable';
      if (sample) {
        const sampledAt = Date.parse(sample.sampled_at);
        if (sampledAt > lastSampleTime) {
          lastSampleTime = sampledAt;
          sampleObservedAt = performance.now();
          usage = sample;
        }
        // Use the server's snapshot time, not the browser's wall clock.
        if (sampledAt === lastSampleTime && snapshotTime) {
          sampleObservedAt = Math.min(sampleObservedAt, performance.now() - Math.max(0, Date.parse(snapshotTime) - sampledAt));
        }
      }
      checkResourceFreshness();
    }

    async function load(kind: NonNullable<typeof current>) {
      if (current || lifecycle.signal.aborted) return;
      current = kind;
      try {
        if (kind === 'full') {
          loading = true;
          failure = undefined;
          const result = await fetchInstanceStats(lifecycle.signal);
          if (!lifecycle.signal.aborted) {
            stats = result;
            updateResources(result.resource_usage, result.sampled_at);
          }
        } else {
          const result = await fetchInstanceResourceStats(lifecycle.signal);
          if (!lifecycle.signal.aborted) updateResources(result.resource_usage, result.observed_at);
        }
      } catch (error) {
        // Retain previous data on failure. Only retry initial, transient failures
        // with the heavier request; after a snapshot, poll resources as usual.
        if (lifecycle.signal.aborted) return;
        if (isRequestAccessDenied(error)) {
          stats = undefined;
          usage = null;
          resourceDelayed = false;
          resourceIssue = undefined;
          lastSampleTime = -Infinity;
          sampleObservedAt = 0;
          initialRetryAfter = Infinity;
          fullQueued = false;
          loading = false;
          failure = 'denied';
        } else if (kind === 'resources') {
          resourceIssue = 'failed';
          checkResourceFreshness();
        } else {
          failure = 'unavailable';
          if (!stats && canRetryInstanceStats(error)) {
            initialRetryAfter = performance.now() + initialRetryDelayMs;
            initialRetryDelayMs = Math.min(2 * initialRetryDelayMs, maximumInitialRetryMs);
          } else {
            initialRetryAfter = Infinity;
          }
        }
      } finally {
        current = undefined;
        if (!lifecycle.signal.aborted) {
          if (kind === 'full') loading = false;
          if (fullQueued) {
            fullQueued = false;
            void load('full');
          }
        }
      }
    }

    function refreshVisibleStats() {
      if (document.visibilityState !== 'visible') return;
      if (stats) {
        checkResourceFreshness();
        void load('resources');
      } else if (performance.now() >= initialRetryAfter) {
        void load('full');
      }
    }

    requestFullRefresh = () => {
      // Keep the button focusable while busy, but ignore repeat activation.
      if (loading) return;
      if (current === 'resources') {
        fullQueued = true;
        loading = true;
      } else {
        void load('full');
      }
    };
    untrack(() => void load('full'));
    const timer = window.setInterval(refreshVisibleStats, resourceRefreshMs);
    document.addEventListener('visibilitychange', refreshVisibleStats);
    return () => {
      lifecycle.abort();
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', refreshVisibleStats);
      requestFullRefresh = () => {};
    };
  });

  const groups = $derived(stats ? [
    {
      name: 'Repositories',
      rows: [
        { name: 'Total repositories', value: stats.repositories },
        { name: 'Public repositories', value: stats.public_repositories },
        { name: 'Private repositories', value: stats.private_repositories },
        { name: 'Archived repositories', value: stats.archived_repositories },
      ],
      note: 'Archived repositories are also counted under their visibility.',
    },
    {
      name: 'Accounts and teams',
      rows: [
        { name: 'Registered accounts', value: stats.users },
        { name: 'Active instance admins', value: stats.active_admins },
        { name: 'Suspended accounts', value: stats.suspended_users },
        { name: 'Teams', value: stats.teams },
      ],
      note: 'Personal namespaces are not counted as teams.',
    },
    {
      name: 'Issues and pull requests',
      rows: [
        { name: 'Total issues', value: stats.issues },
        { name: 'Open issues', value: stats.open_issues },
        { name: 'Total pull requests', value: stats.pull_requests },
        { name: 'Open pull requests', value: stats.open_pull_requests },
      ],
      note: 'Counts include records in public and private repositories.',
    },
    {
      name: 'Storage usage',
      rows: [
        { name: 'Active package versions', value: stats.active_package_versions },
        { name: 'Package payload size', value: formatBinaryBytes(stats.package_payload_bytes) },
      ],
      note: 'Package payload size is the sum of uploaded bytes for active versions. It is not disk usage and does not include Lore repository data, database overhead or backups.',
    },
  ] : []);
</script>

<svelte:head>
  <title>Stats and usage — SourceLab</title>
</svelte:head>

<section class="instance-stats" aria-labelledby="stats-heading">
  <header class="page-heading">
    {#if authState.isAdmin}
      <a href={resolve('/admin/settings')}>Server settings</a>
      <a href={resolve('/admin/usage-trends')}>Usage trends</a>
    {/if}
    <div>
      <p class="eyebrow">Instance administration</p>
      <h1 id="stats-heading">Stats and usage</h1>
      <p>Repository, account, activity, and storage totals for this SourceLab instance.</p>
    </div>
  </header>

  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can view instance statistics.</p>
    <a href={resolve('/dashboard')}>Back to dashboard</a>
  {:else}
    <div class="snapshot">
      <p role="status">
        {#if loading}
          {stats ? 'Refreshing statistics…' : 'Loading instance statistics…'}
        {:else if stats}
          Collected <time datetime={stats.sampled_at}>{date.format(new Date(stats.sampled_at))} UTC</time>
        {/if}
      </p>
      <button type="button" aria-disabled={loading || undefined} onclick={() => requestFullRefresh()}>
        {failure ? 'Try again' : 'Refresh statistics'}
      </button>
    </div>
    {#if failure === 'denied'}
      <p role="alert">Access to instance statistics was denied. Check your session or administrator access, then try again.</p>
    {:else if failure === 'unavailable'}
      <p role="alert">{stats ? 'Could not refresh instance statistics. Showing the last successful results.' : 'Could not load instance statistics. Try again in a moment.'}</p>
    {/if}
    {#if stats}
      {@const ranking = stats.repository_usage}
      <section class="card resources" aria-labelledby="resource-heading">
        <div class="resource-heading">
          <h2 id="resource-heading">Server resources</h2>
          {#if usage}
            <time datetime={usage.sampled_at}>{date.format(new Date(usage.sampled_at))} UTC</time>
          {/if}
        </div>
        <div role="status">
          {#if resourceIssue || resourceDelayed}
            <p>
              {#if resourceIssue === 'failed'}Could not refresh server resources.
              {:else if resourceIssue === 'unavailable'}No current resource sample is available.{/if}
              {#if resourceDelayed}<strong>Resource readings are delayed.</strong>{/if}
              {#if usage}Showing the last available sample.{/if}
            </p>
          {/if}
        </div>
        <dl class="resource-details">
          <div><dt>CPU usage</dt><dd>{usage?.cpu_percent != null ? percentage.format(usage.cpu_percent / 100) : 'Not available'}</dd></div>
          <div><dt>HTTP response rate</dt><dd>{usage?.http_response_bytes_per_second != null ? `${formatBinaryBytes(usage.http_response_bytes_per_second)}/s` : 'Not available'}</dd></div>
          <div><dt>Memory in use</dt><dd>{usage?.memory_bytes != null ? formatBinaryBytes(usage.memory_bytes) : 'Not available'}</dd></div>
          {#if usage?.memory_limit_bytes != null}
            <div><dt>Memory limit</dt><dd>{formatBinaryBytes(usage.memory_limit_bytes)}</dd></div>
          {/if}
          <div><dt>Lore data volume used</dt><dd>{usage?.storage ? formatBinaryBytes(usage.storage.used_bytes) : 'Not available'}</dd></div>
          {#if usage?.storage}
            <div><dt>Volume available</dt><dd>{formatBinaryBytes(usage.storage.available_bytes)}</dd></div>
            <div><dt>Volume capacity</dt><dd>{formatBinaryBytes(usage.storage.capacity_bytes)}</dd></div>
          {/if}
        </dl>
        {#if usage?.scope === 'linux_cgroup_v2'}
          <p>CPU and memory cover this Linux control group and may include other services. 100% CPU means one fully used core.</p>
        {:else if usage?.scope === 'sourcelab_process'}
          <p>CPU and resident memory cover the SourceLab process only, not the Lore server or other processes. 100% CPU means one fully used core.</p>
        {:else}
          <p>CPU and memory counters are not available on this server.</p>
        {/if}
        <p>Resource readings refresh every five seconds while this tab is visible. Use Refresh statistics to update repository and account totals.</p>
        <p>HTTP rate counts body bytes from completed SourceLab responses. It excludes native Lore transfers and is not total network traffic.</p>
        {#if usage?.storage}
          <p>Volume figures cover the entire filesystem backing Lore data, including unrelated files on that volume.</p>
        {/if}
      </section>
      <section class="card" aria-labelledby="repo-size-heading">
        <h2 id="repo-size-heading">Top 10 repositories by tracked file size</h2>
        <p>{number.format(ranking.measured_count)} of {number.format(ranking.eligible_count)} eligible repositories measured in the last 24 hours.
          {#if ranking.stale_count > 0}
            {number.format(ranking.stale_count)} with older readings excluded.
          {/if}
        </p>
        <p>Sizes count tracked files at the measured default-branch revision. They do not include history or account for shared Lore storage.</p>
        {#if ranking.top_repositories.length > 0}
          <table aria-labelledby="repo-size-heading">
            <thead>
              <tr><th scope="col">Repository</th><th scope="col">Tracked size</th><th scope="col">Measured (UTC)</th></tr>
            </thead>
            <tbody>
              {#each ranking.top_repositories as item (item.id)}
                <tr>
                  <th scope="row">
                    <span class="repo-title">{item.namespace ? `${item.namespace}/${item.slug}` : item.slug}</span>
                    <span class="repo-extra" title={item.id}>{item.id.slice(0, 8)}{item.archived ? ' · Archived' : ''}</span>
                  </th>
                  <td class="repo-size" title={`${number.format(item.logical_bytes)} bytes`}>{formatBinaryBytes(item.logical_bytes)}</td>
                  <td><time datetime={item.measured_at}>{date.format(new Date(item.measured_at))}</time></td>
                </tr>
              {/each}
            </tbody>
          </table>
        {:else if ranking.eligible_count > 0}
          <p>No recent repository measurements are available yet.</p>
        {:else}
          <p>There are no provisioned repositories to measure.</p>
        {/if}
      </section>
      <div class="cards">
        {#each groups as group, i (group.name)}
          <section class="card" aria-labelledby={`stats-panel-${i}`}>
            <h2 id={`stats-panel-${i}`}>{group.name}</h2>
            <dl>
              {#each group.rows as row (row.name)}
                <div>
                  <dt>{row.name}</dt>
                  <dd>{typeof row.value === 'number' ? number.format(row.value) : row.value}</dd>
                </div>
              {/each}
            </dl>
            <p>{group.note}</p>
          </section>
        {/each}
      </div>
      <section class="card" aria-labelledby="system-heading">
        <h2 id="system-heading">System</h2>
        <dl class="system-details">
          <div><dt>SourceLab version</dt><dd>{stats.version || 'Unknown'}</dd></div>
          <div><dt>Database engine</dt><dd>{stats.database.backend}</dd></div>
          <div><dt>Lore CLI</dt><dd>{stats.lore.status === 'available' ? stats.lore.version || 'Available' : 'Unavailable'}</dd></div>
        </dl>
        <p>The Lore CLI version check does not measure native server health.</p>
      </section>
    {/if}
  {/if}
</section>

<style>
  .instance-stats { display: grid; gap: var(--space-5); width: min(100%, 72rem); margin-inline: auto; padding: clamp(1rem, 3vw, 2rem); min-width: 0; }
  dl > div { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, auto); gap: var(--space-3); padding-block: var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); align-items: baseline; }
  .page-heading, .page-heading div { display: grid; gap: var(--space-2); justify-items: start; min-width: 0; }
  h1, h2, p, dl, dd { margin: 0; }
  .eyebrow { color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); text-transform: uppercase; }
  p, dt { color: var(--color-ink-2); }
  a { color: var(--color-signal-1); width: fit-content; }
  .snapshot { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); flex-wrap: wrap; min-width: 0; }
  .snapshot button { min-height: 2.5rem; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-selected); color: var(--color-ink-1); }
  .snapshot button[aria-disabled="true"] { opacity: .6; cursor: default; }
  .cards { display: grid; gap: var(--space-4); grid-template-columns: repeat(auto-fit, minmax(min(100%, 23rem), 1fr)); }
  .card { display: grid; align-content: start; min-width: 0; gap: var(--space-3); padding: clamp(1rem, 2vw, 1.5rem); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h2 { font-size: 1.1rem; }
  .resource-heading { display: flex; align-items: baseline; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); }
  .resources [role='status']:empty { position: absolute; }
  .resource-heading time { color: var(--color-ink-2); font-size: .875rem; }
  .resource-details { display: grid; gap: 0 var(--space-5); grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr)); }
  .system-details > div { grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); }
  dd { text-align: end; font-variant-numeric: tabular-nums; font-weight: 600; }
  dd, dt, p { overflow-wrap: anywhere; }
  .card p { font-size: .875rem; }
  table { width: 100%; border-collapse: collapse; table-layout: fixed; font-size: .875rem; }
  th, td { text-align: start; vertical-align: top; padding: var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); overflow-wrap: anywhere; }
  th:first-child { width: 45%; padding-inline-start: 0; }
  thead th { color: var(--color-ink-2); }
  td:last-child, thead th:last-child { padding-inline-end: 0; }
  .repo-title, .repo-extra { display: block; }
  .repo-extra { color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); }
  .repo-size { font-variant-numeric: tabular-nums; }
</style>
