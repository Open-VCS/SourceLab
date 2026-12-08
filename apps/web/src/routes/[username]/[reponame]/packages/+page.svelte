<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { fetchRepositoryPackages, fetchRepositoryPackageFile, publishRepositoryPackage, removeRepositoryPackage, type RepositoryPackage, type RepositoryPackageList } from '$lib/api/packages';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const packagesHref = $derived(`/${encodeURIComponent(page.params.username ?? '')}/${encodeURIComponent(page.params.reponame ?? '')}/packages`);
  const id = $derived(page.url.searchParams.get('id') ?? '');
  const showNew = $derived(page.url.searchParams.get('new') === '1');
  const scope = $derived(`${packagesHref}:${id}:${authState.user?.id ?? authState.status}`);
  let repoId = $state('');
  let listing = $state<RepositoryPackageList>();
  let loading = $state(true);
  let opened = $state(false);
  let busy = $state(false);
  let confirming = $state('');
  let error = $state('');
  let message = $state('');
  let name = $state('');
  let version = $state('');
  let selectedFile = $state<File>();

  $effect(() => {
    const owner = page.params.username;
    const slug = page.params.reponame;
    const selected = id;
    const wantsNew = showNew;
    if (!owner || !slug || authState.status === 'loading') return;
    void authState.user?.id;
    const abort = new AbortController();
    repoId = '';
    listing = undefined;
    loading = true;
    opened = false;
    busy = false;
    confirming = '';
    error = '';
    message = '';
    void load(owner, slug, selected, wantsNew, abort.signal);
    return () => abort.abort();
  });

  const describe = (cause: unknown, fallback: string) => cause instanceof Error ? cause.message : fallback;
  const detail = (entry: RepositoryPackage) => `${packagesHref}?${new URLSearchParams({ id: entry.id })}`;
  const date = (value: string) => new Date(value).toLocaleDateString(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
  const bytes = (n: number) => n < 1024 ? `${n} B` : n < (1 << 20) ? `${(n / 1024).toFixed(1)} KiB` : `${(n / (1 << 20)).toFixed(1)} MiB`;

  async function load(owner: string, slug: string, selected: string, wantsNew: boolean, signal: AbortSignal) {
    try {
      const repo = await workspace.repository(owner, slug);
      if (signal.aborted) return;
      const result = await fetchRepositoryPackages(repo.id, { id: selected, signal });
      if (signal.aborted) return;
      repoId = repo.id;
      listing = result;
      if (wantsNew && result.can_publish) openUpload();
    } catch (cause) {
      if (!signal.aborted) error = describe(cause, 'Could not load packages.');
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  function openUpload() {
    opened = true;
    confirming = '';
    name = '';
    version = '';
    selectedFile = undefined;
    error = '';
  }

  async function closeUpload() {
    opened = false;
    if (showNew) await goto(packagesHref, { replaceState: true, noScroll: true });
  }

  async function perform(action: (original: string) => Promise<void>) {
    if (busy) return;
    const original = scope;
    busy = true;
    error = '';
    message = '';
    try { await action(original); }
    catch (cause) { if (scope === original) error = describe(cause, 'Package action failed.'); }
    finally { if (scope === original) busy = false; }
  }

  async function upload(event: SubmitEvent) {
    event.preventDefault();
    const file = selectedFile;
    if (!listing?.can_publish || !file) return;
    if (file.size < 1 || file.size > listing.max_file_bytes) {
      error = `Choose a non-empty file up to ${bytes(listing.max_file_bytes)}.`;
      return;
    }
    await perform(async (original) => {
      const uploaded = await publishRepositoryPackage(repoId, name.trim(), version.trim(), file);
      if (scope === original) await goto(detail(uploaded), { replaceState: showNew });
    });
  }

  async function remove(entry: RepositoryPackage) {
    await perform(async (original) => {
      await removeRepositoryPackage(repoId, entry.id);
      if (scope !== original) return;
      confirming = '';
      if (id) await goto(packagesHref, { replaceState: true });
      else {
        const result = await fetchRepositoryPackages(repoId);
        if (scope === original) {
          listing = result;
          message = 'Package version removed.';
        }
      }
    });
  }

  async function more() {
    await perform(async (original) => {
      if (!listing) return;
      const next = await fetchRepositoryPackages(repoId, { offset: listing.packages.length });
      if (scope !== original || !listing) return;
      const seen = new Set(listing.packages.map((entry) => entry.id));
      listing = { ...next, packages: [...listing.packages, ...next.packages.filter((entry) => !seen.has(entry.id))] };
    });
  }

  async function copyDigest(entry: RepositoryPackage) {
    await perform(async (original) => {
      try { await navigator.clipboard.writeText(entry.sha256); }
      catch { throw new Error('Could not copy automatically. Select the digest and copy it manually.'); }
      if (scope === original) message = 'SHA-256 copied.';
    });
  }

  async function download(entry: RepositoryPackage) {
    await perform(async (original) => {
      const blob = await fetchRepositoryPackageFile(entry);
      if (scope !== original) return;
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = entry.filename;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    });
  }
</script>

<svelte:head><title>Packages · {page.params.reponame} · SourceLab</title></svelte:head>

<div class="packages">
  <header class="heading">
    <div>
      {#if id}<a href={packagesHref}>All packages</a>{/if}
      <h1>Packages</h1>
      <p>Versioned files for this repository, verified with SHA-256.</p>
    </div>
    {#if listing?.can_publish && !opened}
      <button class="button primary" type="button" onclick={openUpload}>Publish a package</button>
    {/if}
  </header>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if message}<p role="status">{message}</p>{/if}
  {#if loading}
    <p role="status">Loading packages…</p>
  {:else if listing}
    {#if listing.can_publish && opened}
      <form class="panel" onsubmit={upload}>
        <h2>Publish a package version</h2>
        <p>Upload one generic file. A published name and version cannot be replaced.</p>
        <div class="fields">
          <label>Package name<input required maxlength="64" placeholder="build-tools" bind:value={name} disabled={busy} /></label>
          <label>Version<input required maxlength="64" placeholder="1.0.0" bind:value={version} disabled={busy} /></label>
        </div>
        <label>Package file
          <input required type="file" disabled={busy} onchange={(event) => { selectedFile = event.currentTarget.files?.[0]; }} />
        </label>
        <p>Maximum file size: {bytes(listing.max_file_bytes)}.</p>
        <div class="actions">
          <button class="button primary" type="submit" disabled={busy || !selectedFile}>{busy ? 'Uploading…' : 'Publish package'}</button>
          <button class="button" type="button" disabled={busy} onclick={closeUpload}>Cancel</button>
        </div>
      </form>
    {/if}
    {#if !listing.packages.length && !opened}
      <section class="panel empty"><h2>No packages published yet</h2><p>Build outputs and other versioned files will appear here.</p></section>
    {/if}
    {#each listing.packages as entry (entry.id)}
      <article class="panel">
        <header class="heading">
          <div>
            <h2><a href={detail(entry)}>{entry.name}</a> <span class="version">{entry.version}</span></h2>
            <p>{entry.filename} · {bytes(entry.size_bytes)} · <time datetime={entry.created_at}>{date(entry.created_at)}</time></p>
          </div>
          <div class="actions">
            <button class="button" type="button" disabled={busy} onclick={() => download(entry)}>Download file</button>
            {#if listing.can_publish && !opened && confirming !== entry.id}
              <button class="button" type="button" disabled={busy} onclick={() => { confirming = entry.id; }}>Remove version</button>
            {/if}
          </div>
        </header>
        <div class="digest">
          <p>SHA-256 <code>{entry.sha256}</code></p>
          <button type="button" class="button" disabled={busy} onclick={() => copyDigest(entry)}>Copy SHA-256</button>
        </div>
        {#if confirming === entry.id && listing.can_publish}
          <div class="removal">
            <p>This permanently removes the file. The same name and version cannot be published again.</p>
            <div class="actions">
              <button class="button danger" type="button" disabled={busy} onclick={() => remove(entry)}>Confirm removal</button>
              <button class="button" type="button" disabled={busy} onclick={() => { confirming = ''; }}>Cancel</button>
            </div>
          </div>
        {/if}
      </article>
    {/each}
    {#if !id && listing.packages.length > 0 && listing.packages.length < listing.total}
      <button class="button" type="button" onclick={more} disabled={busy}>Load more packages</button>
    {/if}
  {/if}
</div>

<style>
  .packages { display: grid; gap: var(--space-5); min-width: 0; }
  .heading { display: flex; justify-content: space-between; align-items: flex-start; flex-wrap: wrap; gap: var(--space-3); }
  .heading > div { min-width: 0; overflow-wrap: anywhere; }
  h1, h2 { margin: 0 0 var(--space-2); color: var(--color-ink-1); }
  h2 { font-size: 1.125rem; }
  p { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  a { color: var(--color-signal-1); text-underline-offset: .15em; }
  .panel { display: grid; min-width: 0; gap: var(--space-3); padding: var(--space-5); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .empty { text-align: center; padding-block: var(--space-8); }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-3); }
  label { display: grid; gap: var(--space-2); min-width: 0; font: var(--type-body) var(--font-ui); color: var(--color-ink-1); }
  input { min-width: 0; min-height: 40px; padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
  .button { display: inline-flex; align-items: center; justify-content: center; justify-self: start; min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: 500 var(--type-body) var(--font-ui); cursor: pointer; }
  .button:hover:not(:disabled) { background: var(--color-surface-3); }
  .button:disabled { opacity: .55; cursor: default; }
  .primary { border-color: var(--color-signal-1); color: var(--color-signal-1); background: var(--color-surface-selected); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; }
  .version { vertical-align: middle; padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-pill); color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); }
  .digest, .removal { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); min-width: 0; overflow-wrap: anywhere; }
  .digest code { font-family: var(--font-mono); }
  .removal { padding: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); }
  .danger, .error { color: var(--color-status-error); }
  @media (max-width: 560px) { .fields { grid-template-columns: minmax(0, 1fr); } }
</style>
