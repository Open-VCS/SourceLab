<script lang="ts">
  import { resolve } from '$app/paths';
  import { fetchInstanceStats, type InstanceStats } from '$lib/api/instance-stats';
  import RuntimeStatus from '$lib/components/RuntimeStatus.svelte';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { authState } from '$lib/auth.svelte';

  const number = new Intl.NumberFormat();
  const timestamp = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  let stats = $state<InstanceStats>();
  let error = $state('');
  let generation = $state(0);
  let denied = $state(false);
  const actor = $derived(authState.isAdmin && authState.status === 'authenticated' ? authState.user?.id : undefined);
  const cards = $derived(stats ? [
    { heading: 'Repositories', count: stats.repositories, route: '/admin/repositories' as const, action: 'Manage repositories', description: `${number.format(stats.public_repositories)} public · ${number.format(stats.private_repositories)} private · ${number.format(stats.archived_repositories)} archived` },
    { heading: 'Users', count: stats.users, route: '/admin/users' as const, action: 'Manage users', description: `Active admins: ${number.format(stats.active_admins)} · Suspended: ${number.format(stats.suspended_users)}` },
    { heading: 'Teams', count: stats.teams, route: '/admin/teams' as const, action: 'View Teams', description: 'Excludes personal namespaces' },
  ] : []);

  $effect(() => {
    const request = generation;
    if (!actor) { stats = undefined; denied = false; return; }
    const lifecycle = new AbortController();
    stats = undefined;
    error = '';
    void fetchInstanceStats(lifecycle.signal).then((snapshot) => {
      if (!lifecycle.signal.aborted && request === generation) { stats = snapshot; denied = false; }
    }).catch((cause: unknown) => {
      if (!lifecycle.signal.aborted && request === generation) {
        denied = isRequestAccessDenied(cause);
        error = denied ? 'Access to the instance overview was denied. Check your session or administrator access.' : 'Unable to load the instance overview.';
      }
    });
    return () => lifecycle.abort();
  });
</script>

<svelte:head><title>Instance overview · SourceLab</title></svelte:head>

<section class="overview" aria-labelledby="instance-overview">
  <header>
    <p class="eyebrow">Administration</p>
    <h1 id="instance-overview">Instance overview</h1>
    <p>Manage the people, repositories, and services on this SourceLab instance.</p>
  </header>
  {#if authState.isLoading}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can view the instance overview.</p>
  {:else if error}
    <div class="panel">
      <p role="alert">{error}</p>
      <button type="button" onclick={() => { generation += 1; }}>Try again</button>
    </div>
  {:else if stats}
    <div class="cards">
      {#each cards as { heading, count, route, action, description } (heading)}
        <section class="panel">
          <h2>{heading}</h2>
          <p class="total">{number.format(count)}</p>
          <p>{description}</p>
          <a href={resolve(route)}>{action}</a>
        </section>
      {/each}
    </div>
    <div class="details">
      <section class="panel">
        <h2>Collaboration</h2>
        <dl>
          <div><dt>Issues</dt><dd>{number.format(stats.issues)} ({number.format(stats.open_issues)} open)</dd></div>
          <div><dt>Pull requests</dt><dd>{number.format(stats.pull_requests)} ({number.format(stats.open_pull_requests)} open)</dd></div>
          <div><dt>Active package versions</dt><dd>{number.format(stats.active_package_versions)}</dd></div>
        </dl>
      </section>
      <section class="panel">
        <h2>Components</h2>
        <dl>
          <div><dt>SourceLab</dt><dd>{stats.version}</dd></div>
          <div><dt>Database</dt><dd>{stats.database.backend}</dd></div>
          <div><dt>Lore client</dt><dd>{stats.lore.status === 'available' ? stats.lore.version || 'Available' : 'Unavailable'}</dd></div>
        </dl>
        <a href={resolve('/admin/stats')}>View stats and usage</a>
      </section>
    </div>
    <p class="checked">Snapshot taken <time datetime={stats.sampled_at}>{timestamp.format(new Date(stats.sampled_at))}</time>.</p>
  {:else}
    <p role="status">Loading instance overview…</p>
  {/if}
  {#if actor && !denied}
    {#key actor}<RuntimeStatus />{/key}
  {/if}
</section>

<style>
  .overview { display: grid; gap: var(--space-5); min-width: 0; padding: var(--space-6); }
  header { display: grid; gap: var(--space-2); }
  h1, h2, p, dl, dd { margin: 0; }
  p, dt { color: var(--color-ink-2); }
  .eyebrow { font-weight: 600; }
  .cards, .details { display: grid; gap: var(--space-4); }
  .cards { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .details { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .panel {
    align-content: start; display: grid; gap: var(--space-3); padding: var(--space-4); min-width: 0;
    background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control);
  }
  .panel h2 { font-size: 1.08rem; }
  .total { color: var(--color-ink-1); font-weight: 700; font-size: 1.75rem; }
  .panel a { color: var(--color-signal-1); justify-self: start; }
  dl > div { display: flex; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); padding: var(--space-2) 0; border-bottom: var(--border-width) solid var(--color-line-1); }
  .checked { font-size: .875rem; }
  @media (max-width: 1040px) { .cards { grid-template-columns: repeat(auto-fit, minmax(min(12rem, 100%), 1fr)); } }
  @media (max-width: 600px) { .overview { padding: var(--space-4); } .details { grid-template-columns: minmax(0, 1fr); } }
</style>
