<script lang="ts">
  import { page } from '$app/state';
  import { RequestStatusError } from '$lib/api/request';
  import { fetchRepositoryActivity, type RepositoryActivity } from '$lib/api/repository-activity';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import UsageTrendChart from '$lib/components/UsageTrendChart.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';
  import CommitContributors from './CommitContributors.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const identity = $derived(authState.user?.id);
  const date = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' });
  const observed = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' });
  const number = new Intl.NumberFormat();
  const labels = {
    commits: { title: 'Commits', column: 'Commits' },
    issues_opened: { title: 'Issues opened', column: 'Issues' },
    pulls_opened: { title: 'Pull requests opened', column: 'PRs' },
  } as const;
  const workMetrics = ['issues_opened', 'pulls_opened'] as const;
  const pollInterval = 4_000;
  // Give a server scan (up to 55 seconds) one bounded window to finish.
  const pollWindow = 60_000;
  const maxPolls = 14;
  const collectionRetry = 'Commit activity is not ready yet. Use Refresh activity to check again.';

  let report = $state<RepositoryActivity>();
  let problem = $state('');
  let pollProblem = $state('');
  let loading = $state(true);
  let refresh = $state(0);
  const availableWork = $derived(workMetrics.filter((metric) => report?.days[0]?.[metric] != null));
  const columns = $derived(['commits', ...availableWork] as const);
  const recent = $derived(report ? [...report.days].reverse() : []);
  const commitActivity = $derived(report?.commit_activity);
  const commitPoints = $derived.by(() => {
    if (commitActivity?.state !== 'observed' || !report) return undefined;
    const points = report.days.flatMap((day) =>
      day.commits == null ? [] : [{ sampled_at: day.date, count: day.commits }]);
    // Don't present missing days as zero or a partial chart as the whole period.
    return points.length === report.days.length ? points : undefined;
  });
  const commitTotal = $derived(commitPoints?.reduce((total, point) => total + point.count, 0));
  const hasWorkActivity = $derived(report?.days.some((day) => availableWork.some((metric) => (day[metric] ?? 0) > 0)));

  $effect(() => {
    // Every refresh is a fresh access check. Abort this report, including any
    // pending poll, if the repository, signed-in account or user intent changes.
    void refresh;
    const pathOwner = owner;
    const pathSlug = slug;
    const signedIn = identity;
    report = undefined;
    problem = '';
    pollProblem = '';
    loading = true;
    if (authState.status === 'loading' || !pathOwner || !pathSlug) return;
    if (!signedIn) {
      loading = false;
      problem = 'Sign in as a repository administrator to view activity.';
      return;
    }
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let polls = 0;
    let pollUntil: number | undefined;
    const errorMessage = (cause: unknown) =>
      cause instanceof RequestStatusError ? cause.message : 'Unable to load repository activity.';

    function schedule(repositoryId: string) {
      if (controller.signal.aborted) return;
      pollUntil ??= Date.now() + pollWindow;
      if (polls >= maxPolls || Date.now() + pollInterval > pollUntil || document.hidden) {
        pollProblem = collectionRetry;
        return;
      }
      timer = setTimeout(() => {
        if (controller.signal.aborted) return;
        if (document.hidden || Date.now() >= (pollUntil ?? 0)) {
          pollProblem = collectionRetry;
          return;
        }
        polls++;
        void load(repositoryId, true);
      }, pollInterval);
    }

    async function load(repositoryId: string, polling = false) {
      try {
        const result = await fetchRepositoryActivity(repositoryId, controller.signal);
        if (controller.signal.aborted) return;
        report = result;
        if (result.commit_activity?.state === 'collecting') schedule(repositoryId);
      } catch (cause) {
        if (controller.signal.aborted) return;
        const denied = cause instanceof RequestStatusError && [401, 403, 404].includes(cause.status);
        if (polling && !denied) {
          pollProblem = 'Could not check commit activity. Use Refresh activity to try again.';
        } else {
          report = undefined;
          problem = errorMessage(cause);
        }
      } finally {
        if (!controller.signal.aborted) loading = false;
      }
    }

    void workspace.repository(pathOwner, pathSlug).then(async (repo) => {
      if (!controller.signal.aborted) await load(repo.id);
    }).catch((cause: unknown) => {
      if (controller.signal.aborted) return;
      problem = errorMessage(cause);
      loading = false;
    });

    return () => {
      controller.abort();
      clearTimeout(timer);
    };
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
    <p>Activity checked <time datetime={report.observed_at}>{observed.format(new Date(report.observed_at))} UTC</time>.</p>
    <section class="panel" aria-labelledby="lore-commit-activity-title">
      <h2 id="lore-commit-activity-title">Lore commit activity</h2>
      <p>Counts cover the active branches reported by Lore, including commits made through the web, native Lore and mirrors that are part of that history. The same revision on multiple branches counts once.</p>
      {#if commitActivity?.checked_at}
        <p>Last Lore check: <time datetime={commitActivity.checked_at}>{observed.format(new Date(commitActivity.checked_at))} UTC</time>.</p>
      {/if}
      {#if commitActivity?.branch_count != null}
        <p>Lore reported {number.format(commitActivity.branch_count)} {commitActivity.branch_count === 1 ? 'active branch' : 'active branches'}.</p>
      {/if}
      {#if commitTotal !== undefined}
        <p><strong>{number.format(commitTotal)} {commitTotal === 1 ? 'commit' : 'commits'}</strong> in this period.</p>
      {:else if commitActivity?.state === 'collecting'}
        <p role="status">{pollProblem || 'Waiting for Lore commit activity…'}</p>
      {:else if commitActivity?.state === 'incomplete' || commitActivity?.state === 'observed'}
        <p role="status">The Lore check was incomplete. Commit totals and contributor counts are not available.</p>
      {:else}
        <p role="status">Commit activity is unavailable. Use Refresh activity to check again.</p>
      {/if}
    </section>

    {#if commitPoints && commitActivity}
      <UsageTrendChart label="Commits" metric="count" points={commitPoints} latestLabel="today (UTC)" />
      <CommitContributors contributors={commitActivity.contributors} />
    {/if}
    {#if !availableWork.includes('issues_opened')}<p>Issue activity is unavailable because Issues are disabled.</p>{/if}
    {#if !availableWork.includes('pulls_opened')}<p>Pull request activity is unavailable because Pull requests are disabled.</p>{/if}
    {#if commitTotal === 0 && !hasWorkActivity}
      <p class="panel" role="status">No recorded contributions in this period.</p>
    {/if}
    {#if hasWorkActivity || (commitTotal ?? 0) > 0}
      {#each availableWork as metric (metric)}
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
            {#each columns as metric}
              <th scope="col" title={labels[metric].title} aria-label={labels[metric].title}>{labels[metric].column}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each recent as day (day.date)}
            <tr>
              <th scope="row"><time datetime={day.date}>{date.format(new Date(day.date))}</time></th>
              {#each columns as metric}
                {@const value = metric === 'commits' && !commitPoints ? null : day[metric]}
                <td>
                  {#if value == null}
                    <span class="visually-hidden">Not available</span><span aria-hidden="true">—</span>
                  {:else}
                    {number.format(value)}
                  {/if}
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </details>
    <p>Counts reflect the reported revision history and surviving issue and pull request records. They are not an audit history and do not include visits or clones.</p>
  {/if}
</section>

<style>
  .activity { display: grid; gap: var(--space-4); padding: var(--space-4); min-width: 0; }
  header { display: flex; flex-wrap: wrap; align-items: start; justify-content: space-between; gap: var(--space-3); }
  h1, h2, p { margin: 0; }
  p { color: var(--color-ink-2); }
  section.panel { display: grid; gap: var(--space-2); }
  .control { min-height: 44px; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
  .control[aria-disabled='true'] { opacity: .6; }
  .panel { min-width: 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  summary { cursor: pointer; font-weight: 600; }
  table { width: 100%; border-collapse: collapse; table-layout: fixed; font-size: .85rem; }
  caption { text-align: start; margin-block: var(--space-2) var(--space-3); color: var(--color-ink-2); }
  th, td { padding: var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); text-align: right; overflow-wrap: anywhere; }
  th:first-child { text-align: left; }
</style>
