<script lang="ts">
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
    ['issues', 'Issues'],
    ['pulls', 'Pull requests'],
    ['todo', 'To-do list'],
    ['organisations', 'Organisations'],
    ['milestones', 'Milestones'],
    ['activity', 'Activity'],
    ['notifications', 'Notifications'],
  ] as const;

  let mobileOpen = $state(false);
</script>

<aside class="work-sidebar" class:collapsed>
  <div class="side-top">
    <p>Your work</p>
    <button class="mobile-toggle" type="button" aria-controls="work-navigation" aria-expanded={mobileOpen} onclick={() => mobileOpen = !mobileOpen}>
      Your work <Icon name="chevron-down" />
    </button>
  </div>

  <nav aria-label="Your work" id="work-navigation" class:mobile-open={mobileOpen}>
    {#each items as [id, label] (id)}
      <a href={id === 'home' ? '/dashboard' : id === 'notifications' ? '/dashboard/notifications' : `/dashboard${id === 'organisations' || id === 'milestones' ? '/directory' : ''}?view=${id}`} aria-current={view === id ? 'page' : undefined} onclick={() => mobileOpen = false}>
        <WorkIcon kind={id} />
        <span>{label}</span>
        {#if (counts[id] ?? 0) > 0}<small>{counts[id]}</small>{/if}
      </a>
    {/each}
  </nav>

  <button class="collapse-toggle" type="button" onclick={toggle} aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'} aria-pressed={collapsed}>
    <WorkIcon kind={collapsed ? 'expand' : 'collapse'} />
    <span>{collapsed ? 'Expand' : 'Collapse sidebar'}</span>
  </button>
</aside>

<style>
  .work-sidebar { min-width: 0; display: flex; flex-direction: column; gap: var(--space-3); align-self: start; position: sticky; top: var(--space-4); padding: var(--space-3) 0; }
  p { margin: 0; padding: 0 var(--space-2); font: 650 var(--type-body) var(--font-ui); }
  nav { display: grid; gap: 2px; }
  a, button { display: flex; align-items: center; gap: var(--space-2); min-width: 0; min-height: 34px; padding: var(--space-2); border: 1px solid transparent; border-radius: var(--radius-control); background: transparent; color: var(--color-ink-2); font: 500 var(--type-meta) var(--font-ui); text-decoration: none; text-align: left; cursor: pointer; }
  a:hover, button:hover { background: var(--color-surface-3); color: var(--color-ink-1); }
  a[aria-current] { border-color: var(--color-line-1); background: var(--color-surface-selected); color: var(--color-signal-1); font-weight: 650; }
  small { margin-left: auto; min-width: 1.4em; border-radius: var(--radius-pill); background: var(--color-surface-3); color: var(--color-ink-2); font: 650 var(--type-caption) var(--font-ui); text-align: center; }
  .collapse-toggle { margin-top: var(--space-2); }
  .mobile-toggle { display: none; }

  @media (min-width: 761px) {
    .collapsed .side-top { display: none; }
    .collapsed a, .collapsed .collapse-toggle { justify-content: center; padding: var(--space-2) 0; position: relative; }
    .collapsed a span, .collapsed .collapse-toggle span { position: absolute; z-index: 3; width: 1px; height: 1px; overflow: hidden; white-space: nowrap; clip-path: inset(50%); }
    .collapsed a:is(:hover, :focus-visible) span, .collapsed button:is(:hover, :focus-visible) span { left: calc(100% + 7px); width: auto; height: auto; clip-path: none; padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-3); color: var(--color-ink-1); }
    .collapsed small { position: absolute; right: 1px; top: 1px; font-size: 9px; }
  }

  @media (max-width: 760px) {
    .work-sidebar { position: static; gap: var(--space-1); padding: 0; }
    .side-top p, .collapse-toggle, nav:not(.mobile-open) { display: none; }
    .mobile-toggle { display: flex; min-height: 38px; }
    nav { grid-template-columns: repeat(auto-fit, minmax(114px, 1fr)); padding: 0 0 var(--space-2); }
  }
</style>
