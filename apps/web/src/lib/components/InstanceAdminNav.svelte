<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';

  const links = [
    { route: '/admin/settings', label: 'Server settings' },
    { route: '/admin/users', label: 'Users' },
    { route: '/admin/teams', label: 'Teams' },
    { route: '/admin/repositories', label: 'Repositories' },
    { route: '/admin/runners', label: 'Instance runners' },
  ] as const;
</script>

<nav aria-label="Instance management">
  {#each links as { route, label } (route)}
    <a href={resolve(route)} aria-current={page.route.id === route ? 'page' : undefined}>{label}</a>
  {/each}
</nav>

<style>
  nav { display: flex; flex-wrap: wrap; gap: var(--space-1) var(--space-2); padding-block-end: var(--space-2); border-block-end: 1px solid var(--color-line-1); }
  a { display: inline-flex; align-items: center; min-height: 44px; padding: 0 var(--space-3); border-radius: var(--radius-control); color: var(--color-ink-2); text-decoration: none; font: 600 var(--type-body) var(--font-ui); }
  a:hover { color: var(--color-ink-1); background: var(--color-surface-3); }
  a[aria-current='page'] { color: var(--color-signal-1); background: var(--color-surface-selected); }
</style>
