<script lang="ts">
  import type { Snippet } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { fetchRepositorySettings, updateRepositorySettings, type RepositorySettings } from '$lib/api/settings';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';
  import type { RepositorySettingsSession } from './settings-session.svelte';
  import './repository-settings.css';

  let { title, description, children }: {
    title: string;
    description: string;
    children: Snippet<[RepositorySettingsSession]>;
  } = $props();

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const username = $derived(page.params.username);
  const reponame = $derived(page.params.reponame);
  let session = $state.raw<RepositorySettingsSession>();
  let error = $state('');

  const makeSession = (initial: RepositorySettings): RepositorySettingsSession => {
    let settings = $state.raw(initial);
    const id = initial.repository.id;
    const report = (value: RepositorySettings) => {
      settings = value;
      workspace.reportSettings(value.repository);
      return value;
    };

    return {
      get settings() { return settings; },
      get repositoryId() { return id; },
      get repositoryPath() {
        return `/${encodeURIComponent(settings.owner.username)}/${encodeURIComponent(settings.repository.slug)}`;
      },
      applyIconVersion(version) { report({ ...settings, repository: { ...settings.repository, icon_version: version } }); },
      async refresh() { report(await fetchRepositorySettings(id)); },
      async update(changes) { return report(await updateRepositorySettings(id, changes)); },
    };
  };

  $effect(() => {
    if (authState.status === 'anonymous') void goto('/sign-in', { replaceState: true });
  });

  $effect(() => {
    const owner = username;
    const slug = reponame;
    let active = true;
    session = undefined;
    error = '';
    if (authState.isAuthenticated && owner && slug) {
      void workspace.repository(owner, slug)
        .then((repository) => fetchRepositorySettings(repository.id))
        .then((settings) => {
          if (active) session = makeSession(settings);
        })
        .catch((cause: unknown) => {
          if (active) error = cause instanceof Error ? cause.message : 'Failed to load repository settings';
        });
    }
    return () => { active = false; };
  });
</script>

<svelte:head><title>{title} · {reponame} — VersionLab</title></svelte:head>

<div class="repository-settings-page">
  {#if error}
    <div class="state-page state-page--error" role="alert">
      <h1>Repository settings unavailable</h1>
      <p>{error}</p>
      <a class="text-link" href="/dashboard">Back to dashboard</a>
    </div>
  {:else if session}
    <header class="settings-header">
      <h1><Icon name="settings" /> {title}</h1>
      <p class="settings-subtitle">
        {description}
        {#if session.settings.repository.archived}<span class="archived-pill">Archived</span>{/if}
      </p>
    </header>
    <div class="settings-content">
      {#key session}
        {@render children(session)}
      {/key}
    </div>
  {:else}
    <div class="state-page" role="status">Loading repository settings…</div>
  {/if}
</div>
