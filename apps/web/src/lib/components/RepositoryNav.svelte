<script lang="ts">
  import { feedback } from '$lib/feedback';
  import { onMount, tick, type Snippet } from 'svelte';
  import RepositoryAvatar from '$lib/components/RepositoryAvatar.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import RailContext from './RailContext.svelte';
  import WorkIcon from '$lib/dashboard/WorkIcon.svelte';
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
      // Only departure dismisses the mobile menu. A delayed breakpoint
      // notification must not undo an activation of the now-visible trigger.
      if (!mobile) mobileOpen = false;
    };
    sync();
    viewport.addEventListener('change', sync);
    return () => viewport.removeEventListener('change', sync);
  });

  let openCompactGroup = $state<string>();
  let compactTrigger: HTMLButtonElement | undefined;
  let navRoot: HTMLDivElement;
  let navigation: HTMLElement;

  $effect(() => {
    if (mobile || compact || active !== 'settings' || !canAdmin || !settingsExpanded) return;
    void settingsPage;
    const current = navigation.querySelector('a[aria-current="page"]');
    if (!current) return;

    // Keep the selection visible on deep links and sidebar resizes. Scroll
    // only this rail, without moving focus or disturbing the document.
    const reveal = (): void => {
      const panel = navigation.getBoundingClientRect();
      const row = current.getBoundingClientRect();
      if (row.bottom > panel.bottom) navigation.scrollTop += row.bottom - panel.bottom + 8;
      else if (row.top < panel.top) navigation.scrollTop -= panel.top - row.top + 8;
    };
    reveal();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(reveal);
    observer.observe(navigation);
    return () => observer.disconnect();
  });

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
    closeCompact();
    mobileOpen = false;
  });

  $effect(() => {
    void compact;
    closeCompact();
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
  <a class="rail-link repo-tab" class:repo-tab--active={active === section} aria-current={active === section ? 'page' : undefined}
    aria-describedby={counted ? countId : undefined} href={href(section)} onclick={selectDestination}>
    <WorkIcon kind={section}/><span>{repositorySectionLabels[section]}</span>
    {#if counted}
      <span class="rail-badge" use:feedback={count} aria-hidden="true">{count}</span>
      <span id={countId} class="visually-hidden" aria-hidden="true">{count} open {section === 'issues' ? (count === 1 ? 'issue' : 'issues') : (count === 1 ? 'pull request' : 'pull requests')}</span>
    {/if}
  </a>
{/snippet}

{#snippet group(id: string, label: string, icon: string, expanded: boolean, selected: boolean, count: number | undefined, countLabel: string, set: (value: boolean) => void, children: Snippet)}
  {@const counted = compact && count !== undefined && count > 0}
  {@const isOpen = compact ? openCompactGroup === id : expanded}
  <div class="nav-group" data-repo-group={id}>
    <button class="rail-link repo-tab group-toggle" data-hint={compact ? label : undefined} class:repo-tab--active={compact && selected}
      id={`${id}-button`} type="button" aria-expanded={isOpen} aria-controls={id} aria-label={label === 'Code' ? 'Code navigation' : undefined}
      aria-describedby={counted ? `${id}-badge` : undefined} title={compact ? label : undefined}
      onclick={(event) => void toggleGroup(event, id, expanded, set)}>
      {#if compact || !expanded}<WorkIcon kind={icon} />{/if}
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
  <div class="project-context">
    <RailContext caption={owner} title={repo} {compact} href={repositoryHref} repositoryIcon>
      {#snippet icon()}<RepositoryAvatar slug={repo} {repositoryId} version={iconVersion}/>{/snippet}
    </RailContext>
  </div>
  <button class="mobile-navigation-toggle" type="button" aria-controls={navId} aria-expanded={mobileOpen}
    aria-label={`Repository menu, current section: ${currentSection}`} bind:this={mobileTrigger}
    onclick={() => { mobileOpen = !mobileOpen; }}>
    <Icon name={mobileOpen ? 'panel-left-close' : 'panel-left-open'} />
    <span class="mobile-navigation-copy"><span>{repo}</span><strong>{currentSection}</strong></span>
    <span class="mobile-navigation-chevron" aria-hidden="true"><Icon name="chevron-down" /></span>
  </button>
  <nav class="repo-tabs" bind:this={navigation} id={navId} aria-label="Repository navigation">
    {#if planTabs.length > 0}
      {#snippet planLinks()}
        {#each planTabs as section (section)}
          <li>{@render repoLink(section)}</li>
        {/each}
      {/snippet}
      {@render group(`${navId}-plan`, 'Plan', 'milestones', planExpanded, planTabs.some((section) => section === active), openIssuesCount, 'issue', (value) => { planExpanded = value; }, planLinks)}
    {/if}
    {#snippet codeLinks()}
      {#each codeTabs as section (section)}
        <li>{@render repoLink(section)}</li>
      {/each}
    {/snippet}
    {@render group(`${navId}-code`, 'Code', 'code', codeExpanded, codeTabs.some((section) => section === active), openPullsCount, 'pull request', (value) => { codeExpanded = value; }, codeLinks)}
    {#if (wikiAvailable || canAdmin) && !compact}<div class="rail-section" aria-hidden="true">Project</div>{/if}
    {#if wikiAvailable}
      <a class="rail-link repo-tab" class:repo-tab--active={active === 'wiki'} aria-current={active === 'wiki' ? 'page' : undefined}
        href={href('wiki')} data-hint={compact ? 'Wiki' : undefined} onclick={selectDestination}>
        <WorkIcon kind="wiki" /><span class="rail-label">Wiki</span>
      </a>
    {/if}
    {#if canAdmin}
      <a class="rail-link repo-tab" class:repo-tab--active={active === 'pipelines'} aria-current={active === 'pipelines' ? 'page' : undefined}
        href={href('pipelines')} data-hint={compact ? 'Pipelines' : undefined} onclick={selectDestination}>
        <WorkIcon kind="pipelines" /><span class="rail-label">Pipelines</span>
      </a>
      {#snippet settingsLinks()}
        {#each repositorySettingsPages as item (item.slug)}
          {@const selected = active === 'settings' && (settingsPage ?? '') === item.slug}
          <li>
            <a class="rail-link repo-tab" class:repo-tab--active={selected} aria-current={selected ? 'page' : undefined}
              href={`${repositoryHref}/settings${item.slug ? `/${item.slug}` : ''}`} onclick={selectDestination}>{item.label}</a>
          </li>
        {/each}
      {/snippet}
      {@render group(`${navId}-settings`, 'Settings', 'Settings', settingsExpanded, active === 'settings', undefined, '', (value) => { expandedOverride = value; }, settingsLinks)}
      <a class="rail-link repo-tab" class:repo-tab--active={active === 'usage'} aria-current={active === 'usage' ? 'page' : undefined} href={href('usage')} data-hint={compact ? 'Usage' : undefined} onclick={selectDestination}>
        <WorkIcon kind="usage" /><span class="rail-label">Usage</span>
      </a>
    {/if}
  </nav>
  <div class="sidebar-actions">
    {#if onCollapsedChange}
      <button class="rail-link repo-tab sidebar-toggle rail-button" type="button" aria-controls={navId}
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
  .repository-nav { display:flex; flex-direction:column; min-height:calc(100dvh - 76px); gap:var(--space-2); }
  .repo-tabs,.group-pages { display:grid; grid-template-columns:minmax(0,1fr); gap:3px; }
  .sidebar-actions { margin-top:auto; padding-top:var(--space-3); }
  .group-chevron { margin-inline-start:auto; display:flex; transition:transform var(--motion-normal) var(--ease-out); }
  .group-toggle[aria-expanded="false"] .group-chevron { transform:rotate(-90deg); }
  .group-pages { list-style:none; margin:0; padding:0; }
  .group-pages[hidden] { display:none; }
  .group-pages:not([hidden]) { animation:enter var(--motion-normal) var(--ease-out); }
  .nav-group { min-width:0; position:relative; }
  .repository-nav:not(.collapsed) .group-toggle[aria-expanded="true"] {
    text-transform:uppercase; font:650 10px/1.2 var(--font-mono); letter-spacing:.12em;
    color:var(--color-ink-3); min-height:32px; margin-top:var(--space-2);
  }
  .group-toggle[aria-expanded="true"] .rail-label { display:flex; flex:1; gap:10px; align-items:center; }
  .group-toggle[aria-expanded="true"] .rail-label::after { content:''; height:1px; flex:1; background:var(--color-line-1); }
  .repo-tab { overflow-wrap:anywhere; }
  .visually-hidden,.collapsed .rail-label { position:absolute; width:1px; height:1px; overflow:hidden; clip-path:inset(50%); white-space:nowrap; }
  .collapsed .group-chevron,.mobile-navigation-toggle { display:none; }
  .collapsed .sidebar-toggle,.collapsed .repo-tabs > .repo-tab,.collapsed .group-toggle {
    justify-content:center; min-height:44px; padding:0;
  }
  .collapsed .repo-tabs { gap:var(--space-2); }
  .collapsed .group-pages {
    position:absolute; z-index:var(--z-popover); inset-inline-start:calc(100% + 16px);
    inset-block-start:0; width:240px; max-height:min(480px, 55dvh); overflow:auto;
    padding:var(--space-2);
  }
  .collapsed .nav-group:last-of-type .group-pages { top: min(0px, 45dvh - 350px); }
  .rail-count { position:absolute; top:0; right:0; min-width:16px; padding-inline:3px;
    border-radius:var(--radius-pill); background:var(--brand); color:var(--brand-ink);
    text-align:center; font:700 10px/16px var(--font-mono); }
  @media (min-width:841px) {
    .repository-nav:not(.collapsed) .repo-tabs { overflow:auto; max-height:calc(100dvh - 222px); scrollbar-width:thin; }
    .repository-nav:not(.collapsed) .rail-link { overflow:hidden; }
    .group-pages .repo-tab span { white-space:nowrap; }
    .repository-nav:not(.collapsed) .group-pages .repo-tab { animation:reveal var(--motion-normal) var(--ease-out); }
  }
  @media (max-width: 840px) {
    .repository-nav { gap: var(--space-2); min-height: 0; }
    .project-context, .sidebar-actions { display: none; }
    .mobile-navigation-toggle {
      display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: var(--space-2);
      width: 100%; min-height: 42px; padding: var(--space-1) var(--space-3);
      border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control);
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
      border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1);
    }
    .repo-tabs .repo-tab { min-height: 40px; }
    .group-pages { grid-template-columns:repeat(auto-fit,minmax(130px,1fr)); }
    .mobile-navigation-copy span { max-width: 38vw; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  }
</style>
