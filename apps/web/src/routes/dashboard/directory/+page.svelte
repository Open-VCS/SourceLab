<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { fetchWorkDirectory, type WorkDirectory, type WorkDirectoryEntry } from '$lib/api/work';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import DashboardSubpage from '$lib/dashboard/DashboardSubpage.svelte';
  import MilestoneDirectory from '$lib/dashboard/MilestoneDirectory.svelte';
  import { teamHref } from '$lib/team-links';
  import TeamCreate from '$lib/dashboard/TeamCreate.svelte';
  import TeamDetail from '$lib/dashboard/TeamDetail.svelte';

  initialiseAuth();
  const view = $derived.by((): WorkDirectory => {
    const selected = page.url.searchParams.get('view');
    if (selected === 'team' || selected === 'milestones') return selected;
    return 'teams';
  });
  const teamId = $derived(page.url.searchParams.get('id') ?? '');
  const requestAccessGroup = $derived(view === 'team' && page.url.searchParams.get('access-group') === 'new');
  function finishAccessGroupRequest() {
    if (!requestAccessGroup) return;
    const target = new URL(page.url.href);
    target.searchParams.delete('access-group');
    void goto(target, { replaceState: true, reset: false });
  }
  const title = $derived(view === 'milestones' ? 'Milestones' : view === 'team' ? 'Team repositories' : 'Teams');
  const intro = 'Find teams you belong to, browse their repositories and manage membership.';
  let items = $state<WorkDirectoryEntry[]>([]);
  let next = $state<number | null>(null);
  let pending = $state(true);
  let error = $state('');
  let generation = 0;

  async function load(currentView: WorkDirectory, id: string, offset = 0) {
    const request = ++generation;
    pending = true;
    error = '';
    if (offset === 0) {
      items = [];
      next = null;
    }
    try {
      const result = await fetchWorkDirectory(currentView, id, offset);
      if (request !== generation) return;
      items = offset === 0 ? result.items : [...items, ...result.items];
      next = result.next_offset;
    } catch (cause: unknown) {
      if (request === generation) error = cause instanceof Error ? cause.message : 'Unable to load this directory.';
    } finally {
      if (request === generation) pending = false;
    }
  }

  $effect(() => {
    if (authState.status === 'anonymous') void goto(resolve('/sign-in'), { replaceState: true });
    else if (authState.isAuthenticated && view !== 'milestones') void load(view, teamId);
    return () => { generation++; };
  });
</script>

<svelte:head><title>{title} · SourceLab</title></svelte:head>

{#snippet entries()}
    {#if pending && items.length === 0}
      <p role="status">Loading {title.toLowerCase()}…</p>
    {:else if !pending && items.length === 0 && !error}
      <p>{view === 'team' ? 'No repositories to show in this team.' : 'You are not a member of any teams yet.'}</p>
    {/if}
    {#if items.length}
      <ul class="entries">
        {#each items as item (item.id)}
          <li>
            <div>
              <a href={view === 'teams' ? teamHref(item.context, item.id) : item.href}>{item.title}</a>
              <span>{item.context}{item.description ? ` · ${item.description}` : ''}</span>
            </div>
            <span class="state">{item.state}</span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if error}
      <p role="alert">{error}</p>
      <button type="button" onclick={() => { void load(view, teamId, next ?? 0); }}>Try again</button>
    {:else if next !== null}
      <button type="button" disabled={pending} onclick={() => { void load(view, teamId, next ?? 0); }}>{pending ? 'Loading…' : 'Load more'}</button>
    {/if}
{/snippet}

{#if view === 'milestones'}
  <MilestoneDirectory />
{:else if view === 'team'}
  {#if authState.isAuthenticated}
    {#key teamId}
      <TeamDetail id={teamId} createAccessGroup={requestAccessGroup} onAccessGroupRequestHandled={finishAccessGroupRequest}>
        <p>Browse this team’s repositories by project.</p>
        <p><a class="invitations" href={`${resolve('/dashboard/invitations')}?team=${encodeURIComponent(teamId)}`}>Team invitations</a></p>
        {@render entries()}
      </TeamDetail>
    {/key}
  {/if}
{:else}
  <DashboardSubpage {title} {intro}>
    {#if authState.isAuthenticated}
      {#if instanceInfo.canCreateTeam}<TeamCreate />{/if}
      <p><a class="invitations" href={resolve('/dashboard/invitations')}>Team invitations</a></p>
    {/if}
    {@render entries()}
  </DashboardSubpage>
{/if}

<style>
  .invitations { color: var(--color-signal-1); }
  .entries { list-style: none; margin: 0; padding: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  li { display: flex; gap: var(--space-3); justify-content: space-between; align-items: center; padding: var(--space-3); overflow-wrap: anywhere; }
  li + li { border-top: var(--border-width) solid var(--color-line-1); }
  li a { color: var(--color-signal-1); font: 600 var(--type-body) var(--font-ui); }
  li span { display: block; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .state { border: var(--border-width) solid var(--color-line-1); padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); }
  button { margin-block-start: var(--space-3); padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; }
</style>
