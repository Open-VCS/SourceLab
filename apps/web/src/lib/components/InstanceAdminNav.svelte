<script lang="ts">
  import { afterNavigate, pushState } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { currentInstanceSection, instanceSettingGroup, instanceSettingGroups } from '$lib/instance-setting-sections';

  const groups = [
    {
      label: 'Instance overview',
      links: [
        { route: '/admin', label: 'Dashboard' },
        { route: '/admin/repositories', label: 'Repositories' },
        { route: '/admin/users', label: 'Users' },
        { route: '/admin/teams', label: 'Teams' },
        { route: '/admin/access-groups', label: 'Access groups' },
      ],
    },
    {
      label: 'CI/CD',
      links: [
        { route: '/admin/runners', label: 'Instance runners' },
        { route: '/admin/service-accounts', label: 'Service accounts' },
        { route: '/admin/background-jobs', label: 'Jobs' },
      ],
    },
    {
      label: 'Monitoring',
      links: [
        { route: '/admin/stats', label: 'Stats and usage' },
        { route: '/admin/repository-reports', label: 'Abuse reports' },
      ],
    },
    {
      label: 'Settings',
      links: [
        ...instanceSettingGroups.map((group) => ({
          route: '/admin/settings' as const,
          section: group.id === 'general' ? null : group.sections[0],
          label: group.label,
        })),
        { route: '/admin/plugins', label: 'Preview plugins' },
        { route: '/admin/system-hooks', label: 'System hooks' },
      ],
    },
  ] as const;
  let openGroups = $state<Record<string, boolean>>({});
  let mobileOpen = $state(false);
  afterNavigate(() => { mobileOpen = false; });

  const currentSection = $derived(currentInstanceSection(page.state, page.url));
  const activeLink = $derived.by(() => {
    const candidates = groups.flatMap((group) => [...group.links]).filter((link) => link.route === page.route.id);
    const settingsGroup = instanceSettingGroup(currentSection);
    return page.route.id === '/admin/settings'
      ? candidates.find((link) => link.label === settingsGroup.label)
      : candidates[0];
  });

  function navigateSettings(event: MouseEvent, section: string | null): void {
    if (page.route.id !== '/admin/settings' || event.button !== 0 ||
      event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    mobileOpen = false;
    if (section === currentSection) return;
    const url = new URL(window.location.href);
    if (section) url.searchParams.set('section', section);
    else url.searchParams.delete('section');
    // The category only changes presentation of the same loaded configuration.
    // Bypass the route loader, which can reload the page in the static image.
    pushState(url, { ...page.state, instanceSettingsSection: section });
  }

</script>

<nav aria-label="Instance management">
  <p class="nav-title">Admin area</p>
  <button class="mobile-toggle" type="button" aria-expanded={mobileOpen} aria-controls="admin-sections" onclick={() => { mobileOpen = !mobileOpen; }}>
    <span>Admin navigation</span>
    <span class="active-page">{activeLink?.label}</span>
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
        {#each links as link (link.label)}
          {@const href = 'section' in link && link.section ? `${resolve(link.route)}?section=${link.section}` : resolve(link.route)}
          <li><a {href} aria-current={activeLink === link ? 'page' : undefined}
            onclick={(event) => {
              if ('section' in link) navigateSettings(event, link.section);
              else if (activeLink === link) mobileOpen = false;
            }}>{link.label}</a></li>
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
