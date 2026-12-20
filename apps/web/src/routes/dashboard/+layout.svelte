<script lang="ts">
  import { type Snippet, setContext } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { fetchWorkItems, fetchWorkTodos } from '$lib/api/work';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import WorkSidebar from '$lib/dashboard/WorkSidebar.svelte';

  let { children }: { children: Snippet } = $props();
  initialiseAuth();

  const paths = ['issues', 'pulls', 'activity', 'repositories', 'todo'];
  const destination = $derived.by(() => {
    const path = page.url.pathname.replace(/\/$/, '');
    const view = page.url.searchParams.get('view');
    if (path.endsWith('/dashboard/notifications')) return 'notifications';
    if (path.endsWith('/dashboard/directory')) return view === 'milestones' ? 'milestones' : 'teams';
    if (path.includes('/dashboard/pulls/')) return 'pulls';
    return view && paths.includes(view) ? view : 'home';
  });
  const labels: Record<string, string> = {
    home: 'Home', issues: 'Issues', pulls: 'Pull requests', activity: 'Activity',
    repositories: 'Repositories', milestones: 'Milestones', teams: 'Teams', notifications: 'Notifications', todo: 'To-do list',
  };

  let collapsed = $state(false);
  const collapseKey = $derived(`sourcelab:work-sidebar:${authState.user?.id ?? ''}`);
  let counts = $state<Record<string, number>>({});
  let todoCount = $state<number | undefined>();
  setContext('work-counts', {
    setTodo(value: number) { todoCount = value; },
    get todo() { return todoCount; },
    set(value: Record<string, number>) { counts = value; },
    get value() { return counts; },
  });

  $effect(() => {
    if (authState.status === 'anonymous') void goto('/sign-in', { replaceState: true });
    if (!authState.user?.id) return;
    try {
      collapsed = localStorage.getItem(collapseKey) === 'collapsed';
    } catch {
      collapsed = false;
    }
  });

  $effect(() => {
    const user = authState.user?.id;
    const current = destination;
    if (!user || ['home', 'issues'].includes(current) || (current === 'pulls' && !page.url.pathname.includes('/dashboard/pulls/'))) return;
    let stale = false;
    void fetchWorkItems('attention').then((result) => {
      if (!stale) counts = result.counts;
    }).catch(() => {
      // A hidden count is preferable to showing an inaccurate badge.
    });
    return () => { stale = true; };
  });


  $effect(() => {
    if (!authState.user?.id) return;
    let stale = false;
    void fetchWorkTodos().then((result) => {
      if (!stale) todoCount = result.total;
    }).catch(() => {
      // Do not count unavailable items as zero.
    });
    return () => { stale = true; };
  });

  function toggleSidebar(): void {
    collapsed = !collapsed;
    try {
      localStorage.setItem(collapseKey, collapsed ? 'collapsed' : 'expanded');
    } catch {
      // Restricted storage does not prevent collapse during this visit.
    }
  }
</script>

{#if authState.status === 'loading'}
  <p class="auth-loading" role="status">Loading your workspace…</p>
{:else if authState.isAuthenticated}
  <div class="work-shell studio" class:collapsed>
    <WorkSidebar view={destination} {collapsed} toggle={toggleSidebar} counts={{
      issues: counts.assigned_issues ?? 0,
      pulls: counts.review_requested ?? 0,
      todo: todoCount ?? 0,
    }} />
    <div class="work-content studio-content">
      <p class="breadcrumb studio-path">Your work <span aria-hidden="true">/</span> <strong>{labels[destination]}</strong></p>
      {@render children()}
    </div>
  </div>
{/if}

<style>
  .breadcrumb strong { color: var(--color-ink-2); font-weight: 650; }
  .auth-loading { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
</style>
