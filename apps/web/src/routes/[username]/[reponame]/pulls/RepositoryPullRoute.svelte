<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import PullRequestComposer from '$lib/components/PullRequestComposer.svelte';
  import PullRequestDetail from '$lib/components/PullRequestDetail.svelte';
  import DashboardSubpage from '$lib/dashboard/DashboardSubpage.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  let { mode }: { mode: 'new' | 'view' } = $props();
  const workspace = useRepositoryWorkspace();
  initialiseAuth();

  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const requestedHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}`);
  let repository = $state<{ id: string; href: string }>();
  let error = $state('');
  let retry = $state(0);

  $effect(() => {
    const currentOwner = owner;
    const currentSlug = slug;
    const currentMode = mode;
    void retry;
    error = '';
    repository = undefined;
    if (authState.status === 'anonymous' && currentMode === 'new') {
      const returnTo = page.url.pathname + page.url.search;
      void goto(`${resolve('/sign-in')}?${new URLSearchParams({ return_to: returnTo })}`, { replaceState: true });
    } else if (authState.status !== 'loading' && currentOwner && currentSlug) {
      let active = true;
      void workspace.repository(currentOwner, currentSlug).then(async (repo) => {
        if (!active) return;
        if (currentMode === 'new') {
          const permissions = await workspace.permissions(repo.id);
          if (!active) return;
          if (permissions.archived || repo.archived) throw new Error('This repository is archived.');
          if (!permissions.pulls_enabled || !repo.pulls_enabled) throw new Error('Pull requests are disabled for this repository.');
          if (!permissions.can_write) throw new Error('You need write access to create a pull request in this repository.');
        }
        repository = { id: repo.id, href: `/${encodeURIComponent(repo.owner)}/${encodeURIComponent(repo.slug)}` };
      }).catch((cause: unknown) => {
        if (active) error = cause instanceof Error ? cause.message : 'Unable to load the repository.';
      });
      return () => { active = false; };
    }
    return undefined;
  });
</script>

{#if error || !repository}
  <DashboardSubpage title={mode === 'new' ? 'New pull request' : 'Pull request'} backHref={`${requestedHref}?view=pulls`} backLabel="Pull requests">
    {#if error}
      <p role="alert">{error}</p>
      <button type="button" onclick={() => retry += 1}>Try again</button>
    {:else}
      <p role="status">Loading repository…</p>
    {/if}
  </DashboardSubpage>
{:else if mode === 'new'}
  {#key repository.id}
    <PullRequestComposer repositoryId={repository.id} repositoryHref={repository.href} />
  {/key}
{:else}
  {#key repository.id}
    <PullRequestDetail repositoryId={repository.id} repositoryHref={repository.href} />
  {/key}
{/if}
