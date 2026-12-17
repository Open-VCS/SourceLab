<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { tick } from 'svelte';
  import { branchZipHref } from '$lib/api/branch-actions';
  import { fetchBranchCatalog, type RepositoryBranch } from '$lib/api/lore';
  import {
    editRepositoryRelease,
    fetchRepositoryReleases,
    publishRepositoryRelease,
    type RepositoryRelease,
    type RepositoryReleaseList,
  } from '$lib/api/releases';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import MarkdownComposer from '$lib/components/MarkdownComposer.svelte';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const componentId = $props.id();
  const branchField = `${componentId}-branch`;
  const pagingAlert = `${componentId}-pagination-error`;
  const releaseLinkId = (id: string) => `${componentId}-release-${id}`;
  const repoRoot = $derived(`/${encodeURIComponent(page.params.username ?? '')}/${encodeURIComponent(page.params.reponame ?? '')}`);
  const releasesUrl = $derived(`${repoRoot}/releases`);
  const selectedId = $derived(page.url.searchParams.get('id') ?? '');
  const showNew = $derived(page.url.searchParams.get('new') === '1');
  const context = $derived(`${releasesUrl}:${selectedId}:${authState.user?.id ?? authState.status}`);
  let repoId = $state('');
  let listing = $state<RepositoryReleaseList>();
  let loading = $state(true);
  let busy = $state(false);
  let paging = $state(false);
  let pagingError = $state('');
  let error = $state('');
  let formError = $state('');
  let opened = $state(false);
  let editing = $state('');
  let branches = $state<RepositoryBranch[]>([]);
  let branchLoading = $state(false);
  let branchError = $state('');
  let branchId = $state('');
  let title = $state('');
  let version = $state('');
  let notes = $state('');
  const chosen = $derived(branches.find((branch) => branch.id === branchId));

  $effect(() => {
    const owner = page.params.username;
    const slug = page.params.reponame;
    const id = selectedId;
    const wantsNew = showNew;
    if (!owner || !slug || authState.status === 'loading') return;
    // Reload when the active browser identity changes.
    void authState.user?.id;
    const abort = new AbortController();
    repoId = '';
    listing = undefined;
    loading = true;
    busy = false;
    paging = false;
    pagingError = '';
    opened = false;
    editing = '';
    error = '';
    formError = '';
    void load(owner, slug, id, wantsNew, abort.signal);
    return () => abort.abort();
  });

  const message = (cause: unknown, fallback: string) => cause instanceof Error ? cause.message : fallback;

  async function load(owner: string, slug: string, id: string, wantsNew: boolean, signal: AbortSignal) {
    try {
      const repo = await workspace.repository(owner, slug);
      if (signal.aborted) return;
      const result = await fetchRepositoryReleases(repo.id, { id, signal });
      if (signal.aborted) return;
      repoId = repo.id;
      listing = result;
      if (wantsNew && result.can_publish) startPublish();
    } catch (cause) {
      if (!signal.aborted) error = message(cause, 'Could not load releases.');
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  function startPublish() {
    opened = true;
    editing = '';
    title = '';
    version = '';
    notes = '';
    branches = [];
    branchId = '';
    formError = '';
    void refreshBranches();
  }

  async function refreshBranches() {
    const scope = context;
    branchLoading = true;
    branchError = '';
    try {
      const result = await fetchBranchCatalog(repoId);
      if (scope !== context || !opened || editing) return;
      branches = result.branches;
      branchId = branches.find((branch) => branch.id === branchId)?.id ??
        branches.find((branch) => branch.id === result.default_id)?.id ?? branches[0]?.id ?? '';
    } catch (cause) {
      if (scope === context) {
        branches = [];
        branchId = '';
        branchError = message(cause, 'Could not load Lore branches.');
      }
    } finally {
      if (scope === context) branchLoading = false;
    }
  }

  function startEdit(release: RepositoryRelease) {
    editing = release.id;
    opened = true;
    title = release.title;
    version = release.version;
    notes = release.notes;
    formError = '';
  }

  async function closeForm() {
    opened = false;
    formError = '';
    if (showNew) await goto(releasesUrl, { replaceState: true, reset: false });
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (busy || !title.trim()) return;
    const scope = context;
    busy = true;
    formError = '';
    try {
      const metadata = { title: title.trim(), notes };
      if (editing) {
        const updated = await editRepositoryRelease(repoId, editing, metadata);
        if (scope !== context || !listing) return;
        listing.releases = listing.releases.map((entry) => entry.id === updated.id ? updated : entry);
        opened = false;
      } else if (chosen) {
        const created = await publishRepositoryRelease(repoId, {
          ...metadata, version: version.trim(), branch_id: chosen.id, revision: chosen.revision,
        });
        if (scope !== context) return;
        await goto(detailUrl(created.id), { replaceState: showNew });
      }
    } catch (cause) {
      if (scope === context) formError = message(cause, 'Could not save release.');
    } finally {
      if (scope === context) busy = false;
    }
  }

  async function more(event: MouseEvent) {
    const trigger = event.currentTarget;
    if (!(trigger instanceof HTMLButtonElement) || !listing || paging) return;
    const scope = context;
    paging = true;
    pagingError = '';
    try {
      const next = await fetchRepositoryReleases(repoId, { offset: listing.releases.length });
      if (scope !== context || !listing) return;
      const previous = new Set(listing.releases.map((entry) => entry.id));
      const appended = next.releases.filter((entry) => !previous.has(entry.id));
      const releases = [...listing.releases, ...appended];
      const focusTarget = appended[0] ?? (releases.length >= next.total ? releases.at(-1) : undefined);
      const moveFocus = focusTarget && document.activeElement === trigger;
      listing = { ...next, releases };
      // New releases appear before the trigger, which may disappear on the
      // last page. Do not move the reader if they left it while waiting.
      if (moveFocus) {
        await tick();
        const active = document.activeElement;
        if (scope === context && (active === trigger || (active === document.body && !trigger.isConnected))) {
          document.getElementById(releaseLinkId(focusTarget.id))?.focus();
        }
      }
    } catch (cause) {
      if (scope === context) pagingError = message(cause, 'Could not load more releases.');
    } finally {
      if (scope === context) paging = false;
    }
  }

  const detailUrl = (id: string) => `${releasesUrl}?${new URLSearchParams({ id })}`;
  const browseUrl = (release: RepositoryRelease) =>
    `${repoRoot}?${new URLSearchParams({ branch: release.branch_id, revision: release.revision })}`;
  const date = (value: string) => new Date(value).toLocaleDateString(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
</script>

<svelte:head><title>Releases · {page.params.reponame} · SourceLab</title></svelte:head>

<div class="releases">
  <header class="heading">
    <div>
      {#if selectedId}<a href={releasesUrl}>All releases</a>{/if}
      <h1>Releases</h1>
      <p>Published versions pinned to immutable Lore revisions.</p>
    </div>
    {#if listing?.can_publish && !opened}
      <button class="button primary" type="button" onclick={startPublish}>Create a new release</button>
    {/if}
  </header>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if loading}
    <p role="status">Loading releases…</p>
  {:else if listing}
    {#if opened && (editing ? listing.can_edit : listing.can_publish)}
      <form class="panel editor" onsubmit={save}>
        <h2>{editing ? 'Edit release' : 'Create a release'}</h2>
        <div class="fields">
          <label>Version<input required maxlength="64" placeholder="v1.0.0" bind:value={version} disabled={!!editing || busy} /></label>
          <label>Title<input required maxlength="200" placeholder="Release title" bind:value={title} disabled={busy} /></label>
        </div>
        {#if !editing}
          <div class="branch-row">
            <div class="field">
              <label for={branchField}>Lore branch</label>
              <select id={branchField} required bind:value={branchId} disabled={busy || branchLoading || !branches.length}>
                {#if !branches.length}
                  <option value="">{branchLoading ? 'Loading Lore branches…' : 'No readable Lore branches'}</option>
                {/if}
                {#each branches as branch (branch.id)}
                  <option value={branch.id}>{branch.name}</option>
                {/each}
              </select>
            </div>
            <button type="button" class="button" onclick={refreshBranches} disabled={busy || branchLoading}>Refresh revision</button>
          </div>
          {#if branchError}<p class="error" role="alert">{branchError}</p>{/if}
          {#if chosen}<p class="pin">Revision <code>{chosen.revision}</code></p>{/if}
        {:else}
          <p>The version and pinned revision cannot be changed.</p>
        {/if}
        <MarkdownComposer label="Release notes" placeholder="Explain what changed in this release." bind:value={notes} disabled={busy} />
        {#if formError}<p class="error" role="alert">{formError}</p>{/if}
        <div class="actions">
          <button class="button primary" type="submit" disabled={busy || (!editing && (branchLoading || !chosen))}>
            {busy ? 'Saving…' : editing ? 'Save release notes' : 'Publish release'}
          </button>
          <button class="button" type="button" disabled={busy} onclick={closeForm}>Cancel</button>
        </div>
      </form>
    {/if}
    {#if !listing.releases.length && !opened}
      <section class="panel empty"><h2>No releases published yet</h2><p>Published versions and their notes will appear here.</p></section>
    {/if}
    {#each listing.releases as release (release.id)}
      <article class="panel release">
        <header class="heading">
          <div>
            <div class="release-meta"><span class="version">{release.version}</span><time datetime={release.created_at}>{date(release.created_at)}</time></div>
            <h2><a id={releaseLinkId(release.id)} href={detailUrl(release.id)}>{release.title}</a></h2>
          </div>
          {#if listing.can_edit && !opened}
            <button type="button" class="button" onclick={() => startEdit(release)}>Edit release</button>
          {/if}
        </header>
        <p class="pin">{release.branch_name} · <a href={browseUrl(release)} title={release.revision}><code>{release.revision.slice(0, 12)}</code></a></p>
        {#if release.notes}<MarkdownView source={release.notes} />{:else}<p>No release notes.</p>{/if}
        {#if release.download_url}
          <div class="actions">
            <a class="button" target="_blank" rel="noopener" data-sveltekit-reload
              href={branchZipHref(repoId, { id: release.branch_id, revision: release.revision })}>Download source ZIP</a>
          </div>
        {/if}
      </article>
    {/each}
    {#if !selectedId && listing.releases.length > 0 && listing.releases.length < listing.total}
      <div class="pager">
        <p id={pagingAlert} class="error" role="alert">{pagingError}</p>
        <p class="sr-only" role="status">{paging ? 'Loading more releases…' : ''}</p>
        <button class="button" type="button" onclick={more} aria-disabled={paging || undefined}
          aria-describedby={pagingError ? pagingAlert : undefined}>
          {paging ? 'Loading…' : pagingError ? 'Retry loading releases' : 'Load more releases'}
        </button>
      </div>
    {/if}
  {/if}
</div>

<style>
  .releases { display: grid; gap: var(--space-5); min-width: 0; }
  .heading { display: flex; justify-content: space-between; align-items: flex-start; flex-wrap: wrap; gap: var(--space-3); }
  .heading > div { min-width: 0; overflow-wrap: anywhere; }
  h1, h2 { margin: 0 0 var(--space-2); color: var(--color-ink-1); }
  h2 { font-size: 1.125rem; }
  p { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  a { color: var(--color-signal-1); text-underline-offset: .15em; }
  .panel { display: grid; min-width: 0; gap: var(--space-3); padding: var(--space-5); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .release { grid-template-columns: minmax(0, 1fr); overflow-wrap: anywhere; }
  .empty { text-align: center; padding-block: var(--space-8); }
  .fields, .branch-row { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--space-3); }
  .branch-row { grid-template-columns: minmax(0, 1fr) auto; align-items: end; }
  label, .field { display: grid; gap: var(--space-2); font: var(--type-body) var(--font-ui); color: var(--color-ink-1); }
  input, select { min-width: 0; min-height: 40px; padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
  .button { display: inline-flex; align-items: center; justify-content: center; justify-self: start; min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: 500 var(--type-body) var(--font-ui); cursor: pointer; }
  .button:hover:not(:disabled, [aria-disabled="true"]) { background: var(--color-surface-3); }
  .button:is(:disabled, [aria-disabled="true"]) { opacity: .55; cursor: default; }
  .primary { border-color: var(--color-signal-1); color: var(--color-signal-1); background: var(--color-surface-selected); }
  .actions, .release-meta { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; }
  .release-meta { margin-bottom: var(--space-2); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .version { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-pill); color: var(--color-signal-1); font-family: var(--font-mono); }
  .pin { overflow-wrap: anywhere; }
  .error { color: var(--color-status-error); }
  .pager .error:not(:empty) { margin-block-end: var(--space-2); overflow-wrap: anywhere; }
  @media (max-width: 560px) { .fields, .branch-row { grid-template-columns: minmax(0, 1fr); } }
</style>
