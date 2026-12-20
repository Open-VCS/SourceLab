<script lang="ts">
  import { feedback } from '$lib/feedback';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { getContext } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import {
    fetchWorkAccess,
    fetchWorkActivity,
    fetchWorkItems,
    fetchWorkTodos,
    setWorkStar,
    setWorkTodo,
    type WorkAccess,
    type WorkAccessFilter,
    type WorkActivityKind,
    type WorkActivityScope,
    type WorkItem,
    type WorkItemFilter,
  } from '$lib/api/work';
  import { authState } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import WorkFilters from '$lib/dashboard/WorkFilters.svelte';
  import WorkIcon from '$lib/dashboard/WorkIcon.svelte';
  import WorkPanel from '$lib/dashboard/WorkPanel.svelte';
  import WorkRow from '$lib/dashboard/WorkRow.svelte';

  const username = $derived(authState.user?.username ?? '');
  const avatar = $derived(username.trim().slice(0, 2).toUpperCase());
  const views = {
    home: 'Home',
    issues: 'Issues',
    pulls: 'Pull requests',
    activity: 'Activity',
    repositories: 'Repositories',
    todo: 'To-do list',
  } as const;
  const activityOptions = [
    ['mine', 'Your activity'],
    ['repositories', 'Your repositories'],
    ['starred', 'Starred repositories'],
    ['all', 'All visible activity'],
  ] as const;
  const activityKindsOptions: ReadonlyArray<readonly [WorkActivityKind, string]> = [
    ['all', 'All events'],
    ['revisions', 'Lore revisions'],
    ['pulls', 'Pull requests'],
    ['issues', 'Issues'],
    ['comments', 'Comments'],
    ['reviews', 'Reviews'],
    ['repositories', 'Repositories'],
  ];
  const accessOptions = [
    ['recent', 'Recently viewed'],
    ['repositories', 'Repositories'],
    ['starred', 'Starred'],
  ] as const;

  function pick<T extends string>(param: string, options: readonly T[], fallback: T): T {
    return options.find((option) => option === page.url.searchParams.get(param)) ?? fallback;
  }
  const view = $derived(pick('view', Object.keys(views) as Array<keyof typeof views>, 'home'));
  const attentionFilter = $derived<WorkItemFilter | 'todo'>(pick('attention', ['attention', 'review_requested', 'assigned_issues', 'assigned_pulls', 'todo'], 'attention'));
  const issueFilter = $derived<WorkItemFilter>(pick('issues', ['assigned_issues', 'all_issues'], 'assigned_issues'));
  const pullFilter = $derived<WorkItemFilter>(pick('pulls', ['assigned_pulls', 'review_requested', 'created_pulls', 'all_pulls'], view === 'home' ? 'assigned_pulls' : 'all_pulls'));
  const activityScope = $derived<WorkActivityScope>(pick('scope', activityOptions.map(([key]) => key), view === 'activity' ? 'repositories' : 'mine'));
  let activityRefresh = $state(0);
  const activityKind = $derived<WorkActivityKind>(pick('kind', activityKindsOptions.map(([key]) => key), 'all'));
  const accessFilter = $derived<WorkAccessFilter>(pick('access', accessOptions.map(([key]) => key), view === 'home' ? 'recent' : 'repositories'));

  const workCounts = getContext<{ value: Record<string, number>; set(value: Record<string, number>): void; todo?: number; setTodo(value: number): void }>('work-counts');
  const counts = $derived(workCounts?.value ?? {});
  let starRevision = $state(0);
  let starring = $state<string | null>(null);
  let starError = $state('');
  let starMessage = $state('');
  let todoRevision = $state(0);
  let todoError = $state('');
  let todoMessage = $state('');
  let updatingTodo = $state(false);

  async function loadTodos(offset: number) {
    const result = await fetchWorkTodos(offset);
    workCounts?.setTodo(result.total);
    return result;
  }

  async function toggleTodo(kind: string, id: string, title: string, enabled: boolean): Promise<void> {
    if (updatingTodo) return;
    updatingTodo = true;
    todoError = '';
    todoMessage = '';
    try {
      await setWorkTodo(kind, id, enabled);
      todoMessage = enabled ? `${title} added to your to-do list.` : `${title} marked done.`;
      if (view === 'todo' || attentionFilter === 'todo') todoRevision++;
      else workCounts?.setTodo((await fetchWorkTodos()).total);
    } catch {
      todoError = 'Could not update this to-do. Please try again.';
    } finally {
      updatingTodo = false;
    }
  }

  function todoKind(kind: string): string {
    return kind === 'pull_request' ? 'pull' : kind;
  }


  function filterHref(param: string, key: string): string {
    const params = new URLSearchParams(page.url.searchParams.toString());
    params.set(param, key);
    return `/dashboard?${params.toString()}`;
  }

  function loadAttention(offset: number): Promise<{ items: Array<WorkItem | WorkAccess>; next_offset: number | null }> {
    return attentionFilter === 'todo' ? loadTodos(offset) : loadItems(attentionFilter, offset);
  }

  async function loadItems(filter: WorkItemFilter, offset: number) {
    const result = await fetchWorkItems(filter, offset);
    workCounts?.set(result.counts);
    return result;
  }

  async function toggleStar(repositoryID: string, title: string, enabled: boolean): Promise<void> {
    if (starring !== null) return;
    starring = repositoryID;
    starMessage = '';
    starError = '';
    try {
      await setWorkStar(repositoryID, enabled);
      starMessage = enabled ? `${title} starred.` : `${title} unstarred.`;
      starRevision++;
    } catch {
      starError = 'Could not update this star. Please try again.';
    } finally {
      starring = null;
    }
  }

  const activityKinds: Record<string, string> = {
    issue_opened: 'Opened an issue',
    issue_commented: 'Commented on an issue',
    issue_closed: 'Closed an issue',
    pull_request_opened: 'Opened a pull request',
    pull_request_commented: 'Commented on a pull request',
    pull_request_reviewed: 'Reviewed a pull request',
    pull_request_merged: 'Merged a pull request',
    lore_revision: 'Pushed a Lore revision',
    lore_revision_observed: 'New native Lore revision observed',
    repository_created: 'Created a repository',
  };

  const accessEmpty = $derived(
    accessFilter === 'recent' ? 'No recent visits yet. Open a repository, issue, or pull request to add it here.'
      : accessFilter === 'starred' ? 'No starred repositories yet. Star a repository to keep it within reach.'
      : 'You do not have any repositories here yet.',
  );
  const activityEmpty = $derived(
    activityScope === 'mine' ? 'Your recent activity will appear here.'
      : activityScope === 'repositories' ? 'No recent activity in your repositories.'
        : activityScope === 'starred' ? 'No matching activity in your starred repositories.'
      : 'No visible activity yet.',
  );
</script>

<svelte:head>
  <title>{view === 'home' ? 'Dashboard' : views[view]} — SourceLab</title>
  <meta name="description" content="Your SourceLab workspace and repository activity." />
</svelte:head>

{#snippet attentionPanel()}
  <WorkPanel queryKey={attentionFilter === 'todo' ? `todos:${todoRevision}` : attentionFilter} id="attention-title" title="Items that need your attention"
    fetchPage={loadAttention}
    empty="You're all caught up." emptyDetail={attentionFilter === 'todo' ? 'There are no open to-dos.' : 'There are no open assignments in this view.'}>
    {#snippet filters()}
      <WorkFilters label="Attention filters" active={attentionFilter} filters={[
        { key: 'attention', label: 'All assignments', href: filterHref('attention', 'attention'), count: counts.attention },
        { key: 'review_requested', label: 'Review requested', href: filterHref('attention', 'review_requested'), count: counts.review_requested },
        { key: 'assigned_issues', label: 'Assigned issues', href: filterHref('attention', 'assigned_issues'), count: counts.assigned_issues },
        { key: 'assigned_pulls', label: 'Assigned pulls', href: filterHref('attention', 'assigned_pulls'), count: counts.assigned_pulls },
        { key: 'todo', label: 'To-dos', href: filterHref('attention', 'todo'), count: workCounts?.todo },
      ]} />
    {/snippet}
    {#snippet row(item)}
      <WorkRow kind={item.kind} href={item.href} title={item.title} context={item.repository} state={'state' in item ? item.state : undefined}>
        {#snippet action()}{@render todoAction(todoKind(item.kind), item.id, item.title, attentionFilter !== 'todo')}{/snippet}
      </WorkRow>
    {/snippet}
    {#snippet footer()}<a href="/dashboard?view=todo">Your to-do list</a>{/snippet}
  </WorkPanel>
{/snippet}

{#snippet activityPanel()}
  <WorkPanel queryKey={`${activityScope}:${activityKind}:${activityRefresh}`} id="activity-title" title={view === 'activity' ? 'Development timeline' : 'Latest updates'} timeline
    fetchPage={(offset) => fetchWorkActivity(activityScope, offset, activityKind)}
    empty={activityKind === 'all' ? activityEmpty : 'No events match these filters.'}>
    {#snippet filters()}
      {#if view === 'activity'}
        <WorkFilters label="Activity scope" active={activityScope}
          filters={activityOptions.map(([key,label]) => ({key,label,href:filterHref('scope',key)}))} />
        <WorkFilters label="Event type" active={activityKind}
          filters={activityKindsOptions.map(([key,label]) => ({key,label,href:filterHref('kind',key)}))} />
        <button type="button" class="refresh-activity" onclick={() => activityRefresh++}>Refresh activity</button>
      {:else}
      <label class="scope">
        <span class="visually-hidden">Activity scope</span>
        <select value={activityScope} onchange={(event) => {
          void goto(filterHref('scope', event.currentTarget.value), { reset: false });
        }}>
          {#each activityOptions as [key, label] (key)}
            <option value={key}>{label}</option>
          {/each}
        </select>
      </label>
      {/if}
    {/snippet}
    {#snippet row(item)}
      <WorkRow kind={item.kind} href={item.href} title={item.title} actor={view === 'activity' ? item.actor : undefined}
        context={[activityKinds[item.kind], view === 'home' ? item.actor : '', item.repository].filter(Boolean).join(' · ')} occurredAt={item.occurred_at} timeline />
    {/snippet}
    {#snippet footer()}{#if view === 'home'}<a href="/dashboard?view=activity&scope=all">All activity</a>{/if}{/snippet}
  </WorkPanel>
{/snippet}

{#snippet pullsPanel()}
  <WorkPanel queryKey={pullFilter} id="pulls-title" title="Pull requests" fetchPage={(offset) => loadItems(pullFilter, offset)}
    empty={pullFilter === 'created_pulls' ? 'You have not created any pull requests yet.'
      : pullFilter === 'assigned_pulls' ? 'No pull requests assigned to you.'
      : pullFilter === 'review_requested' ? 'No open pull requests awaiting your review.'
      : 'No visible pull requests yet.'}>
    {#snippet filters()}
      <WorkFilters label="Pull request filters" active={pullFilter} filters={[
        { key: 'assigned_pulls', label: 'Assigned to you', href: filterHref('pulls', 'assigned_pulls'), count: counts.assigned_pulls },
        { key: 'review_requested', label: 'Review requested', href: filterHref('pulls', 'review_requested'), count: counts.review_requested },
        { key: 'created_pulls', label: 'Created by you', href: filterHref('pulls', 'created_pulls'), count: counts.created_pulls },
        ...(view !== 'home' ? [{ key: 'all_pulls', label: 'All visible', href: filterHref('pulls', 'all_pulls'), count: counts.all_pulls }] : []),
      ]} />
    {/snippet}
    {#snippet row(item)}
      <WorkRow kind={item.kind} href={item.href} title={item.title} context={item.repository} state={item.draft && item.state === 'open' ? 'Draft' : item.state}>
        {#snippet action()}{@render todoAction(todoKind(item.kind), item.id, item.title, true)}{/snippet}
      </WorkRow>
    {/snippet}
    {#snippet footer()}{#if view === 'home'}<a href="/dashboard?view=pulls">All pull requests</a>{/if}{/snippet}
  </WorkPanel>
{/snippet}

{#snippet issuesPanel()}
  <WorkPanel queryKey={issueFilter} id="issues-title" title="Issues" fetchPage={(offset) => loadItems(issueFilter, offset)}
    empty={issueFilter === 'assigned_issues' ? 'You have no assigned issues.' : 'No visible issues yet.'}>
    {#snippet filters()}
      <WorkFilters label="Issue filters" active={issueFilter} filters={[
        { key: 'assigned_issues', label: 'Assigned to you', href: filterHref('issues', 'assigned_issues'), count: counts.assigned_issues },
        { key: 'all_issues', label: 'All visible', href: filterHref('issues', 'all_issues'), count: counts.all_issues },
      ]} />
    {/snippet}
    {#snippet row(item)}
      <WorkRow kind={item.kind} href={item.href} title={item.title} context={item.repository} state={item.draft && item.state === 'open' ? 'Draft' : item.state} occurredAt={item.occurred_at}>
        {#snippet action()}{@render todoAction(todoKind(item.kind), item.id, item.title, true)}{/snippet}
      </WorkRow>
    {/snippet}
  </WorkPanel>
{/snippet}

{#snippet todoAction(kind: string, id: string, title: string, enabled: boolean)}
  <button type="button" class="row-action" title={enabled ? 'Add to to-do list' : 'Mark done'}
    aria-label={(enabled ? 'Add to to-do list: ' : 'Mark done: ') + title} disabled={updatingTodo}
    onclick={() => void toggleTodo(kind, id, title, enabled)}>
    <WorkIcon kind={enabled ? 'todo' : 'check'} />
  </button>
{/snippet}

{#snippet todoPanel()}
  <WorkPanel queryKey={`todos:${todoRevision}`} id="todo-title" title="Outstanding to-dos"
    fetchPage={loadTodos} empty="Your to-do list is clear." emptyDetail="Add an issue or pull request from your workspace to come back to it later.">
    {#snippet row(item)}
      <WorkRow kind={item.kind} href={item.href} title={item.title} context={item.repository}>
        {#snippet action()}{@render todoAction(todoKind(item.kind), item.id, item.title, false)}{/snippet}
      </WorkRow>
    {/snippet}
  </WorkPanel>
{/snippet}

{#snippet accessPanel()}
  {#if starError}<p class="star-error" role="alert">{starError}</p>{/if}
  <p class="visually-hidden" role="status">{starMessage}</p>
  <WorkPanel queryKey={`${accessFilter}:${starRevision}`} id="access-title" title={view === 'home' ? 'Quick access' : 'Repositories'}
    fetchPage={(offset) => fetchWorkAccess(accessFilter, offset)} empty={accessEmpty}>
    {#snippet filters()}
      <WorkFilters label="Quick access filters" active={accessFilter} segmented
        filters={accessOptions.map(([key, label]) => ({ key, label, href: filterHref('access', key) }))} />
    {/snippet}
    {#snippet row(item)}
      <WorkRow kind={item.kind} href={item.href} title={item.title}
        context={item.kind === 'repository' ? undefined : item.repository}>
        {#snippet action()}
          {#if item.kind === 'repository' && item.repository_id}
            <button type="button" class="star" aria-pressed={item.starred} use:feedback={item.starred} class:starred={item.starred}
              aria-label={(item.starred ? 'Unstar ' : 'Star ') + item.title} title={item.starred ? 'Unstar repository' : 'Star repository'}
              disabled={starring !== null}
              onclick={() => void toggleStar(item.repository_id, item.title, !item.starred)}>
              <WorkIcon kind="star" />
            </button>
          {/if}
        {/snippet}
      </WorkRow>
    {/snippet}
    {#snippet footer()}<a href="/explore">Browse repositories <Icon name="arrow-right" /></a>{/snippet}
  </WorkPanel>
{/snippet}

  {#if todoError}<p class="star-error" role="alert">{todoError}</p>{/if}
  <p class="visually-hidden" role="status">{todoMessage}</p>

  {#if view === 'home'}
    <div class="welcome">
      <span class="avatar" aria-hidden="true">{avatar}</span>
      <div>
        <h1>{username}</h1>
        <p>Your personal workspace</p>
      </div>
      <a class="directory" href="/explore"><Icon name="folder" /> Repositories</a>
    </div>
    <div class="work-columns">
      <div class="column">
        {@render attentionPanel()}
        {@render activityPanel()}
      </div>
      <div class="column">
        {@render pullsPanel()}
        {@render accessPanel()}
      </div>
    </div>
  {:else}
    <div class="destination">
      <h1>{views[view]}</h1>
      {#if view === 'repositories' && instanceInfo.canCreateRepository}<a href="/repositories/new"><Icon name="plus" />New repository</a>
      {:else if view === 'pulls'}<a href="/dashboard/pulls/new"><Icon name="plus" />New pull request</a>{/if}
    </div>
    <div class="single" class:full-timeline={view === 'activity'}>
      {#if view === 'issues'}{@render issuesPanel()}
      {:else if view === 'pulls'}{@render pullsPanel()}
      {:else if view === 'activity'}{@render activityPanel()}
      {:else if view === 'todo'}{@render todoPanel()}
      {:else}{@render accessPanel()}{/if}
    </div>
  {/if}

<style>
  .directory { display: inline-flex; align-items: center; gap: 8px; margin-left: auto; font: 650 var(--type-meta) var(--font-ui); text-decoration: none; color: var(--color-signal-1); }
  .welcome { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); padding: var(--space-6) 0 var(--space-5); min-width: 0; }
  .avatar { display: grid; place-items: center; flex: none; width: 52px; height: 52px; border: var(--border-width) solid var(--color-line-2); border-radius: 50%; background: var(--color-signal-subtle); color: var(--color-signal-1); font: 650 var(--type-subheading) var(--font-ui); }
  h1 { margin: 0; overflow-wrap: anywhere; letter-spacing: -.045em; font: 750 var(--type-heading) var(--font-ui); }
  .welcome p { margin: 2px 0 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .work-columns { display: grid; grid-template-columns: minmax(0, 1.55fr) minmax(300px, 1fr); gap: var(--space-4); }
  .column { display: grid; align-content: start; gap: var(--space-4); min-width: 0; }
  .single { max-width: 1120px; }
  .single.full-timeline { max-width: none; }
  .destination { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); justify-content: space-between; margin: var(--space-5) 0 var(--space-4); }
  a { display: inline-flex; align-items: center; gap: var(--space-1); color: var(--color-signal-1); text-decoration: none; }
  .destination > a { padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-selected); font: 600 var(--type-meta) var(--font-ui); }
  a:hover { text-decoration: underline; text-underline-offset: 3px; }
  select { max-width: 100%; min-height: 32px; padding: 0 var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .refresh-activity { min-height: 32px; padding-inline: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); cursor: pointer; }
  .star, .row-action { display: grid; place-items: center; min-width: 30px; min-height: 30px; border: var(--border-width) solid transparent; border-radius: var(--radius-control); background: transparent; color: var(--color-ink-2); cursor: pointer; }
  .star:hover, .row-action:hover { border-color: var(--color-line-2); background: var(--color-surface-3); }
  .starred { color: var(--color-status-attention); background: var(--color-surface-selected); border-color: var(--color-line-1); }
  .star:disabled, .row-action:disabled { cursor: progress; }
  .star-error { margin: var(--space-2) 0; color: var(--color-status-error); font: var(--type-meta) var(--font-ui); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  @media (max-width: 1100px) { .work-columns { grid-template-columns: minmax(0, 1fr); } }
  @media (max-width: 480px) {
    .welcome { padding: var(--space-4) 0; }
    .avatar { width: 42px; height: 42px; }
  }
</style>
