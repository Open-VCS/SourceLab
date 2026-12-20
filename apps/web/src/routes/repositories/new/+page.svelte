<script lang="ts">
  import { goto } from '$app/navigation';

  import { createRepository } from '$lib/api/create-repo';
  import { fetchRepositoryDestinations, type RepositoryDestination } from '$lib/api/projects';
  import { repositoryLicenses, type RepositoryLicense } from '$lib/api/repository-initialization';
  import { fetchRepositoryTemplate, type RepositoryTemplateSource } from '$lib/api/repository-templates';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import RepositoryTemplatePicker from './RepositoryTemplatePicker.svelte';
  import './repository-create.css';

  let { data }: { data?: { project: string | null; template?: string | null } } = $props();

  initialiseAuth();

  let projectName = $state('');
  let description = $state('');
  let initializeReadme = $state(false);
  let license = $state<RepositoryLicense>('');
  let chosenVisibility = $state<{ project: string; value: 'public' | 'private' }>();
  let loading = $state(false);
  let error = $state<string | null>(null);
  let destinations = $state<RepositoryDestination[]>([]);
  let projectId = $state('');
  const selectedProject = $derived(destinations.find((item) => item.id === projectId));
  const destinationVisibility = $derived(selectedProject?.default_visibility ?? instanceInfo.defaultRepositoryVisibility);
  const canMakePublic = $derived(!selectedProject?.require_private && instanceInfo.canMakeRepositoryPublic);
  const publicPolicy = $derived(selectedProject?.require_private
    ? "This Team requires private repositories."
    : "Only instance administrators can make repositories public on this instance.");
  const visibility = $derived(canMakePublic
    ? (chosenVisibility?.project === projectId ? chosenVisibility?.value : undefined) ?? destinationVisibility
    : 'private');

  let destinationState = $state<'loading' | 'ready' | 'error'>('loading');
  let destinationError = $state('');
  let retry = $state(0);
  let verifiedTemplate = $state<RepositoryTemplateSource>();
  let templateError = $state('');
  let templateRetry = $state(0);
  let pickedTemplate = $state<string>();
  let pickerOpen = $state(false);
  const templateRequested = $derived(pickedTemplate ?? data?.template ?? '');
  const template = $derived(verifiedTemplate?.repository_id === templateRequested ? verifiedTemplate : undefined);
  const chooseTemplate = (id: string): void => {
    pickedTemplate = id;
    pickerOpen = false;
    error = null;
  };
  $effect(() => {
    const id = templateRequested;
    void templateRetry;
    verifiedTemplate = undefined;
    templateError = '';
    if (!id || !authState.isAuthenticated || !instanceInfo.ready || !instanceInfo.canCreateRepository) return;
    const controller = new AbortController();
    void fetchRepositoryTemplate(id, controller.signal).then((source) => {
      if (!controller.signal.aborted) verifiedTemplate = source;
    }).catch((reason: unknown) => {
      if (!controller.signal.aborted) templateError = reason instanceof Error ? reason.message : 'Template unavailable.';
    });
    return () => controller.abort();
  });

  $effect(() => {
    if (authState.status === 'anonymous') {
      goto('/sign-in', { replaceState: true });
    }
  });

  const loadDestinations = async (requested: string | null | undefined, signal: AbortSignal): Promise<void> => {
    destinationState = 'loading';
    destinationError = '';
    try {
      const projects = await fetchRepositoryDestinations(signal);
      if (signal.aborted) return;
      destinations = projects;
      projectId = requested ? projects.find((project) => project.id === requested)?.id ?? '' :
        projects.find((project) => project.personal_default)?.id ?? projects[0]?.id ?? '';
      destinationState = 'ready';
    } catch (cause: unknown) {
      if (!signal.aborted) {
        destinationError = cause instanceof Error ? cause.message : '';
        destinationState = 'error';
      }
    }
  };

  $effect(() => {
    void retry;
    if (!authState.isAuthenticated || !instanceInfo.ready || !instanceInfo.canCreateRepository) return;
    const controller = new AbortController();
    void loadDestinations(data?.project, controller.signal);
    return () => controller.abort();
  });

  const slug = $derived(
    projectName.toLowerCase().replace(/[^a-z0-9._-]/g, '-').replace(/-+/g, '-'),
  );
  const profileVisibility = $derived(slug === '.sourcelab' ? 'public' : slug === '.sourcelab-private' ? 'private' : undefined);
  const publicProfileBlocked = $derived(profileVisibility === 'public' && !canMakePublic);
  const isValid = $derived(slug.length > 0 && slug.length <= 255);
  const templateBlocked = $derived(Boolean(templateRequested && (!template || profileVisibility || slug.endsWith('.wiki'))));

  const handleSubmit = async (): Promise<void> => {
    if (!instanceInfo.canCreateRepository || loading || destinationState !== 'ready' || !projectId || !isValid || publicProfileBlocked || templateBlocked) return;
    loading = true;
    error = null;
    try {
      const created = await createRepository({ projectId, slug, visibility: profileVisibility ?? visibility, description, initial: template ? undefined : { initializeReadme, license }, template, governingAccessGroupID: selectedProject?.governing_access_group_id });
      await goto(`/${created.owner}/${created.slug}`);
    } catch (reason: unknown) {
      error = reason instanceof Error ? reason.message : 'Failed to create repository';
    } finally {
      loading = false;
    }
  };
</script>

<svelte:head>
  <title>Create a new repository — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || !instanceInfo.ready}
  <div class="loading">Loading…</div>
{:else if authState.isAuthenticated}
  <main class="create-page">
    <header class="create-header">
      <h1><Icon name="folder" /> Create a new repository</h1>
      <p class="create-description">
        Repositories contain a project's files and version history.
      </p>
    </header>

    {#if !instanceInfo.canCreateRepository}
      <p role="status">{instanceInfo.readOnly
        ? 'This SourceLab instance is read-only. New repositories cannot be created.'
        : 'Only instance administrators can create repositories on this instance.'}</p>
      <a class="button button--secondary" href="/dashboard">Back to Your work</a>
    {:else}
    <form class="create-form" onsubmit={(event) => { event.preventDefault(); void handleSubmit(); }}>
      <section class="form-section" aria-labelledby="general-heading">
        <h2 id="general-heading">General</h2>
        <div class="project-field">
          <label class="form-field">
            <span>Project *</span>
            <select bind:value={projectId} required aria-describedby="project-help" disabled={destinationState !== 'ready' || !destinations.length || loading}>
              {#if destinationState === 'loading'}
                <option value="">Loading projects…</option>
              {:else if destinationState === 'error'}
                <option value="">Projects unavailable</option>
              {:else if !destinations.length}
                <option value="">No available projects</option>
              {:else}
                <option value="" disabled>Select a project</option>
                {#each destinations as project (project.id)}
                  <option value={project.id}>{project.personal_default ? `${project.name} (personal)` : `${project.team_name} (${project.team_slug}) / ${project.name} (${project.slug})`}</option>
                {/each}
              {/if}
            </select>
          </label>
          {#if destinationState === 'error'}
            <p class="form-error" role="alert">Could not load projects.{destinationError ? ` ${destinationError}` : ''}</p>
            <button type="button" class="button button--secondary" onclick={() => { retry += 1; }}>Retry loading projects</button>
          {:else if destinationState === 'ready' && !destinations.length}
            <p class="field-help" role="status">You need an eligible project: team Maintainer or Owner access, or a named creation grant through an access group in a governed project.</p>
          {/if}
          <p id="project-help" class="field-help">{#if selectedProject?.governing_access_group_id}
            This is a repository governed by <strong>{selectedProject.governing_access_group_name}</strong>. You will be its repository owner. Existing team access is not changed.
          {:else}
            Choose where this repository belongs.
          {/if}</p>
        </div>
        <div>
          <label class="form-field form-field--name">
            <span>Repository name *</span>
            <input
              type="text"
              bind:value={projectName}
              required
              maxlength="255"
              placeholder="my-awesome-repo"
              aria-describedby="name-help"
            />
          </label>
        </div>
        <p id="name-help" class="field-help">
          Great repository names are short and memorable.
          {#if projectName}
            Your repository will be: <strong>{slug}</strong>
          {/if}
        </p>

        <label class="form-field">
          <span>Description</span>
          <textarea bind:value={description} rows="3" placeholder="Optional description" maxlength="350"></textarea>
          <span class="char-count">{description.length} / 350 characters</span>
        </label>
      </section>

      <section class="form-section" aria-labelledby="configuration-heading">
        <h2 id="configuration-heading">Configuration</h2>
        <div class="config-card">
          <label class="config-row">
            <span class="config-label">
              <strong>Choose visibility *</strong>
              <span>{profileVisibility ? `This reserved team README repository is always ${profileVisibility}.` : selectedProject ? `Default for this destination: ${destinationVisibility}. Choose who can see this repository.` : 'Choose who can see this repository.'}</span>
              {#if !canMakePublic}
                <span id="repository-public-policy">{publicPolicy}</span>
              {/if}
            </span>
            <select value={profileVisibility ?? visibility} disabled={Boolean(profileVisibility)} aria-label="Repository visibility"
              aria-describedby={canMakePublic ? undefined : 'repository-public-policy'} onchange={(event) => {
              chosenVisibility = { project: projectId, value: event.currentTarget.value === 'public' ? 'public' : 'private' };
            }}>
              <option value="public" disabled={!canMakePublic}>Public</option>
              <option value="private">Private</option>
            </select>
          </label>
        </div>
      </section>

      <section class="form-section" aria-labelledby="initialize-heading">
        <h2 id="initialize-heading">Initialize repository</h2>
        <div>
          <button class="button button--secondary" type="button" disabled={loading} aria-haspopup="dialog" onclick={() => { pickerOpen = true; }}>
            {templateRequested ? 'Change template' : 'Browse templates'}
          </button>
        </div>
        {#if templateRequested}
          {#if template}
            <p>Copy files from <a href={`/${encodeURIComponent(template.owner)}/${encodeURIComponent(template.slug)}`}>{template.owner}/{template.slug}</a> at <code>{template.revision.slice(0, 12)}</code>.</p>
            <p class="field-help">The new repository starts with its own history. The source README and license are copied if present.</p>
            {#if profileVisibility || slug.endsWith('.wiki')}<p class="form-error" role="alert">Templates cannot initialize a Team profile or wiki repository.</p>{/if}
          {:else if templateError}
            <p class="form-error" role="alert">{templateError}</p>
            <button type="button" class="button button--secondary" onclick={() => { templateRetry++; }}>Reload template</button>
          {:else}
            <p role="status">Verifying template revision…</p>
          {/if}
          {#if pickedTemplate !== undefined && !data?.template}
            <button class="button button--secondary" type="button" disabled={loading} onclick={() => { pickedTemplate = undefined; error = null; }}>Create without this template</button>
          {:else}
            <a href={`/repositories/new${data?.project ? `?${new URLSearchParams({ project: data.project })}` : ''}`}>Create without this template</a>
          {/if}
        {:else}
        <div class="config-card initialization-options">
          <label class="config-row">
            <span class="config-label">
              <strong>Add a README</strong>
              <span>Start with a README.md using the repository name and description.</span>
            </span>
            <input type="checkbox" bind:checked={initializeReadme} disabled={loading} />
          </label>
          <label class="config-row">
            <span class="config-label">
              <strong>License</strong>
              <span>Add a LICENSE file to the initial commit, or leave it out.</span>
            </span>
            <select bind:value={license} aria-label="License" disabled={loading}>
              {#each repositoryLicenses as option (option.id)}
                <option value={option.id}>{option.name}</option>
              {/each}
            </select>
          </label>
        </div>
        {/if}
      </section>

      {#if error}
        <p class="form-error" role="alert">{error}</p>
      {/if}

      <div class="form-actions">
        <a class="button button--secondary" href="/dashboard">Cancel</a>
        <button type="submit" class="button button--primary" disabled={loading || !isValid || publicProfileBlocked || templateBlocked || destinationState !== 'ready' || !projectId}>
          {loading ? 'Creating…' : 'Create repository'}
        </button>
      </div>
    </form>
    {#if pickerOpen}
      <RepositoryTemplatePicker onchoose={chooseTemplate} onclose={() => { pickerOpen = false; }} />
    {/if}
    {/if}
  </main>
{/if}

<style>
  .create-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .loading { display: grid; min-height: 40vh; place-items: center; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .create-header { margin-bottom: var(--space-8); }
  .create-header h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .create-header h1 :global(svg) { color: var(--color-signal-1); }
  .create-description { margin: var(--space-3) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .create-form { display: grid; gap: var(--space-8); }
  .form-section h2 { margin: 0 0 var(--space-5); padding-bottom: var(--space-3); border-bottom: var(--border-width) solid var(--color-line-1); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .project-field { margin-bottom: var(--space-4); min-width: 0; }
  .form-field { display: grid; gap: var(--space-2); min-width: 0; }
  .form-field > span:first-child { color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); }
  .form-field input, .form-field textarea, .form-field select { box-sizing: border-box; min-width: 0; width: 100%; min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .form-field select { text-overflow: ellipsis; }
  .form-field textarea { resize: vertical; }
  .form-field input:focus, .form-field textarea:focus, .form-field select:focus, .config-row select:focus, .config-row input:focus { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .field-help { margin: var(--space-2) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .form-section > .form-field { margin-top: var(--space-4); }
  .char-count { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .config-card { padding: var(--space-5); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .initialization-options { display: grid; gap: var(--space-5); }
  .config-row input[type="checkbox"] { accent-color: var(--color-signal-1); width: 20px; height: 20px; flex: none; }
  .config-row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); }
  .config-label { display: grid; gap: var(--space-1); }
  .config-label strong { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .config-label span { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .config-row select { min-height: 36px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .form-error { color: var(--color-status-error); font: var(--type-body) var(--font-ui); }
  .form-actions { display: flex; justify-content: flex-end; gap: var(--space-3); padding-top: var(--space-6); border-top: var(--border-width) solid var(--color-line-1); }
  @media (max-width: 640px) { .create-page { width: calc(100% - var(--space-6) * 2); } .config-row { align-items: stretch; flex-direction: column; } .config-row select, .form-actions > a, .form-actions > button { width: 100%; } .form-actions { display: grid; grid-template-columns: 1fr; } }
</style>
