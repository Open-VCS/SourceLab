<script lang="ts">
  import { goto } from '$app/navigation';

  import { createRepository } from '$lib/api/create-repo';
  import { repositoryLicenses, type RepositoryLicense } from '$lib/api/repository-initialization';
  import { fetchUserDefaultProject } from '$lib/api/projects';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';

  export const prerender = false;

  initialiseAuth();

  let projectName = $state('');
  let description = $state('');
  let initializeReadme = $state(false);
  let license = $state<RepositoryLicense>('');
  let chosenVisibility = $state<'public' | 'private'>();
  const visibility = $derived(chosenVisibility ?? instanceInfo.defaultRepositoryVisibility);
  let loading = $state(false);
  let error = $state<string | null>(null);
  let defaultProject = $state<{ id: string; name: string } | null>(null);

  $effect(() => {
    if (authState.status === 'anonymous') {
      goto('/sign-in', { replaceState: true });
    }
  });

  $effect(() => {
    if (!authState.isAuthenticated) return;
    fetchUserDefaultProject()
      .then((project) => {
        defaultProject = project;
      })
      .catch(() => {});
  });

  const slug = $derived(
    projectName.toLowerCase().replace(/[^a-z0-9._-]/g, '-').replace(/-+/g, '-'),
  );
  const isValid = $derived(slug.length > 0 && slug.length <= 255);

  const handleSubmit = async (): Promise<void> => {
    if (!defaultProject || !isValid) return;
    loading = true;
    error = null;
    try {
      const created = await createRepository(defaultProject.id, slug, visibility, description, { initializeReadme, license });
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

{#if authState.status === 'loading'}
  <div class="loading">Loading…</div>
{:else if authState.isAuthenticated && defaultProject}
  <main class="create-page">
    <header class="create-header">
      <h1><Icon name="folder" /> Create a new repository</h1>
      <p class="create-description">
        Repositories contain a project's files and version history.
      </p>
    </header>

    <form class="create-form" onsubmit={(event) => { event.preventDefault(); void handleSubmit(); }}>
      <section class="form-section" aria-labelledby="general-heading">
        <h2 id="general-heading">General</h2>
        <div class="owner-name-row">
          <div class="form-field form-field--owner">
            <span>Owner *</span>
            <span class="owner-display">
              <span class="owner-avatar">{authState.user?.username?.slice(0, 1).toUpperCase()}</span>
              <span>{defaultProject.name}</span>
            </span>
          </div>
          <span class="separator" aria-hidden="true">/</span>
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
              <span>Choose who can see and commit to this repository.</span>
            </span>
            <select value={visibility} aria-label="Repository visibility" onchange={(event) => {
              chosenVisibility = event.currentTarget.value === 'public' ? 'public' : 'private';
            }}>
              <option value="public">Public</option>
              <option value="private">Private</option>
            </select>
          </label>
        </div>
      </section>

      <section class="form-section" aria-labelledby="initialize-heading">
        <h2 id="initialize-heading">Initialize repository</h2>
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
      </section>

      {#if error}
        <p class="form-error" role="alert">{error}</p>
      {/if}

      <div class="form-actions">
        <a class="button button--secondary" href="/dashboard">Cancel</a>
        <button type="submit" class="button button--primary" disabled={loading || !isValid}>
          {loading ? 'Creating…' : 'Create repository'}
        </button>
      </div>
    </form>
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
  .form-section h2 { margin: 0 0 var(--space-5); padding-bottom: var(--space-3); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .owner-name-row { display: flex; align-items: flex-end; gap: var(--space-3); }
  .form-field { display: grid; gap: var(--space-2); }
  .form-field > span:first-child { color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); }
  .form-field--owner { flex: 0 0 auto; }
  .form-field--name { flex: 1; }
  .owner-display { display: flex; align-items: center; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .owner-avatar { display: grid; width: 24px; height: 24px; place-items: center; border-radius: var(--radius-control); background: var(--color-signal-subtle); color: var(--color-signal-1); font: 600 var(--type-caption) var(--font-ui); }
  .separator { padding-bottom: var(--space-2); color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .form-field input, .form-field textarea { min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .form-field textarea { resize: vertical; }
  .form-field input:focus, .form-field textarea:focus, .config-row select:focus, .config-row input:focus, .button:focus { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .field-help { margin: var(--space-2) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .char-count { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .config-card { padding: var(--space-5); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .initialization-options { display: grid; gap: var(--space-5); }
  .config-row input[type="checkbox"] { accent-color: var(--color-signal-1); width: 20px; height: 20px; flex: none; }
  .config-row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); }
  .config-label { display: grid; gap: var(--space-1); }
  .config-label strong { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .config-label span { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .config-row select { min-height: 36px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .form-error { color: var(--color-status-error); font: var(--type-body) var(--font-ui); }
  .form-actions { display: flex; justify-content: flex-end; gap: var(--space-3); padding-top: var(--space-6); border-top: 1px solid var(--color-line-1); }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 40px; padding: var(--space-2) var(--space-5); border: 1px solid transparent; border-radius: var(--radius-control); font: 500 var(--type-body) var(--font-ui); text-decoration: none; cursor: pointer; }
  .button--secondary { border-color: var(--color-line-2); color: var(--color-ink-2); background: var(--color-surface-2); }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); }
  .button:disabled { border-color: var(--color-line-1); color: var(--color-ink-disabled); background: var(--color-surface-2); cursor: not-allowed; }
  @media (max-width: 640px) { .create-page { width: calc(100% - var(--space-6) * 2); } .owner-name-row { flex-direction: column; align-items: stretch; } .separator { display: none; } .config-row { align-items: stretch; flex-direction: column; } .config-row select, .button { width: 100%; } .form-actions { display: grid; grid-template-columns: 1fr; } }
</style>
