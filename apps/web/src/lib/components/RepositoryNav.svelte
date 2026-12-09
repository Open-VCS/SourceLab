<script lang="ts">
  import { tick, type Snippet } from 'svelte';
  import RepositoryAvatar from '$lib/components/RepositoryAvatar.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import type { IconName } from '$lib/components/icon';
  import { repositorySections, repositorySectionLabels, repositorySettingsPages, type RepositorySection, type RepositorySettingsSlug } from '$lib/repositories/navigation';

  let { owner, repo, active, settingsPage, issuesEnabled, canAdmin, pullsEnabled = false, openIssuesCount, openPullsCount, repositoryId, iconVersion, collapsed = false, onCollapsedChange }: {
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
    if (!collapsed) {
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
    void collapsed;
    closeCompact();
  });

  function closeOnOutsideInteraction(event: PointerEvent | FocusEvent): void {
    if (!openCompactGroup || !(event.target instanceof Element)) return;
    const group = event.target.closest('[data-repo-group]');
    if (!group || !navRoot?.contains(group) || group.getAttribute('data-repo-group') !== openCompactGroup) {
      closeCompact();
    }
  }

  function onWindowKeydown(event: KeyboardEvent): void {
    if (!openCompactGroup || event.key !== 'Escape' || event.defaultPrevented) return;
    event.preventDefault();
    closeCompact(true);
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
    aria-describedby={counted ? countId : undefined} href={href(section)} onclick={() => { if (collapsed) closeCompact(true); }}>
    <span>{repositorySectionLabels[section]}</span>
    {#if counted}
      <span class="tab-count" aria-hidden="true">{count}</span>
      <span id={countId} class="visually-hidden" aria-hidden="true">{count} open {section === 'issues' ? (count === 1 ? 'issue' : 'issues') : (count === 1 ? 'pull request' : 'pull requests')}</span>
    {/if}
  </a>
{/snippet}

{#snippet group(id: string, label: string, icon: IconName, expanded: boolean, selected: boolean, count: number | undefined, countLabel: string, set: (value: boolean) => void, children: Snippet)}
  {@const counted = collapsed && count !== undefined && count > 0}
  {@const isOpen = collapsed ? openCompactGroup === id : expanded}
  <div class="nav-group" data-repo-group={id}>
    <button class="repo-tab group-toggle" class:repo-tab--active={collapsed && selected}
      id={`${id}-button`} type="button" aria-expanded={isOpen} aria-controls={id} aria-label={label === 'Code' ? 'Code navigation' : undefined}
      aria-describedby={counted ? `${id}-badge` : undefined} title={collapsed ? label : undefined}
      onclick={(event) => void toggleGroup(event, id, expanded, set)}>
      <Icon name={icon} />
      <span class="rail-label">{label}</span>
      <span class="group-chevron" aria-hidden="true"><Icon name="chevron-down" /></span>
      {#if counted}
        <span class="rail-count" aria-hidden="true">{count > 99 ? '99+' : count}</span>
        <span id={`${id}-badge`} class="visually-hidden" aria-hidden="true">{count} open {count === 1 ? countLabel : `${countLabel}s`}</span>
      {/if}
    </button>
    <ul class="group-pages" class:overlay-glass={collapsed} {id} hidden={!isOpen} aria-labelledby={collapsed ? `${id}-button` : undefined}>
      {@render children()}
    </ul>
  </div>
{/snippet}

<div class="repository-nav" class:collapsed bind:this={navRoot}>
  <span class="repo-sidebar-label">Project</span>
  <a class="repo-sidebar-project" href={repositoryHref} title={collapsed ? repo : undefined}>
    <span class="repo-sidebar-project-icon" aria-hidden="true"><RepositoryAvatar slug={repo} {repositoryId} version={iconVersion} /></span><span class="rail-label">{repo}</span>
  </a>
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
    {#if canAdmin}
      <a class="repo-tab" class:repo-tab--active={active === 'pipelines'} aria-current={active === 'pipelines' ? 'page' : undefined}
        href={href('pipelines')} title={collapsed ? 'Pipelines' : undefined}>
        <Icon name="branch" /><span class="rail-label">Pipelines</span>
      </a>
      {#snippet settingsLinks()}
        {#each repositorySettingsPages as item (item.slug)}
          {@const selected = active === 'settings' && (settingsPage ?? '') === item.slug}
          <li>
            <a class="repo-tab" class:repo-tab--active={selected} aria-current={selected ? 'page' : undefined}
              href={`${repositoryHref}/settings${item.slug ? `/${item.slug}` : ''}`} onclick={() => { if (collapsed) closeCompact(true); }}>{item.label}</a>
          </li>
        {/each}
      {/snippet}
      {@render group(`${navId}-settings`, 'Settings', 'settings', settingsExpanded, active === 'settings', undefined, '', (value) => { expandedOverride = value; }, settingsLinks)}
      <a class="repo-tab" class:repo-tab--active={active === 'usage'} aria-current={active === 'usage' ? 'page' : undefined} href={href('usage')} title={collapsed ? 'Usage' : undefined}>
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
  @media (max-width: 840px) {
    .repository-nav { gap: 0; min-height: 0; }
    .repo-sidebar-label { display: none; }
    .repository-nav:not(.collapsed) .repo-sidebar-project { display: none; }
    .sidebar-actions { align-self: flex-start; padding-block-start: var(--space-1); }
    .collapsed .sidebar-actions { margin: 0; padding: 0; }
    .repository-nav.collapsed, .collapsed .repo-tabs { display: flex; flex-wrap: wrap; gap: var(--space-1); }
    .repository-nav.collapsed { flex-direction: row; position: relative; }
    .collapsed .nav-group { position: static; }
    .collapsed .group-pages {
      inset-block-start: calc(100% + var(--space-1)); inset-inline: 0; width: auto; max-height: min(240px, 50dvh);
      display: grid;
    }
    .collapsed .group-pages[hidden] { display: none; }
    .repo-tabs { grid-template-columns: minmax(0, 1fr); }
    .group-pages { display: flex; flex-wrap: wrap; }
    .group-toggle { width: 100%; }
  }
</style>
