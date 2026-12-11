<script lang="ts">
  import { afterNavigate } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';

  const groups = [
    {
      label: 'Instance overview',
      links: [
        { route: '/admin', label: 'Dashboard' },
        { route: '/admin/repositories', label: 'Repositories' },
        { route: '/admin/users', label: 'Users' },
        { route: '/admin/teams', label: 'Teams' },
      ],
    },
    {
      label: 'CI/CD',
      links: [
        { route: '/admin/runners', label: 'Instance runners' },
        { route: '/admin/background-jobs', label: 'Jobs' },
      ],
    },
    {
      label: 'Monitoring',
      links: [
        { route: '/admin/stats', label: 'Stats and usage' },
        { route: '/admin/repository-reports', label: 'Repository reports' },
      ],
    },
    {
      label: 'Settings',
      links: [
        { route: '/admin/settings', label: 'Server settings' },
        { route: '/admin/plugins', label: 'Preview plugins' },
      ],
    },
  ] as const;
  let openGroups = $state<Record<string, boolean>>({});
  let mobileOpen = $state(false);
  afterNavigate(() => { mobileOpen = false; });

  const activePage = $derived(groups.flatMap((group) => [...group.links])
    .find((link) => link.route === page.route.id)?.label);
</script>

<nav aria-label="Instance management">
  <p class="nav-title">Admin area</p>
  <button class="mobile-toggle" type="button" aria-expanded={mobileOpen} aria-controls="admin-sections" onclick={() => { mobileOpen = !mobileOpen; }}>
    <span>Admin navigation</span>
    <span class="active-page">{activePage}</span>
    <span class="chevron" aria-hidden="true"></span>
  </button>
  <div id="admin-sections" class:mobile-open={mobileOpen}>
    {#each groups as { label, links }, index (label)}
      {@const active = links.some(({ route }) => route === page.route.id)}
      {@const expanded = openGroups[label] ?? active}
      <button class="category" type="button" aria-expanded={expanded} aria-controls={`admin-group-${index}`}
        onclick={() => { openGroups = { ...openGroups, [label]: !expanded }; }}>
        {label}
        <span class="chevron" aria-hidden="true"></span>
      </button>
      <ul id={`admin-group-${index}`} hidden={!expanded}>
        {#each links as { route, label: linkLabel } (route)}
          <li><a href={resolve(route)} aria-current={page.route.id === route ? 'page' : undefined}
            onclick={() => { if (page.route.id === route) mobileOpen = false; }}>{linkLabel}</a></li>
        {/each}
      </ul>
    {/each}
  </div>
</nav>

<style>
  nav { padding: var(--space-2); display: grid; gap: var(--space-2); min-width: 0; }
  .nav-title { margin: 0; padding: var(--space-3); color: var(--color-ink-1); font-weight: 700; }
  button, a {
    display: flex; align-items: center; width: 100%; min-height: 40px; text-align: start;
    border: 0; border-radius: var(--radius-control); padding: var(--space-2) var(--space-3);
    color: var(--color-ink-2); background: transparent; text-decoration: none; font: 600 var(--type-body) var(--font-ui);
  }
  button { justify-content: space-between; gap: var(--space-3); }
  button:hover, a:hover { background: var(--color-surface-3); color: var(--color-ink-1); }
  .chevron {
    width: .45rem; height: .45rem; margin-inline-end: .15rem; flex: none;
    border: solid currentColor; border-width: 0 1px 1px 0; transform: rotate(-45deg);
  }
  button[aria-expanded='true'] .chevron { transform: rotate(45deg); }
  ul { list-style: none; margin: 0; padding: 0 0 0 var(--space-3); }
  a[aria-current='page'] { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .mobile-toggle { display: none; }
  @media (max-width: 760px) {
    .mobile-toggle { display: flex; min-height: 44px; }
    .active-page { margin-inline-start: auto; color: var(--color-ink-2); font-weight: 400; }
    .nav-title, #admin-sections:not(.mobile-open) { display: none; }
    .category, a { min-height: 44px; }
  }
</style>
