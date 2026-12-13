<script lang="ts">
  import { feedback } from '$lib/feedback';
  import RailContext from '$lib/components/RailContext.svelte';
  import { authState } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import WorkIcon from './WorkIcon.svelte';

  let { view, collapsed, toggle, counts }: {
    view: string;
    collapsed: boolean;
    toggle: () => void;
    counts: Record<string, number>;
  } = $props();

  const items = [
    ['home', 'Home'],
    ['repositories', 'Repositories'],
    ['activity', 'Activity'],
    ['issues', 'Issues'],
    ['pulls', 'Pull requests'],
    ['todo', 'To-do list'],
    ['notifications', 'Notifications'],
    ['teams', 'Teams'],
    ['milestones', 'Milestones'],

  ] as const;

  let mobileOpen = $state(false);
</script>

<aside class="work-sidebar" class:collapsed>
  <div class="side-top">
    <div class="personal">
      <RailContext caption="Your work" title={authState.user?.username ?? 'Workspace'} compact={collapsed}>
        {#snippet icon()}<WorkIcon kind="home"/>{/snippet}
      </RailContext>
    </div>
    <button class="mobile-toggle" type="button" aria-controls="work-navigation" aria-expanded={mobileOpen} onclick={() => mobileOpen = !mobileOpen}>
      Your work <Icon name="chevron-down" />
    </button>
  </div>

  <nav aria-label="Your work" id="work-navigation" class:mobile-open={mobileOpen}>
    {#each items as [id, label] (id)}
      {#if id === 'home' || id === 'issues' || id === 'teams'}
        <div class="rail-section" aria-hidden="true">{id === 'home' ? 'Workspace' : id === 'issues' ? 'My queue' : 'Planning'}</div>
      {/if}
      <a class="rail-link" data-hint={collapsed ? label : undefined} href={id === 'home' ? '/dashboard' : id === 'notifications' ? '/dashboard/notifications' : `/dashboard${id === 'teams' || id === 'milestones' ? '/directory' : ''}?view=${id}`} aria-current={view === id ? 'page' : undefined} onclick={() => mobileOpen = false}>
        <WorkIcon kind={id} />
        <span>{label}</span>
        {#if (counts[id] ?? 0) > 0}<small class="rail-badge" use:feedback={counts[id]}>{counts[id]}</small>{/if}
      </a>
    {/each}
  </nav>

  <button class="rail-link rail-button collapse-toggle" type="button" onclick={toggle} aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'} aria-pressed={collapsed}>
    <WorkIcon kind={collapsed ? 'expand' : 'collapse'} />
    <span>{collapsed ? 'Expand' : 'Collapse sidebar'}</span>
  </button>
</aside>

<style>
  .work-sidebar { display: flex; flex-direction: column; min-height: calc(100dvh - 64px); gap: var(--space-3); }
  nav { display: grid; grid-template-columns:minmax(0,1fr); gap: 3px; }
  .mobile-toggle { display: none; }
  @media (min-width:761px) {
    .rail-link span { white-space:nowrap; overflow:hidden; animation:reveal var(--motion-normal) var(--ease-out); }
    .collapsed .rail-link { justify-content:center; padding-inline:0; min-height:44px; }
    .collapsed .rail-link span { position:absolute; width:1px; height:1px; clip-path:inset(50%); }
    .collapsed .rail-section { margin:0; font-size:0; height:18px; gap:0; }
    .collapsed small { position:absolute; top:0; right:0; min-width:15px; padding:1px; font-size:10px; }
  }
  @media (max-width:760px) {
    .work-sidebar { min-height:0; gap:0; }
    .personal,.collapse-toggle,nav:not(.mobile-open),.rail-section { display:none; }
    .mobile-toggle { display:flex; align-items:center; justify-content:space-between; width:100%; min-height:40px; padding-inline:var(--space-3); background:transparent; border:none; font:700 var(--type-body) var(--font-ui); color:var(--color-ink-1); }
    nav { grid-template-columns:repeat(auto-fit,minmax(138px,1fr)); padding:var(--space-2) 0; }
    a { gap:6px; padding:6px; }
  }
</style>
