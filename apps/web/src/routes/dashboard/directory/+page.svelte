<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { fetchWorkDirectory, type WorkDirectory, type WorkDirectoryEntry } from '$lib/api/work';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import DashboardSubpage from '$lib/dashboard/DashboardSubpage.svelte';
  import MilestoneDirectory from '$lib/dashboard/MilestoneDirectory.svelte';

  initialiseAuth();
  const view = $derived.by((): WorkDirectory => {
    const selected = page.url.searchParams.get('view');
    if (selected === 'organisation' || selected === 'milestones') return selected;
    return 'organisations';
  });
  const orgID = $derived(page.url.searchParams.get('id') ?? '');
  const title = $derived(view === 'milestones' ? 'Milestones' : view === 'organisation' ? 'Organisation repositories' : 'Organisations');
  const intro = $derived(view === 'organisation' ? 'Browse repositories in this organisation, grouped by project.' : 'Find organisations you belong to and browse their repositories.');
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
    else if (authState.isAuthenticated && view !== 'milestones') void load(view, orgID);
    return () => { generation++; };
  });
</script>

<svelte:head><title>{title} · SourceLab</title></svelte:head>

{#if view === 'milestones'}
  <MilestoneDirectory />
{:else}
  <DashboardSubpage {title} {intro}>
    {#if view === 'organisation'}
      <p><a href={resolve('/dashboard/directory')}>All organisations</a></p>
    {/if}
    {#if pending && items.length === 0}
      <p role="status">Loading {title.toLowerCase()}…</p>
    {:else if !pending && items.length === 0 && !error}
      <p>{view === 'organisation' ? 'No repositories to show in this organisation.' : 'You are not a member of any organisations yet.'}</p>
    {/if}
    {#if items.length}
      <ul class="entries">
        {#each items as item (item.id)}
          <li>
            <div>
              <a href={item.href}>{item.title}</a>
              <span>{item.context}{item.description ? ` · ${item.description}` : ''}</span>
            </div>
            <span class="state">{item.state}</span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if error}
      <p role="alert">{error}</p>
      <button type="button" onclick={() => { void load(view, orgID, next ?? 0); }}>Try again</button>
    {:else if next !== null}
      <button type="button" disabled={pending} onclick={() => { void load(view, orgID, next ?? 0); }}>{pending ? 'Loading…' : 'Load more'}</button>
    {/if}
  </DashboardSubpage>
{/if}

<style>
  .entries { list-style: none; margin: 0; padding: 0; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  li { display: flex; gap: var(--space-3); justify-content: space-between; align-items: center; padding: var(--space-3); overflow-wrap: anywhere; }
  li + li { border-top: 1px solid var(--color-line-1); }
  li a, p a { color: var(--color-signal-1); font: 600 var(--type-body) var(--font-ui); }
  li span { display: block; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .state { border: 1px solid var(--color-line-1); padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); }
  button { margin-block-start: var(--space-3); padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; }
</style>
