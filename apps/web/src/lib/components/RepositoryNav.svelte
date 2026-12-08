<script lang="ts">
  import type { Snippet } from 'svelte';
  import Icon from '$lib/components/Icon.svelte';
  import type { IconName } from '$lib/components/icon';
  import { repositorySections, repositorySectionLabels, repositorySettingsPages, type RepositorySection, type RepositorySettingsSlug } from '$lib/repositories/navigation';

  let { owner, repo, active, settingsPage, issuesEnabled, canAdmin, pullsEnabled = false, openIssuesCount, openPullsCount }: {
    owner: string;
    repo: string;
    active: RepositorySection;
    settingsPage?: RepositorySettingsSlug;
    issuesEnabled: boolean;
    canAdmin: boolean;
    pullsEnabled?: boolean;
    openIssuesCount?: number;
    openPullsCount?: number;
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


  function href(section: RepositorySection) {
    if (section === 'code') return repositoryHref;
    if (section === 'pulls') return `${repositoryHref}?view=pulls`;
    return `${repositoryHref}/${section}`;
  }
</script>

{#snippet repoLink(section: RepositorySection)}
  {@const count = section === 'issues' ? openIssuesCount : section === 'pulls' ? openPullsCount : undefined}
  {@const counted = count !== undefined && count > 0}
  {@const countId = `${navId}-${section}-count`}
  <a class="repo-tab" class:repo-tab--active={active === section} aria-current={active === section ? 'page' : undefined}
    aria-describedby={counted ? countId : undefined} href={href(section)}>
    <span>{repositorySectionLabels[section]}</span>
    {#if counted}
      <span class="tab-count" aria-hidden="true">{count}</span>
      <span id={countId} class="visually-hidden" aria-hidden="true">{count} open {section === 'issues' ? (count === 1 ? 'issue' : 'issues') : (count === 1 ? 'pull request' : 'pull requests')}</span>
    {/if}
  </a>
{/snippet}

{#snippet group(id: string, label: string, icon: IconName, expanded: boolean, toggle: () => void, children: Snippet)}
  <div class="nav-group">
    <button class="repo-tab group-toggle" type="button" aria-expanded={expanded} aria-controls={id} aria-label={label === 'Code' ? 'Code navigation' : undefined} onclick={toggle}>
      <Icon name={icon} />
      <span>{label}</span>
      <span class="group-chevron" aria-hidden="true"><Icon name="chevron-down" /></span>
    </button>
    <ul class="group-pages" {id} hidden={!expanded}>
      {@render children()}
    </ul>
  </div>
{/snippet}

<div class="repository-nav">
  <span class="repo-sidebar-label">Project</span>
  <a class="repo-sidebar-project" href={repositoryHref}>
    <span class="repo-sidebar-project-icon" aria-hidden="true">{repo.slice(0, 2).toUpperCase()}</span><span>{repo}</span>
  </a>
  <nav class="repo-tabs" aria-label="Repository navigation">
    {#if planTabs.length > 0}
      {#snippet planLinks()}
        {#each planTabs as section (section)}
          <li>{@render repoLink(section)}</li>
        {/each}
      {/snippet}
      {@render group(`${navId}-plan`, 'Plan', 'file-text', planExpanded, () => { planExpanded = !planExpanded; }, planLinks)}
    {/if}
    {#snippet codeLinks()}
      {#each codeTabs as section (section)}
        <li>{@render repoLink(section)}</li>
      {/each}
    {/snippet}
    {@render group(`${navId}-code`, 'Code', 'folder', codeExpanded, () => { codeExpanded = !codeExpanded; }, codeLinks)}
    {#if canAdmin}
      {#snippet settingsLinks()}
        {#each repositorySettingsPages as item (item.slug)}
          {@const selected = active === 'settings' && (settingsPage ?? '') === item.slug}
          <li>
            <a class="repo-tab" class:repo-tab--active={selected} aria-current={selected ? 'page' : undefined}
              href={`${repositoryHref}/settings${item.slug ? `/${item.slug}` : ''}`}>{item.label}</a>
          </li>
        {/each}
      {/snippet}
      {@render group(`${navId}-settings`, 'Settings', 'settings', settingsExpanded, () => { expandedOverride = !settingsExpanded; }, settingsLinks)}
      <a class="repo-tab" class:repo-tab--active={active === 'usage'} aria-current={active === 'usage' ? 'page' : undefined} href={href('usage')}>
        <Icon name="file-text" />Usage
      </a>
    {/if}
  </nav>
</div>

<style>
  .repository-nav, .repo-tabs { display: grid; gap: var(--space-1); }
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
  @media (max-width: 840px) {
    .repository-nav { gap: 0; }
    .repo-sidebar-label, .repo-sidebar-project { display: none; }
    .repo-tabs { grid-template-columns: minmax(0, 1fr); }
    .group-pages { display: flex; flex-wrap: wrap; }
    .group-toggle { width: 100%; }
  }
</style>
