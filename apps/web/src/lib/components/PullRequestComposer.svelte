<script lang="ts">
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { fetchRepository } from '$lib/api/repos';
  import { resolve } from '$app/paths';
  import { createPull, fetchPullBranches, fetchWorkAccess, type PullBranch, type WorkAccess } from '$lib/api/work';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import DashboardSubpage from '$lib/dashboard/DashboardSubpage.svelte';

  let { repositoryId, repositoryHref }: { repositoryId?: string; repositoryHref?: string } = $props();
  const backHref = $derived(repositoryHref ? `${repositoryHref}?view=pulls` : undefined);

  initialiseAuth();
  let repositories = $state<WorkAccess[]>([]);
  let next = $state<number | null>(null);
  let repository = $state('');
  let preset = $state<{ id: string; label: string } | null>(null);
  const initial = $derived({ repo: page.url.searchParams.get('repository') ?? '', source: page.url.searchParams.get('source') ?? '', target: page.url.searchParams.get('target') ?? '' });
  let branches = $state<PullBranch[]>([]);
  let source = $state('');
  let target = $state('');
  let title = $state('');
  let description = $state('');
  let draft = $state(false);
  let error = $state('');
  let branchError = $state('');
  let invalidField = $state<'pull-repository' | 'pull-source' | 'pull-target' | 'pull-title'>();
  let loading = $state(false);
  let branchLoading = $state(false);
  let saving = $state(false);
  let branchGeneration = 0;
  let alive = true;
  let previous: { data: string; id: string } | undefined;

  async function loadRepos(offset = 0) {
    loading = true;
    error = '';
    try {
      const data = await fetchWorkAccess('repositories', offset);
      if (!alive) return;
      repositories = offset ? [...repositories, ...data.items] : data.items;
      next = data.next_offset;
    } catch (cause: unknown) {
      if (alive) error = cause instanceof Error ? cause.message : 'Unable to load repositories.';
    } finally { if (alive) loading = false; }
  }

  async function selectRepository(id: string, sourceId = '', targetId = '') {
    const request = ++branchGeneration;
    branches = [];
    source = '';
    target = '';
    branchError = '';
    error = '';
    branchLoading = Boolean(id);
    if (!id) return;
    try {
      const data = await fetchPullBranches(id);
      if (alive && request === branchGeneration) {
        branches = data;
        source = data.some((item) => item.id === sourceId) ? sourceId : '';
        target = source !== targetId && data.some((item) => item.id === targetId) ? targetId : '';
      }
    } catch (cause: unknown) {
      if (alive && request === branchGeneration) branchError = cause instanceof Error ? cause.message : 'Unable to load Lore branches.';
    } finally { if (alive && request === branchGeneration) branchLoading = false; }
  }

  function clearInvalid(field: typeof invalidField): void {
    if (invalidField !== field) return;
    invalidField = undefined;
    error = '';
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (saving) return;
    error = '';
    invalidField = undefined;
    if (!repository) {
      invalidField = 'pull-repository';
      error = 'Choose a repository.';
    } else if (!title.trim()) {
      invalidField = 'pull-title';
      error = 'Enter a pull request title.';
    } else if (!source) {
      invalidField = 'pull-source';
      error = 'Choose a source branch.';
    } else if (!target || source === target) {
      invalidField = 'pull-target';
      error = 'Choose a target branch different from the source.';
    }
    if (invalidField) {
      document.getElementById(invalidField)?.focus();
      return;
    }
    saving = true;
    try {
      const payload = { title, description, source, target, ...(draft ? { draft: true } : {}) };
      const data = JSON.stringify([repository, payload]);
      if (previous?.data !== data) {
        // Web Crypto randomUUID requires HTTPS; random values also work
        // on ordinary LAN deployments served via plain HTTP.
        const bytes = crypto.getRandomValues(new Uint8Array(16));
        bytes[6] = ((bytes[6] ?? 0) & 0x0f) | 0x40;
        bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80;
        const hex = Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
        const id = [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-');
        previous = { data, id };
      }
      const pull = await createPull(repository, { ...payload, request_id: previous.id });
      if (alive) await goto(repositoryHref ? `${repositoryHref}/pulls/${encodeURIComponent(pull.id)}` : resolve('/dashboard/pulls/[id]', { id: pull.id }));
    } catch (cause: unknown) {
      if (alive) error = cause instanceof Error ? cause.message : 'Unable to create the pull request.';
    } finally { if (alive) saving = false; }
  }

  $effect(() => {
    alive = true;
    if (authState.status === 'anonymous') void goto(resolve('/sign-in'), { replaceState: true });
    else if (authState.isAuthenticated) {
      const { repo, source: sourceId, target: targetId } = initial;
      let current = true;
      if (repositoryId) {
        repository = repositoryId;
        void selectRepository(repositoryId, sourceId, targetId);
      } else {
        void loadRepos();
      }
      if (!repositoryId && /^[a-f0-9-]{36}$/i.test(repo)) {
        void fetchRepository(repo).then((data) => {
          if (!current || repository) return;
          preset = { id: data.id, label: `${data.owner}/${data.slug}` };
          repository = data.id;
          void selectRepository(data.id, sourceId, targetId);
        }).catch(() => { if (current) error = 'Could not open the requested repository. Choose one below.'; });
      }
      return () => { current = false; alive = false; };
    }
    return () => { alive = false; };
  });
</script>

<svelte:head><title>New pull request · SourceLab</title></svelte:head>

<DashboardSubpage title="New pull request" {backHref} backLabel={backHref ? 'Pull requests' : undefined} intro="Propose changes between two existing branches in a Lore repository.">
  <form onsubmit={submit} novalidate>
    {#if !repositoryId}
      <label for="pull-repository">Repository</label>
      <div class="selection">
        <select id="pull-repository" bind:value={repository} disabled={saving || (loading && !repositories.length)} required
          aria-invalid={invalidField === 'pull-repository'} aria-describedby={invalidField === 'pull-repository' ? 'pull-create-error' : undefined} onchange={(event) => { clearInvalid('pull-repository'); void selectRepository(event.currentTarget.value); }}>
          <option value="">{loading && !repositories.length ? 'Loading repositories…' : 'Choose a repository'}</option>
          {#if preset && !repositories.some((row) => row.repository_id === preset?.id)}<option value={preset.id}>{preset.label}</option>{/if}
          {#each repositories as row (row.id)}<option value={row.repository_id}>{row.repository}</option>{/each}
        </select>
        {#if next !== null}<button type="button" disabled={loading || saving} onclick={() => { void loadRepos(next ?? 0); }}>Load more repositories</button>{/if}
      </div>
      {#if !loading && !error && !repositories.length}
        <p>You do not have any repositories to browse. {#if instanceInfo.canCreateRepository}<a href={resolve('/repositories/new')}>Create a repository</a>.{/if}</p>
      {/if}
    {/if}
    {#if branchLoading}<p role="status">Loading Lore branches…</p>{/if}
    {#if branchError}<p role="alert">{branchError} <button type="button" onclick={() => { void selectRepository(repository); }}>Try again</button></p>{/if}
    {#if repository && !branchLoading && !branchError && branches.length < 2}
      <p>Push two branches with commits to this repository before opening a pull request.</p>
    {/if}
    {#if branches.length >= 2}
      <div class="branch-grid">
        <label>Source branch
          <select id="pull-source" bind:value={source} disabled={saving} aria-invalid={invalidField === 'pull-source'} aria-describedby={invalidField === 'pull-source' ? 'pull-create-error' : undefined} onchange={() => clearInvalid('pull-source')} required>
            <option value="">Choose a branch</option>
            {#each branches as branch (branch.id)}<option value={branch.id} disabled={target === branch.id}>{branch.category ? `${branch.category}/` : ''}{branch.name}</option>{/each}
          </select>
        </label>
        <label>Target branch
          <select id="pull-target" bind:value={target} disabled={saving} aria-invalid={invalidField === 'pull-target'} aria-describedby={invalidField === 'pull-target' ? 'pull-create-error' : undefined} onchange={() => clearInvalid('pull-target')} required>
            <option value="">Choose a branch</option>
            {#each branches as branch (branch.id)}<option value={branch.id} disabled={source === branch.id}>{branch.category ? `${branch.category}/` : ''}{branch.name}</option>{/each}
          </select>
        </label>
      </div>
      <label for="pull-title">Title</label>
      <input id="pull-title" bind:value={title} maxlength="255" disabled={saving} aria-invalid={invalidField === 'pull-title'} aria-describedby={invalidField === 'pull-title' ? 'pull-create-error' : undefined} oninput={() => clearInvalid('pull-title')} required />
      <label for="pull-description">Description (optional)</label>
      <textarea id="pull-description" bind:value={description} maxlength="16000" rows="6" disabled={saving}></textarea>
      <label class="draft-choice"><input type="checkbox" bind:checked={draft} disabled={saving} aria-describedby="draft-help" /> Create as a draft</label>
      <p id="draft-help">Drafts are visible to people with access to the repository, but cannot be merged until marked ready.</p>
      <div class="form-actions">
        <button class="primary" type="submit" disabled={saving}>{saving ? 'Creating…' : draft ? 'Create draft pull request' : 'Create pull request'}</button>
        {#if backHref}<a href={backHref}>Cancel</a>{/if}
      </div>
    {/if}
    {#if error}<p role="alert" id="pull-create-error">{error}{#if !repositoryId && !repositories.length} <button type="button" onclick={() => { void loadRepos(); }}>Retry</button>{/if}</p>{/if}
  </form>
</DashboardSubpage>

<style>
  form { display: grid; grid-template-columns: minmax(0, 1fr); width: min(100%, 46rem); min-width: 0; gap: var(--space-3); }
  .form-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .selection, .branch-grid { display: flex; flex-wrap: wrap; min-width: 0; gap: var(--space-3); }
  select, input, textarea, button { min-width: 0; min-height: 40px; max-width: 100%; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .selection select { flex: 1 1 20rem; }
  label { font: 600 var(--type-meta) var(--font-ui); }
  .branch-grid label { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-1); flex: 1 1 12rem; min-width: 0; }
  .branch-grid select { width: 100%; }
  .draft-choice { display: flex; align-items: center; gap: var(--space-2); }
  .draft-choice input { min-height: auto; margin: 0; padding: 0; accent-color: var(--color-signal-1); }
  [aria-invalid="true"] { border-color: var(--color-status-error); }
  button { cursor: pointer; }
  .primary { justify-self: start; border-color: var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); }
  .primary:not(:disabled):hover { border-color: var(--color-signal-2); background: var(--color-signal-2); }
  p { margin: 0; color: var(--color-ink-2); }
  a { color: var(--color-signal-1); }
</style>
