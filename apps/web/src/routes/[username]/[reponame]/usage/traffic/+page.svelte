<script lang="ts">
  import { page } from '$app/state';
  import { fetchOverviewTraffic, type OverviewTraffic } from '$lib/api/overview-traffic';
  import { RequestStatusError } from '$lib/api/request';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const usageURL = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}/usage`);
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
  const number = new Intl.NumberFormat();
  let report = $state<OverviewTraffic>();
  let error = $state('');
  let loading = $state(true);
  let refresh = $state(0);

  $effect(() => {
    void refresh;
    const identity = authState.user?.id;
    report = undefined;
    error = '';
    loading = true;
    if (authState.status === 'loading' || !owner || !slug) return;
    if (!identity) {
      error = 'Sign in as a repository administrator to view overview traffic.';
      loading = false;
      return;
    }
    const abort = new AbortController();
    void workspace.repository(owner, slug).then(async (repo) => {
      if (abort.signal.aborted) return;
      const result = await fetchOverviewTraffic(repo.id, abort.signal);
      if (!abort.signal.aborted) report = result;
    }).catch((cause: unknown) => {
      if (!abort.signal.aborted) error = cause instanceof RequestStatusError ? cause.message : 'Unable to load overview traffic.';
    }).finally(() => {
      if (!abort.signal.aborted) loading = false;
    });
    return () => abort.abort();
  });
</script>

<svelte:head><title>Overview traffic · {owner}/{slug} · SourceLab</title></svelte:head>

<section class="traffic" aria-labelledby="traffic-heading">
  <header>
    <div>
      <a href={usageURL}>Storage usage</a>
      <h1 id="traffic-heading">Overview traffic</h1>
      <p>Recorded successful web overview responses for this repository.</p>
    </div>
    {#if authState.isAuthenticated}
      <button class="control" type="button" aria-disabled={loading} onclick={() => { if (!loading) refresh++; }}>Refresh traffic</button>
    {/if}
  </header>
  {#if loading}
    <p role="status">Loading overview traffic…</p>
  {:else if error}
    <p class="panel" role="alert">{error}</p>
  {:else if report}
    {#if !report.selected}
      <p class="panel" role="status">This repository isn’t selected for recording. An instance operator can opt in through the instance configuration.</p>
    {:else}
      {#if !report.recording}<p class="panel" role="status">Recording is paused while this instance is read-only.</p>{/if}
      <p>Last 14 UTC dates through <time datetime={report.through}>{date.format(new Date(report.through))}</time>.</p>
      {#if report.days.length > 0}
        <div class="panel">
          <table>
            <caption>Stored daily response counts (UTC)</caption>
            <thead><tr><th scope="col">Date</th><th scope="col">Recorded responses</th></tr></thead>
            <tbody>
              {#each report.days as day (day.date)}
                <tr><th scope="row"><time datetime={day.date}>{date.format(new Date(day.date))}</time></th><td>{number.format(day.reads)}</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else}
        <p class="panel" role="status">No responses have been recorded in this period.</p>
      {/if}
      <p>Counts update in batches and can miss responses. An unlisted day does not mean no one opened the repository. This is not a count of people, page views, or native Lore clones.</p>
    {/if}
  {/if}
</section>

<style>
  .traffic { display: grid; gap: var(--space-4); min-width: 0; padding: var(--space-4); }
  header { display: flex; flex-wrap: wrap; align-items: start; justify-content: space-between; gap: var(--space-3); }
  h1, p { margin: 0; }
  p { color: var(--color-ink-2); }
  a { color: var(--color-signal-1); }
  .control { min-height: 44px; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
  .control[aria-disabled='true'] { opacity: .6; }
  .panel { min-width: 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  table { width: 100%; border-collapse: collapse; }
  caption { text-align: start; margin-block-end: var(--space-2); }
  th, td { border-top: var(--border-width) solid var(--color-line-1); padding: var(--space-2) var(--space-1); text-align: right; }
  th:first-child { text-align: left; }
</style>
