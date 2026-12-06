<script lang="ts">
  // biome-ignore-all lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import Icon from '$lib/components/Icon.svelte';
  import type { RepositorySection } from '$lib/repositories/navigation';

  type Props = {
    owner: string;
    repo: string;
    active: RepositorySection;
    issuesEnabled: boolean;
    canAdmin: boolean;
    openIssuesCount?: number;
  };

  let {
    owner,
    repo,
    active,
    issuesEnabled,
    canAdmin,
    openIssuesCount,
  }: Props = $props();

  const ownerHref = $derived(`/explore?owner=${encodeURIComponent(owner)}`);
  const repositoryHref = $derived(
    `/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`,
  );
  const issuesHref = $derived(`${repositoryHref}/issues`);
  const commitsHref = $derived(`${repositoryHref}/commits`);
  const compareHref = $derived(`${repositoryHref}/compare`);
  const settingsHref = $derived(`${repositoryHref}/settings`);
  const issueBadge = $derived(
    openIssuesCount !== undefined && openIssuesCount > 0
      ? openIssuesCount
      : undefined,
  );
</script>

<div class="repository-nav">
  <nav class="repo-breadcrumb" aria-label="Breadcrumb">
    <a class="repo-breadcrumb__owner" href={ownerHref}>{owner}</a>
    <span class="repo-breadcrumb__separator" aria-hidden="true">/</span>
    <a class="repo-breadcrumb__repo" href={repositoryHref}>{repo}</a>
  </nav>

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
          <span class="tab-count" aria-label={`${issueBadge} open issues`}>{issueBadge}</span>
        {/if}
      </a>
    {/if}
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
  .repo-tab:focus-visible, .repo-breadcrumb a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  @media (max-width: 640px) {
    .repo-breadcrumb { font: var(--type-body) var(--font-ui); }
    .repo-tab { padding: var(--space-1) var(--space-2); }
  }
</style>
