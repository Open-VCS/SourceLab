<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import {
    createAccessToken,
    listAccessTokens,
    revokeAccessToken,
    type RepositoryAccessToken,
    type RepositoryAccessTokenListing,
    type RepositoryTokenMode,
  } from '$lib/api/repository-access-tokens';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';
  import MetadataTokenSettings from './MetadataTokenSettings.svelte';
  import RegistryCredentialSettings from './RegistryCredentialSettings.svelte';
  import RegistryManifestSettings from './RegistryManifestSettings.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();

  const owner = $derived(page.params.username);
  const slug = $derived(page.params.reponame);
  const context = $derived(`${owner}/${slug}/${authState.status}`);
  const settingsUrl = $derived(`/${encodeURIComponent(owner ?? '')}/${encodeURIComponent(slug ?? '')}/settings`);
  let repoId = $state('');
  let listing = $state<RepositoryAccessTokenListing | null>(null);
  let loading = $state(true);
  let busy = $state(false);
  let error = $state('');
  let message = $state('');
  let name = $state('');
  let mode = $state<RepositoryTokenMode>('read');
  let expiry = $state<number | undefined>(30);
  let createdSecret = $state('');
  let confirming = $state('');

  $effect(() => {
    const signal = new AbortController();
    repoId = '';
    listing = null;
    loading = true;
    busy = false;
    name = '';
    mode = 'read';
    expiry = 30;
    createdSecret = '';
    confirming = '';
    error = '';
    message = '';
    if (authState.status === 'anonymous') {
      void goto('/sign-in', { replaceState: true });
    } else if (authState.isAuthenticated && owner && slug) {
      void load(owner, slug, signal.signal);
    }
    return () => signal.abort();
  });

  async function load(username: string, reponame: string, signal: AbortSignal) {
    try {
      const repository = await workspace.repository(username, reponame);
      if (signal.aborted) return;
      const result = await listAccessTokens(repository.id, signal);
      if (signal.aborted) return;
      repoId = repository.id;
      listing = result;
      expiry = Math.min(30, result.max_expiry_days);
    } catch (cause: unknown) {
      if (!signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load access tokens.';
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  async function create(event: SubmitEvent) {
    event.preventDefault();
    if (busy || !listing?.can_create || expiry === undefined || !Number.isInteger(expiry) || expiry < 1 || expiry > listing.max_expiry_days || !name.trim()) return;
    const snapshot = context;
    busy = true;
    error = '';
    message = '';
    try {
      const { token, ...summary } = await createAccessToken(repoId, name.trim(), expiry, mode);
      if (snapshot !== context) return;
      createdSecret = token;
      listing.tokens = [summary, ...listing.tokens];
      name = '';
      mode = 'read';
    } catch (cause: unknown) {
      if (snapshot === context) error = cause instanceof Error ? cause.message : 'Could not create access token.';
    } finally {
      if (snapshot === context) busy = false;
    }
  }

  async function revoke(id: string) {
    if (busy || !listing) return;
    const snapshot = context;
    busy = true;
    error = '';
    message = '';
    try {
      await revokeAccessToken(repoId, id);
      if (snapshot !== context) return;
      listing.tokens = listing.tokens.map((token) => token.id === id ? { ...token, revoked_at: new Date().toISOString() } : token);
      createdSecret = '';
      confirming = '';
      message = 'Access token revoked.';
    } catch (cause: unknown) {
      if (snapshot === context) error = cause instanceof Error ? cause.message : 'Could not revoke access token.';
    } finally {
      if (snapshot === context) busy = false;
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(createdSecret);
      message = 'Access token copied.';
    } catch {
      error = 'Could not copy automatically. Select the token and copy it manually.';
    }
  }

  const date = (value: string) => new Date(value).toLocaleDateString(undefined, { dateStyle: 'medium' });
  const status = (token: RepositoryAccessToken) =>
    token.revoked_at ? 'Revoked' : new Date(token.expires_at).getTime() <= Date.now() ? 'Expired' : 'Active';
</script>

<svelte:head><title>Access tokens · {slug} · SourceLab</title></svelte:head>

<div class="access-tokens">
  <header>
    <a href={settingsUrl} class="settings-link">Repository settings</a>
    <h1 class="page-title">Access tokens</h1>
    <p class="muted">
      Give automation access to this repository using the official Lore CLI.
      These tokens cannot access other repositories or sign in to SourceLab.
    </p>
  </header>
  {#if error}
    <p role="alert" class="notice error">{error}</p>
  {/if}
  {#if message}
    <p role="status" class="notice">{message}</p>
  {/if}
  {#if loading}
    <p role="status" class="muted">Loading access tokens…</p>
  {:else if listing}
    {#if listing.can_create}
      <form onsubmit={create} class="panel">
        <h2 class="section-title">Create access token</h2>
        <p class="muted">The token follows your repository access. Keep it in your automation’s secret store.</p>
        <div class="fields">
          <label class="field">
            Name
            <input required maxlength="100" placeholder="Build mirror" bind:value={name} class="input" />
          </label>
          <label class="field">
            Expires in days (maximum {listing.max_expiry_days})
            <input type="number" required min="1" max={listing.max_expiry_days} bind:value={expiry} class="input" aria-describedby="repository-token-expiry-policy" />
          </label>
          <div class="field">
            <label for="repository-token-access-mode">Access</label>
            <select id="repository-token-access-mode" bind:value={mode} class="input">
              <option value="read">Read only</option>
              {#if listing.can_create_mirror_write}<option value="mirror_write">Mirror write</option>{/if}
            </select>
          </div>
        </div>
        <p id="repository-token-expiry-policy" class="muted">The instance maximum applies to new Lore tokens only. Existing tokens keep their expiry.</p>
        {#if mode === 'mirror_write'}
          <p class="muted">Allows reading and publishing to unprotected branches in this repository. It cannot bypass branch protection or change repository settings.</p>
        {/if}
        <button type="submit" disabled={busy || !!createdSecret} class="button primary">{mode === 'mirror_write' ? 'Create mirror write token' : 'Create read-only token'}</button>
      </form>
    {:else}
      <p class="notice">New access tokens require an active native Lore repository.</p>
    {/if}
    {#if createdSecret}
      <section class="panel secret-panel">
        <h2 class="section-title">Save your access token now</h2>
        <p class="muted">It won’t be shown again. In the official CLI, run <code>lore auth login &lt;repository-url&gt; --token-type lore --no-browser --non-interactive</code>. Set <code>LORE_TOKEN</code> from your secret store before running the command; don’t pass the secret as a command-line argument.</p>
        <label class="field">
          New access token
          <input readonly value={createdSecret} spellcheck={false} autocomplete="off" class="input secret" />
        </label>
        <div class="actions">
          <button type="button" onclick={copy} class="button">Copy token</button>
          <button type="button" onclick={() => { createdSecret = ''; message = ''; }} class="button">Hide token</button>
        </div>
      </section>
    {/if}
    <section class="panel token-list">
      <h2 class="section-title list-heading">Repository access tokens</h2>
      {#if listing.tokens.length === 0}
        <p class="empty-state muted">No access tokens have been created.</p>
      {:else}
        <ul class="items">
          {#each listing.tokens as token (token.id)}
            <li class="item">
              <div class="item-text">
                <span class="item-title">{token.name}</span>
                <p class="muted">{status(token)} · {token.mode === 'mirror_write' ? 'Mirror write' : 'Read only'} · Created {date(token.created_at)} · Expires {date(token.expires_at)}</p>
              </div>
              {#if status(token) === 'Active'}
                {#if confirming === token.id}
                  <div class="actions">
                    <button type="button" disabled={busy} onclick={() => { confirming = ''; }} class="button">Cancel</button>
                    <button type="button" disabled={busy} onclick={() => revoke(token.id)} class="button danger">Confirm revoke</button>
                  </div>
                {:else}
                  <button type="button" disabled={busy} onclick={() => { confirming = token.id; }} class="button">Revoke</button>
                {/if}
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </section>
    {#key `${context}/${repoId}`}
      <MetadataTokenSettings {repoId} />
      {#if listing.registry_available}
        {#key repoId}<RegistryManifestSettings {repoId} />{/key}
        <RegistryCredentialSettings {repoId} />
      {/if}
    {/key}
  {/if}
</div>

<style>
  .access-tokens { display: grid; gap: var(--space-5); min-width: 0; }
  .settings-link { font: var(--type-body) var(--font-ui); color: var(--color-signal-1); }
  .page-title { margin: var(--space-2) 0; color: var(--color-ink-1); }
  .muted { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); margin: 0; }
  .panel { display: grid; min-width: 0; gap: var(--space-3); padding: var(--space-5); color: var(--color-ink-1); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  .section-title { margin: 0; font-size: 1rem; color: var(--color-ink-1); }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-3); }
  .field { min-width: 0; display: grid; gap: var(--space-2); font: var(--type-body) var(--font-ui); }
  .input { box-sizing: border-box; width: 100%; min-width: 0; min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: inherit; }
  .secret { font-family: var(--font-mono); }
  .secret-panel { border-color: var(--color-signal-1); overflow-wrap: anywhere; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .button { justify-self: start; min-height: 38px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: 500 var(--type-body) var(--font-ui); cursor: pointer; }
  .button:hover:not(:disabled) { background: var(--color-surface-3); }
  .button:disabled { opacity: 0.55; cursor: default; }
  .primary { color: var(--color-signal-1); border-color: var(--color-signal-1); background: var(--color-surface-selected); }
  .danger, .error { color: var(--color-status-error); }
  .notice { margin: 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); font: var(--type-body) var(--font-ui); }
  .token-list { gap: 0; padding: 0; }
  .list-heading, .empty-state, .item { padding: var(--space-4) var(--space-5); }
  .items { list-style: none; margin: 0; padding: 0; }
  .item { display: flex; gap: var(--space-3); align-items: center; justify-content: space-between; min-width: 0; border-top: var(--border-width) solid var(--color-line-1); }
  .item-text { min-width: 0; }
  .item-title { overflow-wrap: anywhere; font-weight: 600; }
  @media (max-width: 560px) {
    .fields { grid-template-columns: minmax(0, 1fr); }
    .item { flex-direction: column; align-items: flex-start; }
  }
</style>
