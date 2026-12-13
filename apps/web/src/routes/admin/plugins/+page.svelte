<script lang="ts">
  import { resolve } from '$app/paths';
  import { untrack } from 'svelte';
  import {
    type AdminPreviewCatalog, type PreviewBundleAction, changePreviewPackage, forgetPreviewPublisher, importPreviewPackage, importPreviewPackageURL,
    listPreviewCatalog, revokePreviewPublisher, switchPreviewPackageVersion, trustPreviewPublisher,
  } from '$lib/api/plugin-catalog';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { refreshPreviewPlugins } from '$lib/preview-plugins.svelte';

  initialiseAuth();
  let current = $state<AdminPreviewCatalog>();
  let busy = $state(false);
  let error = $state('');
  let notice = $state('');
  let publisherName = $state('');
  let publicKey = $state('');
  let envelope = $state('');
  let remoteURL = $state('');
  let remotePublisher = $state('');
  let search = $state('');
  let pendingRevoke = $state('');
  let pendingForget = $state('');
  type Bundle = AdminPreviewCatalog['bundles'][number];
  let pendingSwitch = $state<{ from: Bundle; to: Bundle }>();
  let pendingForgetPublisher = $state('');
  const trustedPublishers = $derived(current?.publishers.filter((publisher) => publisher.trusted) ?? []);
  const publishers = $derived(new Map(current?.publishers.map((publisher) => [publisher.fingerprint, publisher])));
  const filtered = $derived(current?.bundles.filter((bundle) => {
    const term = search.trim().toLowerCase();
    const { name, id, extensions } = bundle.manifest;
    const publisher = publishers.get(bundle.publisher_id);
    return !term || [name, id, publisher?.name ?? '', ...extensions].some((value) => value.toLowerCase().includes(term));
  }) ?? []);

  $effect(() => {
    if (authState.isAdmin) untrack(() => { void run(async () => { current = await listPreviewCatalog(); }); });
    else current = undefined;
  });

  async function run(task: () => Promise<void>, success?: string): Promise<void> {
    if (busy) return;
    busy = true;
    error = '';
    notice = '';
    try {
      await task();
      if (success) {
        notice = success;
        void refreshPreviewPlugins({ force: true });
        current = await listPreviewCatalog();
      }
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'The package catalog is unavailable.';
    } finally {
      busy = false;
    }
  }

  function trust(event: SubmitEvent) {
    event.preventDefault();
    void run(async () => {
      await trustPreviewPublisher(publisherName.trim(), publicKey.trim().toLowerCase());
      publisherName = '';
      publicKey = '';
    }, 'Publisher trusted. Existing packages are not automatically enabled.');
  }

  function importPackage(event: SubmitEvent) {
    event.preventDefault();
    void run(async () => {
      await importPreviewPackage(envelope.trim());
      envelope = '';
    }, 'Verified package added to the catalog.');
  }

  function importRemotePackage(event: SubmitEvent) {
    event.preventDefault();
    if (!trustedPublishers.some((publisher) => publisher.fingerprint === remotePublisher)) return;
    void run(async () => {
      await importPreviewPackageURL(remoteURL.trim(), remotePublisher);
      remoteURL = '';
    }, 'Verified package is in the catalog. Import does not install or enable packages.');
  }

  function revoke(id: string) {
    void run(async () => {
      await revokePreviewPublisher(id);
      pendingRevoke = '';
    }, 'Publisher trust revoked and its profiles disabled.');
  }

  function forgetPublisher(id: string) {
    void run(async () => {
      await forgetPreviewPublisher(id);
      pendingForgetPublisher = '';
    }, 'Revoked publisher record removed.');
  }

  function confirmVersionSwitch() {
    const review = pendingSwitch;
    if (!review) return;
    void run(async () => {
      await switchPreviewPackageVersion(review.to, review.from);
      pendingSwitch = undefined;
    }, `Switched to ${review.to.manifest.version}. The previous version is still in the catalog.`);
  }

  const outcomes: Record<PreviewBundleAction, string> = {
    install: 'Package installed and ready to enable.',
    enable: 'Preview profile enabled.',
    disable: 'Preview profile disabled.',
    uninstall: 'Package uninstalled. Its signed entry is still in the catalog.',
    forget: 'Package removed from the catalog.',
  };

  function apply(id: string, action: PreviewBundleAction) {
    void run(async () => {
      await changePreviewPackage(id, action);
      pendingForget = '';
    }, outcomes[action]);
  }
</script>

<svelte:head><title>Preview package catalog · SourceLab</title></svelte:head>

<section class="catalog" aria-labelledby="catalog-title">
  <header>
    <a href={resolve('/admin/settings')}>Server settings</a>
    <h1 id="catalog-title">Preview package catalog</h1>
    <p>Browse signed packages imported into this instance. Profiles extend the existing preview renderer. They cannot run code, access repositories or contact external services.</p>
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only instance administrators can manage preview packages.</p>
  {:else}
    {#if error}
      <p class="error" role="alert">{error}</p>
      <button type="button" onclick={() => run(async () => { pendingSwitch = undefined; current = await listPreviewCatalog(); })}>Reload catalog</button>
    {/if}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if !current && busy}<p role="status">Loading catalog…</p>{/if}
    {#if current}
      <section class="panel" aria-label="Packages">
        <h2>Packages</h2>
        <label>Search packages <input type="search" bind:value={search} placeholder="Name, publisher, or extension" /></label>
        {#if !current.bundles.length}
          <p>No packages imported yet.</p>
        {:else if !filtered.length}
          <p>No packages match.</p>
        {/if}
        {#each filtered as bundle (bundle.id)}
          {@const publisher = publishers.get(bundle.publisher_id)}
          {@const otherVersion = current.bundles.find((entry) => entry.id !== bundle.id && entry.publisher_id === bundle.publisher_id &&
            entry.manifest.id === bundle.manifest.id && entry.installed)}
          <article>
            <div class="package-header">
              <h3>{bundle.manifest.name} <small>{bundle.manifest.version}</small></h3>
              <span class="state">{bundle.enabled ? 'Enabled' : bundle.installed ? 'Installed · Disabled' : 'Available'}</span>
            </div>
            <p>{bundle.manifest.description}</p>
            <p class="meta">{publisher?.name ?? 'Unknown publisher'} · Markdown preview</p>
            <p class="meta">Capability: add a Markdown preview to readable text files with these suffixes. No code execution, repository access, or network access.</p>
            <div class="extensions">{#each bundle.manifest.extensions as extension (extension)}<code>.{extension}</code>{/each}</div>
            {#if !publisher?.trusted}<p class="meta">Publisher trust was revoked. This package cannot be installed or enabled.</p>{/if}
            {#if otherVersion}<p class="meta">Version {otherVersion.manifest.version} is currently installed.</p>{/if}
            <div class="actions">
              {#if !bundle.installed}
                {#if publisher?.trusted && !otherVersion}
                  <button type="button" disabled={busy} onclick={() => apply(bundle.id, 'install')}>Install</button>
                {/if}
                {#if otherVersion && publisher?.trusted}
                  <button type="button" disabled={busy} onclick={() => { pendingSwitch = { from: otherVersion, to: bundle }; }}>Review version switch…</button>
                {/if}
                {#if pendingForget === bundle.id}
                  <button type="button" disabled={busy} onclick={() => apply(bundle.id, 'forget')}>Remove package</button>
                  <button type="button" disabled={busy} onclick={() => { pendingForget = ''; }}>Cancel</button>
                {:else}
                  <button type="button" disabled={busy} onclick={() => { pendingForget = bundle.id; }}>Remove from catalog…</button>
                {/if}
              {:else}
                {#if bundle.enabled}
                  <button type="button" disabled={busy} onclick={() => apply(bundle.id, 'disable')}>Disable</button>
                {:else if publisher?.trusted}
                  <button type="button" disabled={busy} onclick={() => apply(bundle.id, 'enable')}>Enable</button>
                {/if}
                <button type="button" disabled={busy} onclick={() => apply(bundle.id, 'uninstall')}>Uninstall</button>
              {/if}
            </div>
            {#if pendingSwitch?.to.id === bundle.id}
              {@const from = pendingSwitch.from}
              {@const to = pendingSwitch.to}
              {@const added = to.manifest.extensions.filter((extension) => !from.manifest.extensions.includes(extension))}
              {@const removed = from.manifest.extensions.filter((extension) => !to.manifest.extensions.includes(extension))}
              <section class="version-review" aria-label="Review version switch">
                <h4>Switch from {from.manifest.version} to {to.manifest.version}?</h4>
                <p>{from.enabled ? 'The new version will remain enabled.' : 'The new version will remain disabled.'} The previous version is kept for rollback.</p>
                <p>Added Markdown preview suffixes: {added.map((extension) => `.${extension}`).join(', ') || 'none'}.</p>
                <p>Removed Markdown preview suffixes: {removed.map((extension) => `.${extension}`).join(', ') || 'none'}.</p>
                <div class="actions">
                  <button type="button" disabled={busy} onclick={confirmVersionSwitch}>Switch version</button>
                  <button type="button" disabled={busy} onclick={() => { pendingSwitch = undefined; }}>Cancel</button>
                </div>
              </section>
            {/if}
          </article>
        {/each}
      </section>
      <section class="panel" aria-label="Import and trust">
        <h2>Import and trust</h2>
        <form onsubmit={trust}>
          <h3>Trust a publisher</h3>
          <p>Check the publisher’s Ed25519 public key through a channel you trust before adding it. Importing a package never adds its key automatically.</p>
          <label>Publisher name <input required maxlength="96" disabled={busy} bind:value={publisherName} /></label>
          <label>Ed25519 public key (64 hexadecimal characters)
            <input required pattern={'[A-Fa-f0-9]{64}'} maxlength="64" spellcheck="false" disabled={busy} bind:value={publicKey} />
          </label>
          <button type="submit" disabled={busy}>Trust publisher</button>
        </form>
        <form onsubmit={importPackage}>
          <h3>Import a signed package</h3>
          <p>Paste the publisher’s signed JSON package. Installing does not enable it.</p>
          <label>Signed package JSON
            <textarea required rows="5" maxlength={12 * 1024} spellcheck="false" disabled={busy} bind:value={envelope}></textarea>
          </label>
          <button type="submit" disabled={busy}>Verify and import</button>
        </form>
        <form onsubmit={importRemotePackage}>
          <h3>Import a signed package from HTTPS</h3>
          <p>Fetch a public signed JSON package once. SourceLab checks the selected publisher before adding it; it never installs or enables it automatically.</p>
          {#if !trustedPublishers.length}<p>Trust a publisher above before importing from HTTPS.</p>{/if}
          <label>Trusted publisher
            <select required disabled={busy || !trustedPublishers.length} bind:value={remotePublisher}>
              <option value="" disabled>Choose a trusted publisher</option>
              {#each trustedPublishers as publisher (publisher.fingerprint)}
                <option value={publisher.fingerprint}>{publisher.name} ({publisher.fingerprint.slice(0, 12)})</option>
              {/each}
            </select>
          </label>
          <label>Public HTTPS package URL
            <input type="url" required placeholder="https://publisher.example/preview-package.json" maxlength="2048"
              spellcheck="false" disabled={busy || !trustedPublishers.length} bind:value={remoteURL} />
          </label>
          <button type="submit" disabled={busy || !trustedPublishers.some((publisher) => publisher.fingerprint === remotePublisher)}>Fetch and verify package</button>
        </form>
        <h3>Publisher keys</h3>
        {#if !current.publishers.length}<p>No trusted publishers yet.</p>{/if}
        {#each current.publishers as publisher (publisher.fingerprint)}
          <article>
            <strong>{publisher.name}</strong><span class="state">{publisher.trusted ? 'Trusted' : 'Revoked'}</span>
            <p><code>{publisher.fingerprint}</code></p>
            {#if publisher.trusted}
              <div class="actions">
                {#if pendingRevoke === publisher.fingerprint}
                  <button type="button" disabled={busy} onclick={() => revoke(publisher.fingerprint)}>Revoke and disable its packages</button>
                  <button type="button" disabled={busy} onclick={() => { pendingRevoke = ''; }}>Cancel</button>
                {:else}
                  <button type="button" disabled={busy} onclick={() => { pendingRevoke = publisher.fingerprint; }}>Revoke trust…</button>
                {/if}
              </div>
            {:else if !current.bundles.some((bundle) => bundle.publisher_id === publisher.fingerprint)}
              <div class="actions">
                {#if pendingForgetPublisher === publisher.fingerprint}
                  <button type="button" disabled={busy} onclick={() => forgetPublisher(publisher.fingerprint)}>Remove publisher record</button>
                  <button type="button" disabled={busy} onclick={() => { pendingForgetPublisher = ''; }}>Cancel</button>
                {:else}
                  <button type="button" disabled={busy} onclick={() => { pendingForgetPublisher = publisher.fingerprint; }}>Remove revoked key…</button>
                {/if}
              </div>
            {/if}
          </article>
        {/each}
      </section>
    {/if}
  {/if}
</section>

<style>
  .catalog, .panel, form, article, label, .version-review { display: grid; min-width: 0; gap: var(--space-3); }
  .catalog { max-width: 62rem; margin: auto; padding: var(--space-5); }
  .panel, form, article { padding: var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); }
  .panel, article { background: var(--color-surface-2); }
  article { overflow-wrap: anywhere; }
  a { color: var(--color-signal-1); }
  h1, h2, h3, p { margin: 0; }
  p, small { color: var(--color-ink-2); }
  .package-header, .extensions, .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .package-header { justify-content: space-between; }
  .state, .extensions code { justify-self: start; padding: var(--space-1) var(--space-2); border-radius: var(--radius-control); background: var(--color-surface-3); color: var(--color-ink-1); }
  .meta { font: var(--type-caption) var(--font-ui); }
  .error { color: var(--color-status-error); }
  input, textarea, select, button { box-sizing: border-box; max-width: 100%; min-width: 0; padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: inherit; }
  button { justify-self: start; cursor: pointer; }
  button:disabled { cursor: default; opacity: .65; }
  textarea { font-family: var(--font-mono); }
</style>
