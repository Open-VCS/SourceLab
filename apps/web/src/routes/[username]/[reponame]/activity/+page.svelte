<script lang="ts">
  import { page } from '$app/state';
  import { RequestStatusError } from '$lib/api/request';
  import { fetchRepositoryActivity, type RepositoryActivity } from '$lib/api/repository-activity';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import UsageTrendChart from '$lib/components/UsageTrendChart.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const identity = $derived(authState.user?.id);
  const date = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' });
  const observed = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' });
  const number = new Intl.NumberFormat();
  const labels = {
    web_commits: { title: 'Recorded web commits', column: 'Web' },
    issues_opened: { title: 'Issues opened', column: 'Issues' },
    pulls_opened: { title: 'Pull requests opened', column: 'PRs' },
  } as const;
  const metrics = ['web_commits', 'issues_opened', 'pulls_opened'] as const;

  let report = $state<RepositoryActivity>();
  let problem = $state('');
  let loading = $state(true);
  let refresh = $state(0);
  const available = $derived(metrics.filter((metric) => report?.days[0]?.[metric] != null));
  const recent = $derived(report ? [...report.days].reverse() : []);
  const hasActivity = $derived(report?.days.some((day) => available.some((metric) => (day[metric] ?? 0) > 0)));

  $effect(() => {
    // Abort on navigation/session changes and clear the prior report before
    // any refresh. Never keep private values after access has changed.
    void refresh;
    report = undefined;
    problem = '';
    loading = true;
    if (authState.status === 'loading' || !owner || !slug) return;
    if (!identity) {
      loading = false;
      problem = 'Sign in as a repository administrator to view activity.';
      return;
    }
    const controller = new AbortController();
    void workspace.repository(owner, slug).then(async (repo) => {
      if (controller.signal.aborted) return;
      const result = await fetchRepositoryActivity(repo.id, controller.signal);
      if (!controller.signal.aborted) report = result;
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) problem = cause instanceof RequestStatusError ? cause.message : 'Unable to load repository activity.';
    }).finally(() => {
      if (!controller.signal.aborted) loading = false;
    });
    return () => controller.abort();
  });
</script>

<svelte:head><title>Activity · {owner}/{slug} · SourceLab</title></svelte:head>

<section class="activity" aria-labelledby="repository-activity-title">
  <header>
    <div>
      <h1 id="repository-activity-title">Repository activity</h1>
      <p>Recorded contributions in this repository over the last 30 UTC dates, including today.</p>
    </div>
    {#if identity}
      <button class="control" type="button" aria-disabled={loading} onclick={() => { if (!loading) refresh++; }}>
        Refresh activity
      </button>
    {/if}
  </header>

  {#if loading}
    <p role="status">Loading repository activity…</p>
  {:else if problem}
    <p class="panel" role="alert">{problem}</p>
  {:else if report}
    <p>Checked <time datetime={report.observed_at}>{observed.format(new Date(report.observed_at))} UTC</time>.</p>
    {#if !available.includes('issues_opened')}<p>Issue activity is unavailable because Issues are disabled.</p>{/if}
    {#if !available.includes('pulls_opened')}<p>Pull request activity is unavailable because Pull requests are disabled.</p>{/if}
    {#if !hasActivity}
      <p class="panel" role="status">No recorded contributions in this period.</p>
    {:else}
      {#each available as metric (metric)}
        {@const points = report.days.map((day) => ({ sampled_at: day.date, count: day[metric] ?? 0 }))}
        <UsageTrendChart label={labels[metric].title} metric="count" {points} latestLabel="today (UTC)" />
      {/each}
    {/if}
    <details class="panel">
      <summary>Exact daily counts</summary>
      <table>
        <caption>Recorded contributions, newest first (UTC)</caption>
        <thead>
          <tr>
            <th scope="col">Date</th>
            {#each available as metric (metric)}
              <th scope="col" title={labels[metric].title} aria-label={labels[metric].title}>{labels[metric].column}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each recent as day (day.date)}
            <tr>
              <th scope="row"><time datetime={day.date}>{date.format(new Date(day.date))}</time></th>
              {#each available as metric (metric)}<td>{number.format(day[metric] ?? 0)}</td>{/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </details>
    <p>Web commits only count contributions SourceLab recorded after a successful web commit. Native Lore pushes and mirrors aren’t included. Counts reflect surviving records, not an audit history, and exclude visits and clones.</p>
  {/if}
</section>

<style>
  .activity { display: grid; gap: var(--space-4); padding: var(--space-4); min-width: 0; }
  header { display: flex; flex-wrap: wrap; align-items: start; justify-content: space-between; gap: var(--space-3); }
  h1, p { margin: 0; }
  p { color: var(--color-ink-2); }
  .control { min-height: 44px; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
  .control[aria-disabled='true'] { opacity: .6; }
  .panel { min-width: 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  summary { cursor: pointer; font-weight: 600; }
  table { width: 100%; border-collapse: collapse; table-layout: fixed; font-size: .85rem; }
  caption { text-align: start; margin-block: var(--space-3) var(--space-2); }
  th, td { border-top: var(--border-width) solid var(--color-line-1); padding: var(--space-2) var(--space-1); text-align: right; overflow-wrap: anywhere; }
  th:first-child { text-align: left; }
</style>
