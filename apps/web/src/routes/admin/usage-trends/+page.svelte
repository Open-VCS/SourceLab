<script lang="ts">
  import { resolve } from '$app/paths';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { fetchUsageTrend, type UsageTrend } from '$lib/api/usage-trends';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import UsageTrendChart from '$lib/components/UsageTrendChart.svelte';

  initialiseAuth();
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium', timeZone: 'UTC' });
  const number = new Intl.NumberFormat();
  let trend = $state<UsageTrend>();
  let error = $state('');
  let refreshing = $state(false);
  let generation = $state(0);
  const descending = $derived(trend ? [...trend.samples].reverse() : []);
  const latest = $derived(descending[0]);
  // Both timestamps are UTC. Only compare against the server's retention window.
  const observedDay = $derived(trend?.observed_at?.slice(0, 10));

  $effect(() => {
    const request = generation;
    if (!authState.isAdmin || authState.status !== 'authenticated') {
      trend = undefined;
      refreshing = false;
      return;
    }
    error = '';
    refreshing = true;
    const abort = new AbortController();
    void fetchUsageTrend(abort.signal).then((data) => {
      if (!abort.signal.aborted && request === generation) trend = data;
    }).catch((cause: unknown) => {
      if (abort.signal.aborted || request !== generation) return;
      if (isRequestAccessDenied(cause)) {
        trend = undefined;
        error = 'Administrator access required. Check your session and try again.';
      } else {
        error = 'Trends temporarily unavailable.';
      }
    }).finally(() => {
      if (!abort.signal.aborted && request === generation) refreshing = false;
    });
    return () => abort.abort();
  });
</script>

<svelte:head><title>Usage trends · SourceLab</title></svelte:head>

<section class="usage-trends" aria-labelledby="usage-trends-heading">
  <header>
    {#if authState.isAdmin}<a href={resolve('/admin/stats')}>Stats and usage</a>{/if}
    <h1 id="usage-trends-heading">Usage trends</h1>
    <p>Daily counts of accounts, repositories, and access groups recorded by this instance. Refreshing checks the stored history without collecting a new sample.</p>
  </header>
  {#if authState.isLoading}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can view usage trends.</p>
  {:else}
    {#if error}
      <div class="panel">
        <p role="alert">{error}{trend ? ' Showing the last successful results.' : ''}</p>
        {#if !trend}<button type="button" onclick={() => { generation += 1; }}>Try again</button>{/if}
      </div>
    {/if}
    {#if trend}
      <div class="snapshot">
        {#if trend.observed_at || latest}
          <div>
            {#if trend.observed_at}
              <p>Last checked: <time datetime={trend.observed_at}>{date.format(new Date(trend.observed_at))} UTC</time></p>
            {/if}
            {#if latest}
              <p>Latest sample: <time datetime={latest.sampled_at}>{date.format(new Date(latest.sampled_at))} UTC</time></p>
              {#if observedDay && latest.sampled_at.slice(0, 10) < observedDay}
                <p role="status">No daily sample for {observedDay} UTC at the last check.</p>
              {/if}
              <p>Showing {number.format(trend.samples.length)} {trend.samples.length === 1 ? 'sample' : 'samples'} from the last {trend.retention_days} UTC dates. Gaps represent dates with no sample.</p>
            {/if}
          </div>
        {/if}
        <button type="button" disabled={refreshing} onclick={() => { generation += 1; }}>Refresh trends</button>
        {#if refreshing}<p role="status">Refreshing usage trends…</p>{/if}
      </div>
    {/if}
    {#if !trend}
      {#if refreshing || !error}<p role="status">Loading usage trends…</p>{/if}
    {:else if trend.samples.length === 0}
      <div class="panel" role="status">
        <h2>{error ? 'No samples at the last successful check' : 'No daily samples yet'}</h2>
        <p>Earlier activity cannot be reconstructed.</p>
      </div>
    {:else}
      <UsageTrendChart label="Users" metric="users" points={trend.samples} />
      <UsageTrendChart label="Repositories" metric="repositories" points={trend.samples} />
      <UsageTrendChart label="Access groups" metric="access_groups" points={trend.samples} />
      <details class="panel">
        <summary>Exact daily counts</summary>
        <table>
          <caption>Recorded counts, newest first (UTC)</caption>
          <thead><tr><th scope="col">Collected</th><th scope="col">Users</th><th scope="col">Repositories</th><th scope="col">Access groups</th></tr></thead>
          <tbody>
            {#each descending as sample (sample.sampled_at)}
              <tr>
                <th scope="row"><time datetime={sample.sampled_at}>{date.format(new Date(sample.sampled_at))}</time></th>
                <td>{number.format(sample.users)}</td>
                <td>{number.format(sample.repositories)}</td>
                <td>{number.format(sample.access_groups)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </details>
      <p>Users include suspended accounts. Repository totals include private and archived records. Counts can fall when records are removed. These are point-in-time totals, not activity or CI run counts.</p>
    {/if}
  {/if}
</section>

<style>
  .usage-trends { display: grid; gap: var(--space-4); max-width: 76rem; min-width: 0; margin-inline: auto; padding: var(--space-6); }
  header { display: grid; gap: var(--space-2); }
  h1, h2, p { margin: 0; }
  p { color: var(--color-ink-2); }
  header a { color: var(--color-signal-1); justify-self: start; }
  .panel { min-width: 0; padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .snapshot { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .snapshot p { font-size: .875rem; }
  .snapshot time { display: inline-block; font-variant-numeric: tabular-nums; }
  button { min-height: 44px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
  summary { cursor: pointer; font-weight: 600; }
  table { width: 100%; border-collapse: collapse; table-layout: fixed; font-size: .85rem; }
  caption { text-align: start; margin: var(--space-3) 0 var(--space-2); }
  th, td { border-top: var(--border-width) solid var(--color-line-1); padding: var(--space-2) var(--space-1); text-align: right; overflow-wrap: anywhere; }
  th:first-child { text-align: left; width: 32%; }
  @media (max-width: 600px) { .usage-trends { padding: var(--space-3); } }
</style>
