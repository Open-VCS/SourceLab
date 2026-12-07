<script lang="ts">
  import Icon from '$lib/components/Icon.svelte';
  import type { IconName } from '$lib/components/icon';
  import { repositorySections, repositorySectionLabels, type RepositorySection } from '$lib/repositories/navigation';

  let { owner, repo, active, issuesEnabled, canAdmin, pullsEnabled = false, openIssuesCount, openPullsCount }: {
    owner: string;
    repo: string;
    active: RepositorySection;
    issuesEnabled: boolean;
    canAdmin: boolean;
    pullsEnabled?: boolean;
    openIssuesCount?: number;
    openPullsCount?: number;
  } = $props();

  const id = $props.id();
  const repositoryHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`);
  const icons: Record<RepositorySection, IconName> = {
    code: 'folder', issues: 'file-text', pulls: 'arrow-right', branches: 'branch',
    commits: 'check', compare: 'arrow-right', settings: 'settings',
  };
  const tabs = $derived(repositorySections.filter((section) =>
    (section !== 'issues' || issuesEnabled) && (section !== 'pulls' || pullsEnabled) &&
    (section !== 'settings' || canAdmin)));

  function href(section: RepositorySection) {
    if (section === 'code') return repositoryHref;
    if (section === 'pulls') return `${repositoryHref}?view=pulls`;
    return `${repositoryHref}/${section}`;
  }
</script>

<div class="repository-nav">
  <span class="repo-sidebar-label">Project</span>
  <a class="repo-sidebar-project" href={repositoryHref}>
    <span class="repo-sidebar-project-icon" aria-hidden="true">{repo.slice(0, 2).toUpperCase()}</span><span>{repo}</span>
  </a>
  <nav class="repo-tabs" aria-label="Repository navigation">
    {#each tabs as section (section)}
      {@const count = section === 'issues' ? openIssuesCount : section === 'pulls' ? openPullsCount : undefined}
      {@const hasCount = count !== undefined && count > 0}
      {@const descriptionId = `${id}-${section}-count`}
      <a class="repo-tab" class:repo-tab--active={active === section} aria-current={active === section ? 'page' : undefined} href={href(section)} aria-describedby={hasCount ? descriptionId : undefined}>
        <Icon name={icons[section]} />
        <span>{repositorySectionLabels[section]}</span>
        {#if hasCount}
          <span class="tab-count" aria-hidden="true">{count}</span>
          <span id={descriptionId} class="visually-hidden" aria-hidden="true">{count} open {section === 'issues' ? (count === 1 ? 'issue' : 'issues') : (count === 1 ? 'pull request' : 'pull requests')}</span>
        {/if}
      </a>
    {/each}
  </nav>
</div>

<style>
  .repository-nav, .repo-tabs { display: grid; gap: var(--space-1); }
  .repository-nav { gap: var(--space-3); }
  .repo-tab { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 34px; padding: var(--space-1) var(--space-2); border-radius: var(--radius-control); color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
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
    .repo-tabs { display: flex; flex-wrap: wrap; }
  }
</style>
