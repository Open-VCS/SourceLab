<script lang="ts">
  import { page } from '$app/state';
  import type { Snippet } from 'svelte';
  import type { Repository } from '$lib/api/repos';
  import type { RepositoryPermissions } from '$lib/api/settings';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import RepositoryNav from '$lib/components/RepositoryNav.svelte';
  import { repositorySectionFromPath, repositorySectionLabels } from '$lib/repositories/navigation';
  import { provideRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  let { children }: { children: Snippet } = $props();
  const workspace = provideRepositoryWorkspace();
  initialiseAuth();

  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const active = $derived(repositorySectionFromPath(page.url.pathname, page.url.searchParams.get('view')));
  let repository = $state<Repository | null>(null);
  let permissions = $state<RepositoryPermissions | null>(null);
  const repoHref = $derived(`/${encodeURIComponent(repository?.owner ?? owner)}/${encodeURIComponent(repository?.slug ?? slug)}`);
  const settings = $derived(workspace.settings?.id === repository?.id ? workspace.settings : undefined);
  const issuesEnabled = $derived(settings?.issues_enabled ?? repository?.issues_enabled ?? false);
  const pullsEnabled = $derived(settings?.pulls_enabled ?? repository?.pulls_enabled ?? false);

  $effect(() => {
    const signedIn = authState.isAuthenticated;
    repository = null;
    permissions = null;
    if (authState.status === 'loading' || !owner || !slug) return;
    let current = true;
    void workspace.repository(owner, slug).then(async (value) => {
      if (!current) return;
      repository = value;
      if (!signedIn) return;
      const result = await workspace.permissions(value.id).catch(() => null);
      if (current) permissions = result;
    }).catch(() => {
      // Keep route-specific loading/permission messages in the content.
      // Don't show navigation for a repository the caller couldn't resolve.
    });
    return () => { current = false; };
  });
</script>

<div class="repository-shell" class:repository-shell--ready={repository !== null}>
  {#if repository}
    <aside class="repository-sidebar" aria-label="Project">
      <RepositoryNav owner={repository.owner} repo={repository.slug} {active} {issuesEnabled} {pullsEnabled}
        canAdmin={permissions?.can_admin === true} openIssuesCount={workspace.openIssueCount(repository.id)} />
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
          <span aria-current="page">{repositorySectionLabels[active]}</span>
        {/if}
      </nav>
    {/if}
    {@render children()}
  </div>
</div>

<style>
  .repository-shell { --repo-border: var(--color-line-1); padding: var(--space-3); min-height: 82vh; }
  .repository-shell--ready { display: grid; grid-template-columns: clamp(160px, 10vw, 218px) minmax(0, 1fr); gap: var(--space-3); }
  .repository-sidebar { align-self: start; position: sticky; top: var(--space-4); padding: var(--space-2) 0; min-width: 0; }
  .repository-workspace { min-width: 0; }
  .repository-shell--ready > .repository-workspace { border: 1px solid var(--repo-border); border-radius: var(--radius-panel); background: var(--color-surface-1); padding: var(--space-3); }
  .repository-breadcrumb { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; min-width: 0; font: var(--type-caption) var(--font-ui); color: var(--color-ink-3); overflow-wrap: anywhere; }
  .repository-breadcrumb a { color: var(--color-ink-2); }
  .repository-breadcrumb [aria-current] { color: var(--color-ink-1); }
  .repository-shell :global(:is(a, button, summary):focus-visible) { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  @media (max-width: 840px) {
    .repository-shell--ready { display: block; padding: var(--space-2); }
    .repository-sidebar { position: static; }
    .repository-shell--ready > .repository-workspace { padding: var(--space-2); }
  }
</style>
