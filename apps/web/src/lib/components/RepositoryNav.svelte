<script lang="ts">
  import Icon from '$lib/components/Icon.svelte';
  import type { RepositorySection } from '$lib/repositories/navigation';

  type Props = {
    owner: string;
    repo: string;
    active: RepositorySection;
    issuesEnabled: boolean;
    canAdmin: boolean;
    pullsEnabled?: boolean;
    openIssuesCount?: number;
    variant?: 'tabs' | 'sidebar';
  };

  let {
    owner,
    repo,
    active,
    issuesEnabled,
    canAdmin,
    pullsEnabled = false,
    openIssuesCount,
    variant = 'tabs',
  }: Props = $props();

  const ownerHref = $derived(`/explore?owner=${encodeURIComponent(owner)}`);
  const repositoryHref = $derived(
    `/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`,
  );
  const issuesHref = $derived(`${repositoryHref}/issues`);
  const branchesHref = $derived(`${repositoryHref}/branches`);
  const commitsHref = $derived(`${repositoryHref}/commits`);
  const compareHref = $derived(`${repositoryHref}/compare`);
  const settingsHref = $derived(`${repositoryHref}/settings`);
  const issueBadge = $derived(
    openIssuesCount !== undefined && openIssuesCount > 0
      ? openIssuesCount
      : undefined,
  );
</script>

<div class="repository-nav" class:repository-nav--sidebar={variant === 'sidebar'}>
  {#if variant === 'sidebar'}
    <span class="repo-sidebar-label">Project</span>
    <a class="repo-sidebar-project" href={repositoryHref}><span class="repo-sidebar-project-icon" aria-hidden="true">{repo.slice(0, 2).toUpperCase()}</span><span>{repo}</span></a>
  {:else}
  <nav class="repo-breadcrumb" aria-label="Breadcrumb">
    <a class="repo-breadcrumb__owner" href={ownerHref}>{owner}</a>
    <span class="repo-breadcrumb__separator" aria-hidden="true">/</span>
    <a class="repo-breadcrumb__repo" href={repositoryHref}>{repo}</a>
  </nav>
  {/if}

  <nav class="repo-tabs" aria-label="Repository navigation">
    <a
      class="repo-tab"
      class:repo-tab--active={active === 'code'}
      aria-current={active === 'code' ? 'page' : undefined}
      href={repositoryHref}
    >
      <Icon name="folder" />
      <span>Code</span>
    </a>
    {#if issuesEnabled}
      <a
        class="repo-tab"
        class:repo-tab--active={active === 'issues'}
        aria-current={active === 'issues' ? 'page' : undefined}
        href={issuesHref}
      >
        <Icon name="file-text" />
        <span>Issues</span>
        {#if issueBadge !== undefined}
          <span class="tab-count">{issueBadge} <span class="visually-hidden">open issues</span></span>
        {/if}
      </a>
    {/if}
    {#if pullsEnabled}
      <a class="repo-tab" class:repo-tab--active={active === 'pulls'} aria-current={active === 'pulls' ? 'page' : undefined} href={`${repositoryHref}?view=pulls`}>
        <Icon name="arrow-right" />
        <span>Pull requests</span>
      </a>
    {/if}
    <a class="repo-tab" class:repo-tab--active={active === 'branches'} aria-current={active === 'branches' ? 'page' : undefined} href={branchesHref}>
      <Icon name="branch" />
      <span>Branches</span>
    </a>
    <a
      class="repo-tab"
      class:repo-tab--active={active === 'commits'}
      aria-current={active === 'commits' ? 'page' : undefined}
      href={commitsHref}
    >
      <Icon name="check" />
      <span>Commits</span>
    </a>
    <a
      class="repo-tab"
      class:repo-tab--active={active === 'compare'}
      aria-current={active === 'compare' ? 'page' : undefined}
      href={compareHref}
    >
      <Icon name="arrow-right" />
      <span>Compare</span>
    </a>
    {#if canAdmin}
      <a
        class="repo-tab repo-tab--settings"
        class:repo-tab--active={active === 'settings'}
        aria-current={active === 'settings' ? 'page' : undefined}
        href={settingsHref}
      >
        <Icon name="settings" />
        <span>Settings</span>
      </a>
    {/if}
  </nav>
</div>

<style>
  .repository-nav { display: grid; gap: var(--space-3); }
  .repo-breadcrumb { display: flex; align-items: baseline; gap: var(--space-2); min-width: 0; color: var(--color-ink-3); font: var(--type-subheading) var(--font-ui); }
  .repo-breadcrumb a { overflow: hidden; text-decoration: none; text-overflow: ellipsis; white-space: nowrap; }
  .repo-breadcrumb a:hover { text-decoration: underline; text-underline-offset: var(--space-1); }
  .repo-breadcrumb__owner { color: var(--color-ink-2); }
  .repo-breadcrumb__repo { color: var(--color-ink-1); font-weight: 650; }
  .repo-breadcrumb__separator { flex: 0 0 auto; color: var(--color-ink-3); }
  .repo-tabs { display: flex; align-items: stretch; gap: var(--space-1); overflow-x: auto; border-bottom: 1px solid var(--color-line-1); }
  .repo-tab { display: inline-flex; flex: 0 0 auto; align-items: center; gap: var(--space-2); min-height: 40px; margin-bottom: -1px; padding: var(--space-2) var(--space-3); border-bottom: 2px solid transparent; color: var(--color-ink-2); background: transparent; font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
  .repo-tab:hover { color: var(--color-ink-1); background: var(--color-surface-2); }
  .repo-tab--active { border-bottom-color: var(--color-signal-1); color: var(--color-ink-1); font-weight: 650; }
  .repo-tab--active:hover { background: transparent; }
  .repo-tab--settings { margin-left: auto; }
  .tab-count { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-ink-2); background: var(--color-surface-3); font: var(--type-caption) var(--font-mono); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .repo-tab:focus-visible, .repo-breadcrumb a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  .repo-sidebar-label { color: var(--color-ink-3); font: 650 var(--type-caption) var(--font-ui); }
  .repo-sidebar-project { display: flex; align-items: center; gap: var(--space-2); padding: var(--space-2); background: var(--color-surface-2); border-radius: var(--radius-control); color: var(--color-ink-1); font: 650 var(--type-body) var(--font-ui); text-decoration: none; min-width: 0; }
  .repo-sidebar-project span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .repo-sidebar-project-icon { display: grid; width: 24px; height: 24px; flex: none; place-items: center; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-selected); color: var(--color-signal-1); font: 650 var(--type-caption) var(--font-ui); }
  .repo-sidebar-project:hover { background: var(--color-surface-selected); }
  .repository-nav--sidebar .repo-tabs { display: grid; border-bottom: 0; overflow: visible; }
  .repository-nav--sidebar .repo-tab { min-height: 34px; padding: var(--space-1) var(--space-2); margin: 0; border: 0; border-radius: var(--radius-control); }
  .repository-nav--sidebar .repo-tab--active { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .repository-nav--sidebar .repo-tab--settings { margin-left: 0; }
  @media (max-width: 840px) {
    .repository-nav--sidebar { gap: 0; }
    .repo-sidebar-label, .repo-sidebar-project { display: none; }
    .repository-nav--sidebar .repo-tabs { display: flex; flex-wrap: wrap; }
  }
  @media (max-width: 640px) {
    .repo-breadcrumb { font: var(--type-body) var(--font-ui); }
    .repo-tab { padding: var(--space-1) var(--space-2); }
  }
</style>
