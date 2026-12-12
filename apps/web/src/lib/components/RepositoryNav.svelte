<script lang="ts">
  import { onMount, tick, type Snippet } from 'svelte';
  import RepositoryAvatar from '$lib/components/RepositoryAvatar.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import type { IconName } from '$lib/components/icon';
  import { repositorySections, repositorySectionLabels, repositorySettingsPages, type RepositorySection, type RepositorySettingsSlug } from '$lib/repositories/navigation';

  let { owner, repo, active, settingsPage, issuesEnabled, canAdmin, pullsEnabled = false, openIssuesCount, openPullsCount, repositoryId, iconVersion, wikiAvailable = false, collapsed = false, onCollapsedChange }: {
    owner: string;
    repo: string;
    active: RepositorySection;
    settingsPage?: RepositorySettingsSlug;
    issuesEnabled: boolean;
    canAdmin: boolean;
    pullsEnabled?: boolean;
    openIssuesCount?: number;
    openPullsCount?: number;
    repositoryId?: string;
    iconVersion?: string;
    wikiAvailable?: boolean;
    collapsed?: boolean;
    onCollapsedChange?: (value: boolean) => void;
  } = $props();

  const navId = $props.id();
  const repositoryHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`);
  const tabs = $derived(repositorySections.filter((section) =>
    ((section !== 'issues' && section !== 'milestones') || issuesEnabled) && (section !== 'pulls' || pullsEnabled) &&
    ((section !== 'settings' && section !== 'usage') || canAdmin)));

  let expandedOverride = $state<boolean | undefined>();
  let planExpanded = $state(true);
  let codeExpanded = $state(true);
  const settingsExpanded = $derived(expandedOverride ?? (active === 'settings'));
  $effect(() => {
    // Follow an explicitly selected Settings route, including deep links.
    if (active === 'settings') {
      void settingsPage;
      expandedOverride = undefined;
    }
  });
  const planTabs = $derived(tabs.filter((section) => section === 'issues' || section === 'milestones'));
  const codeTabs = $derived(tabs.filter((section) =>
    section === 'code' || section === 'pulls' || section === 'branches' || section === 'commits' || section === 'compare'));


  let mobile = $state(false);
  let mobileOpen = $state(false);
  let mobileTrigger = $state<HTMLButtonElement>();
  const compact = $derived(collapsed && !mobile);
  const currentSection = $derived(active === 'settings'
    ? `Settings / ${repositorySettingsPages.find((item) => item.slug === (settingsPage ?? ''))?.label ?? 'General'}`
    : repositorySectionLabels[active]);

  onMount(() => {
    if (typeof window.matchMedia !== 'function') return;
    const viewport = window.matchMedia('(max-width: 840px)');
    const sync = (): void => {
      mobile = viewport.matches;
      mobileOpen = false;
    };
    sync();
    viewport.addEventListener('change', sync);
    return () => viewport.removeEventListener('change', sync);
  });

  let openCompactGroup = $state<string>();
  let compactTrigger: HTMLButtonElement | undefined;
  let navRoot: HTMLDivElement;

  function closeCompact(restoreFocus = false): void {
    openCompactGroup = undefined;
    if (restoreFocus) compactTrigger?.focus({ preventScroll: true });
    compactTrigger = undefined;
  }

  async function toggleGroup(
    event: MouseEvent & { currentTarget: HTMLButtonElement },
    id: string,
    expanded: boolean,
    set: (value: boolean) => void,
  ): Promise<void> {
    if (!compact) {
      set(!expanded);
      return;
    }
    if (openCompactGroup === id) {
      closeCompact(true);
      return;
    }
    compactTrigger = event.currentTarget;
    openCompactGroup = id;
    await tick();
    if (openCompactGroup !== id) return;
    const panel = document.getElementById(id);
    panel?.querySelector<HTMLAnchorElement>('a')?.focus({ preventScroll: true });
  }

  $effect(() => {
    // Route changes, including browser back/forward, must never leave a
    // submenu from the previous repository view floating over the current one.
    void owner;
    void repo;
    void active;
    void settingsPage;
    void compact;
    closeCompact();
    mobileOpen = false;
  });

  function selectDestination(): void {
    if (compact) closeCompact(true);
    mobileOpen = false;
  }

  function closeOnOutsideInteraction(event: PointerEvent | FocusEvent): void {
    if (!(event.target instanceof Element)) return;
    if (mobileOpen && event.type === 'pointerdown' && !navRoot?.contains(event.target)) {
      mobileOpen = false;
    }
    if (!openCompactGroup) return;
    const group = event.target.closest('[data-repo-group]');
    if (!group || !navRoot?.contains(group) || group.getAttribute('data-repo-group') !== openCompactGroup) {
      closeCompact();
    }
  }

  function onWindowKeydown(event: KeyboardEvent): void {
    if (event.key !== 'Escape' || event.defaultPrevented) return;
    if (openCompactGroup) {
      event.preventDefault();
      closeCompact(true);
    } else if (mobileOpen && navRoot?.contains(document.activeElement)) {
      event.preventDefault();
      mobileOpen = false;
      mobileTrigger?.focus({ preventScroll: true });
    }
  }

  function href(section: RepositorySection) {
    if (section === 'code') return repositoryHref;
    if (section === 'pulls') return `${repositoryHref}?view=pulls`;
    return `${repositoryHref}/${section}`;
  }
</script>

<svelte:window onpointerdown={closeOnOutsideInteraction} onfocusin={closeOnOutsideInteraction} onkeydown={onWindowKeydown} />

{#snippet repoLink(section: RepositorySection)}
  {@const count = section === 'issues' ? openIssuesCount : section === 'pulls' ? openPullsCount : undefined}
  {@const counted = count !== undefined && count > 0}
  {@const countId = `${navId}-${section}-count`}
  <a class="repo-tab" class:repo-tab--active={active === section} aria-current={active === section ? 'page' : undefined}
    aria-describedby={counted ? countId : undefined} href={href(section)} onclick={selectDestination}>
    <span>{repositorySectionLabels[section]}</span>
    {#if counted}
      <span class="tab-count" aria-hidden="true">{count}</span>
      <span id={countId} class="visually-hidden" aria-hidden="true">{count} open {section === 'issues' ? (count === 1 ? 'issue' : 'issues') : (count === 1 ? 'pull request' : 'pull requests')}</span>
    {/if}
  </a>
{/snippet}

{#snippet group(id: string, label: string, icon: IconName, expanded: boolean, selected: boolean, count: number | undefined, countLabel: string, set: (value: boolean) => void, children: Snippet)}
  {@const counted = compact && count !== undefined && count > 0}
  {@const isOpen = compact ? openCompactGroup === id : expanded}
  <div class="nav-group" data-repo-group={id}>
    <button class="repo-tab group-toggle" class:repo-tab--active={compact && selected}
      id={`${id}-button`} type="button" aria-expanded={isOpen} aria-controls={id} aria-label={label === 'Code' ? 'Code navigation' : undefined}
      aria-describedby={counted ? `${id}-badge` : undefined} title={compact ? label : undefined}
      onclick={(event) => void toggleGroup(event, id, expanded, set)}>
      <Icon name={icon} />
      <span class="rail-label">{label}</span>
      <span class="group-chevron" aria-hidden="true"><Icon name="chevron-down" /></span>
      {#if counted}
        <span class="rail-count" aria-hidden="true">{count > 99 ? '99+' : count}</span>
        <span id={`${id}-badge`} class="visually-hidden" aria-hidden="true">{count} open {count === 1 ? countLabel : `${countLabel}s`}</span>
      {/if}
    </button>
    <ul class="group-pages" class:overlay-glass={compact} {id} hidden={!isOpen} aria-labelledby={compact ? `${id}-button` : undefined}>
      {@render children()}
    </ul>
  </div>
{/snippet}

<div class="repository-nav" class:collapsed={compact} class:mobile-expanded={mobileOpen} bind:this={navRoot}>
  <span class="repo-sidebar-label">Project</span>
  <a class="repo-sidebar-project" href={repositoryHref} title={compact ? repo : undefined}>
    <span class="repo-sidebar-project-icon" aria-hidden="true"><RepositoryAvatar slug={repo} {repositoryId} version={iconVersion} /></span><span class="rail-label">{repo}</span>
  </a>
  <button class="mobile-navigation-toggle" type="button" aria-controls={navId} aria-expanded={mobileOpen}
    aria-label={`Repository menu, current section: ${currentSection}`} bind:this={mobileTrigger}
    onclick={() => { mobileOpen = !mobileOpen; }}>
    <Icon name={mobileOpen ? 'panel-left-close' : 'panel-left-open'} />
    <span class="mobile-navigation-copy"><span>Repository menu</span><strong>{currentSection}</strong></span>
    <span class="mobile-navigation-chevron" aria-hidden="true"><Icon name="chevron-down" /></span>
  </button>
  <nav class="repo-tabs" id={navId} aria-label="Repository navigation">
    {#if planTabs.length > 0}
      {#snippet planLinks()}
        {#each planTabs as section (section)}
          <li>{@render repoLink(section)}</li>
        {/each}
      {/snippet}
      {@render group(`${navId}-plan`, 'Plan', 'file-text', planExpanded, planTabs.some((section) => section === active), openIssuesCount, 'issue', (value) => { planExpanded = value; }, planLinks)}
    {/if}
    {#snippet codeLinks()}
      {#each codeTabs as section (section)}
        <li>{@render repoLink(section)}</li>
      {/each}
    {/snippet}
    {@render group(`${navId}-code`, 'Code', 'folder', codeExpanded, codeTabs.some((section) => section === active), openPullsCount, 'pull request', (value) => { codeExpanded = value; }, codeLinks)}
    {#if wikiAvailable}
      <a class="repo-tab" class:repo-tab--active={active === 'wiki'} aria-current={active === 'wiki' ? 'page' : undefined}
        href={href('wiki')} title={compact ? 'Wiki' : undefined} onclick={selectDestination}>
        <Icon name="file-text" /><span class="rail-label">Wiki</span>
      </a>
    {/if}
    {#if canAdmin}
      <a class="repo-tab" class:repo-tab--active={active === 'pipelines'} aria-current={active === 'pipelines' ? 'page' : undefined}
        href={href('pipelines')} title={compact ? 'Pipelines' : undefined} onclick={selectDestination}>
        <Icon name="branch" /><span class="rail-label">Pipelines</span>
      </a>
      {#snippet settingsLinks()}
        {#each repositorySettingsPages as item (item.slug)}
          {@const selected = active === 'settings' && (settingsPage ?? '') === item.slug}
          <li>
            <a class="repo-tab" class:repo-tab--active={selected} aria-current={selected ? 'page' : undefined}
              href={`${repositoryHref}/settings${item.slug ? `/${item.slug}` : ''}`} onclick={selectDestination}>{item.label}</a>
          </li>
        {/each}
      {/snippet}
      {@render group(`${navId}-settings`, 'Settings', 'settings', settingsExpanded, active === 'settings', undefined, '', (value) => { expandedOverride = value; }, settingsLinks)}
      <a class="repo-tab" class:repo-tab--active={active === 'usage'} aria-current={active === 'usage' ? 'page' : undefined} href={href('usage')} title={compact ? 'Usage' : undefined} onclick={selectDestination}>
        <Icon name="file-text" /><span class="rail-label">Usage</span>
      </a>
    {/if}
  </nav>
  <div class="sidebar-actions">
    {#if onCollapsedChange}
      <button class="repo-tab sidebar-toggle" type="button" aria-controls={navId}
        aria-expanded={!collapsed} aria-label={collapsed ? 'Expand repository sidebar' : 'Collapse repository sidebar'}
        title={collapsed ? 'Expand repository sidebar' : 'Collapse repository sidebar'}
        onclick={() => onCollapsedChange?.(!collapsed)}>
        <Icon name={collapsed ? 'panel-left-open' : 'panel-left-close'} />
        {#if !collapsed}<span>Collapse sidebar</span>{/if}
      </button>
    {/if}
  </div>
</div>

<style>
  .repo-tabs { display: grid; gap: var(--space-1); }
  .repository-nav { display: flex; flex-direction: column; min-height: calc(100dvh - 132px); }
  .sidebar-actions { margin-top: auto; padding-block-start: var(--space-3); }
  .sidebar-toggle { padding-inline: var(--space-2); border: 1px solid var(--color-line-1); background: transparent; cursor: pointer; }
  .sidebar-toggle :global(svg) { flex: none; font-size: 17px; }
  .repository-nav { gap: var(--space-3); }
  .repo-tab { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 34px; padding: var(--space-1) var(--space-2); border-radius: var(--radius-control); color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
  .group-toggle { width: 100%; border: 0; background: none; cursor: pointer; text-align: start; }
  .group-chevron { margin-inline-start: auto; display: flex; }
  .group-toggle[aria-expanded="false"] .group-chevron { transform: rotate(-90deg); }
  .group-pages { display: grid; gap: var(--space-1); padding: 0 0 0 var(--space-3); margin: var(--space-1) 0 0 var(--space-2); border-inline-start: 1px solid var(--color-line-2); list-style: none; }
  .group-pages[hidden] { display: none; }
  .group-pages .repo-tab { width: 100%; }
  .repo-tab:hover { color: var(--color-ink-1); background: var(--color-surface-2); }
  .repo-tab--active, .repo-tab--active:hover { color: var(--color-signal-1); background: var(--color-surface-selected); font-weight: 650; }
  .tab-count { margin-inline-start: auto; padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-ink-2); background: var(--color-surface-3); font: var(--type-caption) var(--font-mono); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .repo-sidebar-label { color: var(--color-ink-3); font: 650 var(--type-caption) var(--font-ui); }
  .repo-sidebar-project { display: flex; align-items: center; gap: var(--space-2); padding: var(--space-2); background: var(--color-surface-2); border-radius: var(--radius-control); color: var(--color-ink-1); font: 650 var(--type-body) var(--font-ui); text-decoration: none; min-width: 0; }
  .repo-sidebar-project span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .repo-sidebar-project-icon { display: grid; width: 24px; height: 24px; flex: none; place-items: center; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-selected); color: var(--color-signal-1); font: 650 var(--type-caption) var(--font-ui); }
  .repo-sidebar-project:hover { background: var(--color-surface-selected); }
  .collapsed .repo-sidebar-label, .collapsed .group-chevron { display: none; }
  .collapsed .rail-label { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .collapsed .sidebar-toggle, .collapsed .repo-tabs > .repo-tab, .collapsed .group-toggle, .collapsed .repo-sidebar-project {
    justify-content: center; width: 44px; min-height: 40px; padding: 0; position: relative;
  }
  .collapsed .nav-group { position: relative; }
  .collapsed .group-pages {
    position: absolute; z-index: var(--z-popover); inset-inline-start: calc(100% + var(--space-2));
    inset-block-start: 0; width: min(210px, calc(100vw - 76px)); max-height: min(440px, calc(100dvh - 100px));
    overflow: auto; margin: 0; padding: var(--space-1); border-inline-start: 1px solid var(--glass-edge);
  }
  .collapsed .repo-tabs :global(svg) { flex: none; font-size: 17px; }
  .rail-count { position: absolute; inset-block-start: 1px; inset-inline-end: 0; min-width: 14px; padding-inline: 2px; border-radius: var(--radius-pill); background: var(--color-signal-subtle); color: var(--color-signal-1); text-align: center; font: 9px / 14px var(--font-mono); }
  .mobile-navigation-toggle { display: none; }
  @media (max-width: 840px) {
    .repository-nav { gap: var(--space-2); min-height: 0; }
    .repository-nav .repo-sidebar-label, .repository-nav .repo-sidebar-project, .sidebar-actions { display: none; }
    .mobile-navigation-toggle {
      display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: var(--space-2);
      width: 100%; min-height: 42px; padding: var(--space-1) var(--space-3);
      border: 1px solid var(--color-line-1); border-radius: var(--radius-control);
      color: var(--color-ink-2); background: var(--color-surface-1); font: var(--type-body) var(--font-ui);
      text-align: start; cursor: pointer;
    }
    .mobile-navigation-toggle:hover { color: var(--color-ink-1); background: var(--color-surface-2); }
    .mobile-navigation-copy { display: flex; align-items: baseline; flex-wrap: wrap; gap: 0 var(--space-2); min-width: 0; }
    .mobile-navigation-copy span { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
    .mobile-navigation-copy strong { color: var(--color-ink-1); overflow-wrap: anywhere; }
    .mobile-navigation-chevron { display: grid; place-items: center; }
    .mobile-navigation-toggle[aria-expanded="true"] .mobile-navigation-chevron { transform: rotate(180deg); }
    .repository-nav:not(.mobile-expanded) .repo-tabs { display: none; }
    .repo-tabs {
      grid-template-columns: minmax(0, 1fr); min-width: 0; padding: var(--space-2);
      border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1);
    }
    .repo-tabs .repo-tab { min-height: 40px; }
    .group-pages { display: flex; flex-wrap: wrap; }
  }
</style>
