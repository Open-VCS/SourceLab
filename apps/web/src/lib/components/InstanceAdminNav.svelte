<script lang="ts">
  import { afterNavigate, pushState } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { onMount } from 'svelte';
  import { currentInstanceSection, instanceSettingGroup, instanceSettingGroups } from '$lib/instance-setting-sections';

  import RailContext from './RailContext.svelte';
  import WorkIcon from '$lib/dashboard/WorkIcon.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { untrack } from 'svelte';
  import { keepInVerticalScrollView } from './keep-in-scroll-view';
  let { collapsed = $bindable(false) }: { collapsed?: boolean } = $props();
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
      label: "Appearance",
      links: [{ route: "/admin/appearance/themes", label: "Themes" }],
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
  let navRoot: HTMLElement;
  let mobileTrigger: HTMLButtonElement;

  function closeMobile(restoreFocus = false): void {
    if (!mobileOpen) return;
    mobileOpen = false;
    if (restoreFocus) mobileTrigger.focus({ preventScroll: true });
  }

  function closeOnOutsideInteraction(event: PointerEvent | FocusEvent): void {
    if (mobileOpen && event.target instanceof Node && !navRoot.contains(event.target)) closeMobile();
  }

  function onWindowKeydown(event: KeyboardEvent): void {
    if (!mobileOpen || event.key !== 'Escape' || event.defaultPrevented || !navRoot.contains(document.activeElement)) return;
    event.preventDefault();
    closeMobile(true);
  }

  afterNavigate(() => closeMobile());
  onMount(() => {
    if (typeof window.matchMedia !== 'function') return;
    const viewport = window.matchMedia('(max-width: 760px)');
    const onChange = () => closeMobile();
    viewport.addEventListener('change', onChange);
    return () => viewport.removeEventListener('change', onChange);
  });

  const currentSection = $derived(currentInstanceSection(page.state, page.url));
  const activeLink = $derived.by(() => {
    const candidates = groups.flatMap((group) => [...group.links]).filter((link) => link.route === page.route.id);
    const settingsGroup = instanceSettingGroup(currentSection);
    return page.route.id === '/admin/settings'
      ? candidates.find((link) => link.label === settingsGroup.label)
      : candidates[0];
  });

  let sectionsRoot = $state<HTMLDivElement>();

  $effect(() => {
    const group = groups.find(({ links }) => links.some((link) => link === activeLink));
    if (!group) return;
    // Reopen the destination's group on navigation, but respect manual
    // collapse while staying on the same page.
    untrack(() => {
      if (openGroups[group.label] === false) openGroups = { ...openGroups, [group.label]: true };
    });
  });

  $effect(() => {
    if (!sectionsRoot || collapsed || !activeLink) return;
    // Group toggles can move the selected row without resizing the rail.
    void openGroups;
    const current = sectionsRoot.querySelector<HTMLAnchorElement>('a[aria-current="page"]');
    return current ? keepInVerticalScrollView(sectionsRoot, current) : undefined;
  });

  function navigateSettings(event: MouseEvent, section: string | null): void {
    if (page.route.id !== '/admin/settings' || event.button !== 0 ||
      event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    // Shallow navigation hides the focused link without a page focus reset.
    closeMobile(true);
    if (section === currentSection) return;
    const url = new URL(window.location.href);
    if (section) url.searchParams.set('section', section);
    else url.searchParams.delete('section');
    // The category only changes presentation of the same loaded configuration.
    // Bypass the route loader, which can reload the page in the static image.
    pushState(url, { ...page.state, instanceSettingsSection: section });
  }

</script>

<svelte:window onpointerdown={closeOnOutsideInteraction} onfocusin={closeOnOutsideInteraction} onkeydown={onWindowKeydown} />

<nav bind:this={navRoot} aria-label="Instance management" class:collapsed>
  <div class="context">
    <RailContext caption="Admin area" title={instanceInfo.name} compact={collapsed}>
      {#snippet icon()}<WorkIcon kind="admin"/>{/snippet}
    </RailContext>
  </div>
  <button class="mobile-toggle rail-link" type="button" aria-expanded={mobileOpen} aria-controls="admin-sections" bind:this={mobileTrigger} onclick={() => { mobileOpen = !mobileOpen; }}>
    <span>Admin navigation</span>
    <span class="active-page">{activeLink?.label}</span>
    <span class="chevron" aria-hidden="true"></span>
  </button>
  <div id="admin-sections" bind:this={sectionsRoot} class:mobile-open={mobileOpen}>
    {#each groups as { label, links }, index (label)}
      {@const active = links.some(({ route }) => route === page.route.id)}
      {@const expanded = openGroups[label] ?? active}
      <button class="category rail-link" data-hint={collapsed ? label : undefined} type="button" aria-expanded={expanded} aria-controls={`admin-group-${index}`}
        onclick={() => { openGroups = { ...openGroups, [label]: collapsed || !expanded }; collapsed = false; }}>
        <WorkIcon kind={label} /><span class="label">{label}</span>
        <span class="chevron" aria-hidden="true"></span>
      </button>
      <ul id={`admin-group-${index}`} hidden={!expanded}>
        {#each links as link (link.label)}
          {@const href = 'section' in link && link.section ? `${resolve(link.route)}?section=${link.section}` : resolve(link.route)}
          <li><a class="rail-link" {href} aria-current={activeLink === link ? 'page' : undefined}
            onclick={(event) => {
              if ('section' in link) navigateSettings(event, link.section);
              else if (activeLink === link) closeMobile(true);
            }}>{link.label}</a></li>
        {/each}
      </ul>
    {/each}
  </div>
  <button type="button" class="rail-link rail-button" aria-label={collapsed ? 'Expand admin sidebar' : 'Collapse admin sidebar'} onclick={() => collapsed = !collapsed}>
    <WorkIcon kind={collapsed ? 'expand' : 'collapse'}/>{#if !collapsed}Collapse sidebar{/if}
  </button>
</nav>
<style>
  nav { position:sticky; top:0; display:flex; flex-direction:column; gap:var(--space-3); min-height:calc(100dvh - 76px); }
  ul { list-style:none; margin:0; padding:0 0 var(--space-2) var(--space-3); }
  .category { margin-bottom:var(--space-1); }
  .chevron { margin-left:auto; width:6px; height:6px; flex:none; border:solid currentColor; border-width:0 1px 1px 0; transform:rotate(-45deg); transition:transform var(--motion-normal) var(--ease-out); }
  button[aria-expanded='true'] .chevron { transform:rotate(45deg); }
  .mobile-toggle { display:none; }
  @media(min-width:761px) {
    nav:not(.collapsed) #admin-sections { max-height:calc(100dvh - 230px); overflow:auto; scrollbar-width:thin; }
    .collapsed ul,.collapsed .chevron { display:none; }
    .collapsed .label { position:absolute; clip-path:inset(50%); }
    .collapsed button { justify-content:center; min-height:44px; }
  }
  @media(max-width:760px) {
    nav { position:static; min-height:0; gap:0; }
    .mobile-toggle { display:flex; }
    .active-page { margin-left:auto; }
    .context,.rail-button,#admin-sections:not(.mobile-open) { display:none; }
  }
</style>
