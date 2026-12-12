<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { onMount, type Snippet } from 'svelte';
  import { fetchRepositoryOpenCounts, type Repository, type RepositoryOpenCounts } from '$lib/api/repos';
  import type { RepositoryPermissions } from '$lib/api/settings';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import RepositoryNav from '$lib/components/RepositoryNav.svelte';
  import { repositorySectionFromPath, repositorySectionLabels, repositorySettingsPageFromPath } from '$lib/repositories/navigation';
  import { provideRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  let { children }: { children: Snippet } = $props();
  const workspace = provideRepositoryWorkspace();
  initialiseAuth();

  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const active = $derived(repositorySectionFromPath(page.url.pathname, page.url.searchParams.get('view')));
  const settingsPage = $derived(repositorySettingsPageFromPath(page.url.pathname));
  let repository = $state<Repository | null>(null);
  let permissions = $state<RepositoryPermissions | null>(null);
  let counts = $state<{ id: string; value: RepositoryOpenCounts }>();
  const visibleCounts = $derived(counts?.id === repository?.id ? counts?.value : undefined);
  const repoHref = $derived(`/${encodeURIComponent(repository?.owner ?? owner)}/${encodeURIComponent(repository?.slug ?? slug)}`);
  const settings = $derived(workspace.settings?.id === repository?.id ? workspace.settings : undefined);
  const issuesEnabled = $derived(settings?.issues_enabled ?? repository?.issues_enabled ?? false);
  const pullsEnabled = $derived(settings?.pulls_enabled ?? repository?.pulls_enabled ?? false);

  const sidebarKey = 'sourcelab:repository-sidebar';
  let sidebarCollapsed = $state(false);
  onMount(() => {
    try {
      sidebarCollapsed = localStorage.getItem(sidebarKey) === 'collapsed';
    } catch {
      // The repository sidebar remains usable when storage is unavailable.
    }
  });

  function setSidebarCollapsed(collapsed: boolean): void {
    sidebarCollapsed = collapsed;
    try {
      localStorage.setItem(sidebarKey, collapsed ? 'collapsed' : 'expanded');
    } catch {
      // Browser privacy settings may disallow persistence.
    }
  }

  $effect(() => {
    const signedIn = authState.isAuthenticated;
    repository = null;
    permissions = null;
    counts = undefined;
    if (authState.status === 'loading' || !owner || !slug) return;
    let current = true;
    void workspace.repository(owner, slug).then(async (value) => {
      if (!current) return;
      repository = value;
      if (value.owner !== owner) {
        const url = page.url;
        const suffix = url.pathname.split('/').slice(3).join('/');
        const path = `/${encodeURIComponent(value.owner)}/${encodeURIComponent(value.slug)}${suffix ? `/${suffix}` : ''}`;
        void goto(path + url.search + url.hash, { replaceState: true }).catch(() => undefined);
      }
      if (!signedIn) return;
      const result = await workspace.permissions(value.id).catch(() => null);
      if (current) permissions = result;
    }).catch(() => {
      // Keep route-specific loading/permission messages in the content.
      // Don't show navigation for a repository the caller couldn't resolve.
    });
    return () => { current = false; };
  });

  // Refresh on repository navigation, focus, and confirmed in-place issue
  // changes, not on filter keystrokes. Keep the last verified badges while
  // refreshing within the same repository.
  $effect(() => {
    void page.url.pathname;
    void page.url.searchParams.get('view');
    void workspace.openCountsRevision;
    const id = repository?.id;
    if (!id || (!issuesEnabled && !pullsEnabled)) return;
    const controller = new AbortController();
    void Promise.resolve().then(() => fetchRepositoryOpenCounts(id, controller.signal)).then((value) => {
      if (!controller.signal.aborted) counts = { id, value };
    }).catch(() => {
      if (!controller.signal.aborted) counts = undefined;
    });
    return () => controller.abort();
  });
</script>

<svelte:window onfocus={() => workspace.invalidateOpenCounts()} />

<div class="repository-shell" class:repository-shell--ready={repository !== null} class:repository-shell--compact={sidebarCollapsed}>
  {#if repository}
    <aside class="repository-sidebar" aria-label="Project">
      <RepositoryNav owner={repository.owner} repo={repository.slug} {active} settingsPage={settingsPage?.slug} {issuesEnabled} {pullsEnabled}
        collapsed={sidebarCollapsed} onCollapsedChange={setSidebarCollapsed}
        wikiAvailable={Boolean(repository.lore_remote_url)} repositoryId={repository.id} iconVersion={settings ? settings.icon_version : repository.icon_version}
        canAdmin={permissions?.can_admin === true} openIssuesCount={visibleCounts?.open_issues ?? undefined}
        openPullsCount={visibleCounts?.open_pull_requests ?? undefined} />
    </aside>
  {/if}
  <div class="repository-workspace">
    {#if repository}
      <nav class="repository-breadcrumb" aria-label="Breadcrumb">
        <a href={`/explore?owner=${encodeURIComponent(repository.owner)}`}>{repository.owner}</a>
        <span aria-hidden="true">/</span>
        <a href={repoHref} aria-current={active === 'code' ? 'page' : undefined}>{repository.slug}</a>
        {#if active !== 'code'}
          <span aria-hidden="true">/</span>
          <span aria-current="page">{settingsPage ? `Settings / ${settingsPage.label}` : repositorySectionLabels[active]}</span>
        {/if}
      </nav>
    {/if}
    {@render children()}
  </div>
</div>

<style>
  .repository-shell { --repo-border: var(--color-line-1); padding: var(--space-3); min-height: 82vh; }
  .repository-shell--ready { display: grid; grid-template-columns: clamp(160px, 10vw, 218px) minmax(0, 1fr); gap: var(--space-3); }
  .repository-shell--ready.repository-shell--compact { grid-template-columns: 44px minmax(0, 1fr); }
  .repository-sidebar { align-self: start; position: sticky; top: var(--space-4); padding: var(--space-2) 0; min-width: 0; }
  .repository-shell--compact .repository-sidebar { position: sticky; z-index: 2; }
  .repository-workspace { min-width: 0; }
  .repository-shell--ready > .repository-workspace { border: 1px solid var(--repo-border); border-radius: var(--radius-panel); background: var(--color-surface-1); padding: var(--space-3); }
  .repository-breadcrumb { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; min-width: 0; font: var(--type-caption) var(--font-ui); color: var(--color-ink-3); overflow-wrap: anywhere; }
  .repository-breadcrumb a { color: var(--color-ink-2); }
  .repository-breadcrumb [aria-current] { color: var(--color-ink-1); }
  .repository-shell :global(:is(a, button, summary):focus-visible) { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  @media (max-width: 840px) {
    .repository-shell--ready { display: block; padding: var(--space-2); }
    .repository-sidebar { position: static; }
    .repository-shell--compact .repository-sidebar { position: static; z-index: auto; }
    .repository-shell--ready > .repository-workspace { padding: var(--space-2); }
  }
</style>
