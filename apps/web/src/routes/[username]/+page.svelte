<script lang="ts">
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { page } from '$app/state';
  import { untrack } from 'svelte';
  import { fetchOrganisationProfile, setOrganisationProfileVisibility, type OrganisationProfile } from '$lib/api/organisations';
  import { fetchOptionalReadme, type ReadmeResponse } from '$lib/api/lore';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import { createOrganisationProject, fetchOrganisationProjects, type Project } from '$lib/api/projects';
  import { fetchWorkDirectory, type WorkDirectoryEntry } from '$lib/api/work';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import OrganisationPublicView from '$lib/components/OrganisationPublicView.svelte';
  import OrganisationDetail from '$lib/dashboard/OrganisationDetail.svelte';

  initialiseAuth();
  const slug = $derived(page.params.username ?? '');
  const publicView = $derived(page.url.searchParams.get('view') === 'public');
  let profile = $state<OrganisationProfile>();
  let loading = $state(true);
  let missing = $state(false);
  let error = $state('');
  let retry = $state(0);
  let epoch = 0;
  let moreBusy = $state(false);
  let moreError = $state('');
  let memberRepos = $state<WorkDirectoryEntry[]>([]);
  let memberNext = $state<number | null>(null);
  let memberBusy = $state(false);
  let memberError = $state('');
  let saving = $state(false);
  let saveError = $state('');
  let saveMessage = $state('');
  let confirmPublish = $state(false);
  let projects = $state<Project[]>([]);
  let projectsBusy = $state(false);
  let projectError = $state('');
  let newProject = $state(false);
  let projectName = $state('');
  let projectSaving = $state(false);
  const projectSlug = $derived(projectName.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, ''));

  async function loadProjects(id: string, request: number, signal?: AbortSignal) {
    projectsBusy = true;
    projectError = '';
    try {
      const entries = await fetchOrganisationProjects(id, signal);
      if (request === epoch) projects = entries;
    } catch {
      if (request === epoch) projectError = 'Could not load projects.';
    } finally {
      if (request === epoch) projectsBusy = false;
    }
  }

  async function saveProject(event: SubmitEvent, id: string) {
    event.preventDefault();
    if (!projectSlug || projectSaving) return;
    const request = epoch;
    projectSaving = true;
    projectError = '';
    try {
      const created = await createOrganisationProject(id, projectName.trim(), projectSlug);
      if (request !== epoch) return;
      projects = [...projects, created];
      projectName = '';
      newProject = false;
    } catch (cause) {
      if (request === epoch) projectError = cause instanceof Error ? cause.message : 'Could not create the project.';
    } finally {
      projectSaving = false;
    }
  }

  let profileReadme = $state<ReadmeResponse>();
  let readmeLoading = $state(false);
  let readmeError = $state(false);

  async function loadReadme(id: string, request: number, signal?: AbortSignal) {
    readmeLoading = true;
    readmeError = false;
    try {
      const contents = await fetchOptionalReadme(id, signal);
      if (request === epoch) profileReadme = contents;
    } catch {
      if (request === epoch) readmeError = true;
    } finally {
      if (request === epoch) readmeLoading = false;
    }
  }
  const canonical = $derived(page.url.pathname);

  $effect(() => {
    const name = slug;
    const isPublic = publicView;
    void retry;
    // The API uses the session independently; this makes auth transitions reload the view.
    void authState.user?.id;
    const controller = new AbortController();
    const request = ++epoch;
    loading = true;
    missing = false;
    profile = undefined;
    profileReadme = undefined;
    projects = [];
    projectsBusy = false;
    projectError = '';
    newProject = false;
    projectName = '';
    readmeError = false;
    readmeLoading = false;
    error = '';
    moreBusy = false;
    moreError = '';
    memberRepos = [];
    memberNext = null;
    memberBusy = false;
    memberError = '';
    saveError = '';
    saveMessage = '';
    confirmPublish = false;
    void fetchOrganisationProfile(name, isPublic, 0, controller.signal)
      .then((result) => {
        if (request !== epoch) return;
        profile = result;
        missing = !result;
        if (result?.readme_repository) void loadReadme(result.readme_repository.id, request, controller.signal);
        if (result?.view === 'member' && result.member_organisation_id) {
          if (result.can_create_project) void loadProjects(result.member_organisation_id, request, controller.signal);
          untrack(() => void loadMemberRepositories(result.member_organisation_id ?? '', 0, request));
        }
      })
      .catch(() => { if (request === epoch && !controller.signal.aborted) error = 'Could not load the organisation.'; })
      .finally(() => { if (request === epoch && !controller.signal.aborted) loading = false; });
    return () => { epoch++; controller.abort(); };
  });

  async function loadMemberRepositories(id: string, offset: number, request = epoch) {
    if (memberBusy) return;
    memberBusy = true;
    memberError = '';
    try {
      const result = await fetchWorkDirectory('organisation', id, offset);
      if (request !== epoch) return;
      memberRepos = offset === 0 ? result.items : [...memberRepos, ...result.items];
      memberNext = result.next_offset;
    } catch {
      if (request === epoch) memberError = 'Could not load repositories.';
    } finally {
      if (request === epoch) memberBusy = false;
    }
  }

  async function loadPublicMore() {
    if (!profile || profile.next_offset === null || moreBusy) return;
    const { slug: name, next_offset: offset } = profile;
    const request = epoch;
    moreBusy = true;
    moreError = '';
    try {
      const result = await fetchOrganisationProfile(name, true, offset);
      if (epoch !== request) return;
      if (!result || result.view !== 'public') {
        profile = undefined;
        missing = true;
        return;
      }
      profile = { ...result, readme_repository: profile?.readme_repository, repositories: [...(profile?.repositories ?? []), ...result.repositories] };
    } catch {
      if (request === epoch) moreError = 'Could not load more repositories.';
    } finally {
      if (request === epoch) moreBusy = false;
    }
  }

  async function changeVisibility(published: boolean) {
    const id = profile?.member_organisation_id;
    if (!id || !profile?.can_publish || saving) return;
    const request = epoch;
    saving = true;
    saveError = '';
    saveMessage = '';
    try {
      await setOrganisationProfileVisibility(id, published);
      if (request !== epoch || !profile) return;
      profile = { ...profile, published };
      confirmPublish = false;
      saveMessage = published ? 'Public profile published.' : 'Public profile unpublished.';
    } catch (cause) {
      if (request === epoch) saveError = cause instanceof Error ? cause.message : 'Could not change profile visibility.';
    } finally {
      saving = false;
    }
  }
</script>

<svelte:head><title>{profile?.name ?? 'Organisation'} · SourceLab</title></svelte:head>

{#snippet readme()}
  {#if profile?.readme_repository}
    {@const repo = profile.readme_repository}
    {#if profileReadme || readmeLoading || readmeError}
      <section class="readme" aria-label="Organisation README">
        <h2>README</h2>
        {#if profileReadme}
          <MarkdownView source={profileReadme.content} repository={{
            repositoryHref: repo.href, repositoryId: repo.id, path: profileReadme.path, revision: profileReadme.revision,
          }} />
        {:else if readmeLoading}
          <p role="status">Loading README…</p>
        {:else}
          <p role="alert">Could not load the organisation README.</p>
          <button type="button" onclick={() => void loadReadme(repo.id, epoch)}>Try again</button>
        {/if}
      </section>
    {/if}
  {/if}
{/snippet}

<div class="workspace">
  {#if loading}
    <p role="status">Loading organisation…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => retry++}>Try again</button>
  {:else if missing}
    <h1>Organisation not found</h1>
    <p>This organisation may not exist or may not be visible to you.</p>
    <a href="/explore">Explore SourceLab</a>
  {:else if profile}
    {#if profile.member_organisation_id}
      <nav class="viewer" aria-label="Organisation view">
        <span>View as</span>
        <a href={canonical} aria-current={profile.view === 'member' ? 'page' : undefined}>Member</a>
        <a href={`${canonical}?view=public`} aria-current={profile.view === 'public' ? 'page' : undefined}>Public</a>
      </nav>
    {/if}
    {#if profile.view === 'public'}
      <OrganisationPublicView name={profile.name} slug={profile.slug} repositories={profile.repositories}
        hasMore={profile.next_offset !== null} loadingMore={moreBusy} {moreError} onLoadMore={loadPublicMore}
        preview={Boolean(profile.member_organisation_id)} {readme} />
      {#if profile.member_organisation_id && !profile.published}<p>This is a preview. Visitors can’t see this profile until an owner publishes it.</p>{/if}
    {:else if profile.member_organisation_id}
      {@const id = profile.member_organisation_id}
      <header class="identity">
        <p>Organisation</p>
        <h1>{profile.name}</h1>
        <p>/{profile.slug}</p>
      </header>
      {@render readme()}
      <div class="columns">
        {#key id}
          <OrganisationDetail {id} standalone>
            <div class="repo-heading">
              <h2>Repositories</h2>
              {#if profile?.can_create_project}
                {#if projects[0] && instanceInfo.canCreateRepository}<a class="repo-action" href={`/repositories/new?project=${encodeURIComponent(projects[0].id)}`}>New repository</a>{/if}
                <button type="button" aria-expanded={newProject} onclick={() => { newProject = !newProject; }}>{newProject ? 'Cancel' : 'New project'}</button>
              {/if}
            </div>
            {#if newProject}
              <form class="new-project" onsubmit={(event) => void saveProject(event, id)}>
                <label>Project name <input bind:value={projectName} required maxlength="255" disabled={projectSaving} /></label>
                <button type="submit" disabled={!projectSlug || projectSaving}>{projectSaving ? 'Creating…' : 'Create project'}</button>
              </form>
            {:else if profile?.can_create_project && !projectsBusy && !projectError && !projects.length}
              <p>Create a project before adding repositories to this organisation.</p>
            {/if}
            {#if projectError}
              <p role="alert">{projectError}</p>
              {#if !newProject}<button type="button" onclick={() => void loadProjects(id, epoch)}>Retry loading projects</button>{/if}
            {/if}
            {#if memberRepos.length}
              <ul>
                {#each memberRepos as repo (repo.id)}
                  <li><div><a href={repo.href}>{repo.title}</a><p>{repo.context}{repo.description ? ` · ${repo.description}` : ''}</p></div><span class="badge">{repo.state}</span></li>
                {/each}
              </ul>
            {:else if !memberBusy && !memberError}
              <p>No repositories to show in this organisation.</p>
            {/if}
            {#if memberBusy}<p role="status">Loading repositories…</p>{/if}
            {#if memberError}<p role="alert">{memberError}</p>{/if}
            {#if memberNext !== null || memberError}
              <button type="button" disabled={memberBusy} onclick={() => void loadMemberRepositories(id, memberNext ?? 0)}>{memberError ? 'Try again' : 'Load more repositories'}</button>
            {/if}
          </OrganisationDetail>
        {/key}
        <aside aria-label="Organisation information">
          <h2>About</h2>
          <p>Public profile: <strong>{profile.published ? 'Published' : 'Not published'}</strong></p>
          <a href="/dashboard/directory">All organisations</a>
          <a href={`/dashboard/invitations?organisation=${encodeURIComponent(id)}`}>Organisation invitations</a>
          {#if profile.can_publish}
            <div class="visibility">
              <h3>Profile visibility</h3>
              <p>Publishing displays the organisation name and public repositories. Private repositories, memberships and teams stay private.</p>
              {#if profile.published}
                <button type="button" disabled={saving} onclick={() => void changeVisibility(false)}>Unpublish profile</button>
              {:else if confirmPublish}
                <button type="button" disabled={saving} onclick={() => void changeVisibility(true)}>Confirm publishing</button>
                <button type="button" disabled={saving} onclick={() => { confirmPublish = false; }}>Cancel</button>
              {:else}
                <button type="button" disabled={saving} onclick={() => { confirmPublish = true; }}>Publish profile</button>
              {/if}
              {#if saveError}<p role="alert">{saveError}</p>{/if}
              {#if saveMessage}<p role="status">{saveMessage}</p>{/if}
            </div>
          {/if}
        </aside>
      </div>
    {/if}
  {/if}
</div>

<style>
  .workspace { max-width: 76rem; margin-inline: auto; min-width: 0; padding: clamp(1rem, 3vw, 2rem); }
  .viewer { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-1); margin-block-end: var(--space-4); }
  .viewer span { margin-inline-end: var(--space-2); color: var(--color-ink-2); }
  .viewer a[aria-current='page'] { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .viewer a, button { padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); text-decoration: none; }
  .identity, aside { border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); padding: var(--space-5); background: var(--color-surface-1); overflow-wrap: anywhere; }
  .identity { background: linear-gradient(125deg, var(--color-surface-selected), var(--color-surface-1) 70%); }
  .identity p, li p, aside p { color: var(--color-ink-2); }
  .identity h1, .identity p { margin: 0 0 var(--space-1); }
  .columns { display: grid; grid-template-columns: minmax(0, 1fr) minmax(15rem, 22rem); gap: var(--space-5); align-items: start; margin-block-start: var(--space-5); }
  aside { display: grid; gap: var(--space-2); grid-column: 2; grid-row: 1 / span 4; }
  aside h2, aside p, .visibility h3, li p { margin: 0; }
  .visibility { display: flex; flex-wrap: wrap; gap: var(--space-2); padding-block-start: var(--space-4); margin-block-start: var(--space-3); border-top: 1px solid var(--color-line-1); }
  .visibility h3, .visibility p { flex: 0 0 100%; }
  ul { list-style: none; margin: 0; padding: 0; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  li { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); flex-wrap: wrap; padding: var(--space-3); overflow-wrap: anywhere; }
  li + li { border-top: 1px solid var(--color-line-1); }
  li a { font-weight: 650; }
  .repo-heading, .new-project { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; margin-block-end: var(--space-3); }
  .repo-heading h2 { margin: 0 auto 0 0; }
  .repo-action, .new-project input { padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); }
  .new-project input { max-width: 100%; color: var(--color-ink-1); background: var(--color-surface-1); }
  .readme { margin-block: var(--space-4); padding: var(--space-4); overflow-wrap: anywhere; min-width: 0; border-radius: var(--radius-panel); border: 1px solid var(--color-line-1); }
  .readme h2 { margin-block: 0 var(--space-3); }
  .badge { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-pill); }
  button { background: var(--color-surface-1); color: var(--color-ink-1); cursor: pointer; }
  button:disabled { opacity: .6; cursor: not-allowed; }
  @media (max-width: 780px) { .columns { grid-template-columns: minmax(0, 1fr); } aside { grid-column: auto; grid-row: auto; } }
</style>
