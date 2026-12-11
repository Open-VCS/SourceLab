<script lang="ts">
  import NotificationPreferences from '$lib/components/NotificationPreferences.svelte';
  import AuthenticatorSettings from './AuthenticatorSettings.svelte';
  import PasskeySettings from './PasskeySettings.svelte';
  import AccountCredentialsSettings from './AccountCredentialsSettings.svelte';
  import ExternalIdentitySettings from './ExternalIdentitySettings.svelte';
  import { goto } from '$app/navigation';
  import {
    createLoreToken,
    listLoreTokens,
    revokeLoreToken,
    type LoreScope,
    type ManagedLoreToken,
    type LoreTokenMetadata,
  } from '$lib/api/auth';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import {
    buildLoreCloneCommand,
    buildLoreLoginCommand,
    resolveLoreAuthUrl,
  } from '$lib/lore';

  export const prerender = false;

  initialiseAuth();

  let tokenData = $state<ManagedLoreToken | null>(null);
let tokens = $state<LoreTokenMetadata[]>([]);
let loaded = $state(false);
  let name = $state('');
  let scope = $state<LoreScope>('lore:read');
  let expiresInDays = $state<30 | 90 | 365>(90);
  let loading = $state(false);
  let error = $state<string | null>(null);
  let copied = $state(false);
  let copyTimer: ReturnType<typeof setTimeout> | undefined;
  let cmdCopied = $state(false);
  let cmdCopyTimer: ReturnType<typeof setTimeout> | undefined;

  // The browser origin is the web public URL when the API omits auth_url.
  const browserOrigin: string | null =
    typeof window === 'undefined' ? null : window.location.origin;
  const resolvedAuthUrl = $derived(
    resolveLoreAuthUrl(tokenData?.auth_url, browserOrigin),
  );
  const loginCommand = $derived(
    tokenData
      ? buildLoreLoginCommand(
          tokenData.token,
          tokenData.remote_url,
          resolvedAuthUrl,
        )
      : '',
  );
  const cloneCommand = $derived(
    tokenData ? buildLoreCloneCommand(tokenData.remote_url) : '',
  );

  const loadTokens = async (): Promise<void> => {
    loading = true;
    error = null;
    try {
      tokens = await listLoreTokens();
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to load Lore tokens';
    } finally {
      loading = false;
    }
  };

  const requestToken = async (): Promise<void> => {
    loading = true;
    error = null;
    copied = false;
    try {
      const canonicalScopes = scope === 'lore:write' ? 'lore:read lore:write' : 'lore:read';
      tokenData = await createLoreToken(name.trim() || 'Lore CLI token', canonicalScopes, expiresInDays);
      name = '';
      tokens = await listLoreTokens();
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to create a Lore token';
    } finally {
      loading = false;
    }
  };

  const revokeToken = async (id: string): Promise<void> => {
    loading = true;
    error = null;
    try {
      await revokeLoreToken(id);
      tokens = tokens.filter((token) => token.id !== id);
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to revoke the token';
    } finally {
      loading = false;
    }
  };

  const copyToken = async (): Promise<void> => {
    if (!tokenData || !navigator.clipboard) return;
    try {
      await navigator.clipboard.writeText(tokenData.token);
      copied = true;
      if (copyTimer) clearTimeout(copyTimer);
      copyTimer = setTimeout(() => {
        copied = false;
      }, 2400);
    } catch {
      copied = false;
      error = 'Unable to copy the token. Select it and copy manually.';
    }
  };

  const copyCommand = async (): Promise<void> => {
    if (!tokenData || !navigator.clipboard) return;
    try {
      await navigator.clipboard.writeText(loginCommand);
      cmdCopied = true;
      if (cmdCopyTimer) clearTimeout(cmdCopyTimer);
      cmdCopyTimer = setTimeout(() => {
        cmdCopied = false;
      }, 2400);
    } catch {
      cmdCopied = false;
      error = 'Unable to copy the command. Select it and copy manually.';
    }
  };

  $effect(() => {
    if (authState.status === 'anonymous') {
      void goto('/sign-in', { replaceState: true });
    } else if (authState.isAuthenticated && !loaded) {
      loaded = true;
      void loadTokens();
    }
  });
</script>

<svelte:head>
  <title>Preferences — SourceLab</title>
  <meta name="description" content="Manage your personal SourceLab preferences." />
</svelte:head>

{#if authState.status === 'loading'}
  <section class="page-state" aria-live="polite" aria-busy="true">
    <p>Checking your session…</p>
  </section>
{:else if authState.isAuthenticated}
  <main class="preferences-page" aria-labelledby="preferences-title">
    <div class="preferences-heading">
      <p class="eyebrow">Personal account</p>
      <h1 id="preferences-title">Preferences</h1>
      <p class="intro">Manage the credentials and settings that help your source work stay connected.</p>
    </div>

    <AccountCredentialsSettings />
    <AuthenticatorSettings />
    <PasskeySettings />
    <ExternalIdentitySettings />

    <section class="token-panel" aria-labelledby="token-title">
      <div class="panel-heading">
        <div>
          <p class="eyebrow">Lore access</p>
          <h2 id="token-title">Authentication token</h2>
        </div>
        <span class="status">Session protected</span>
      </div>
      <p class="panel-copy">Use this token with Lore CLI and other Lore tools to authenticate as your SourceLab account. Keep it private and regenerate it if you think it has been exposed.</p>

      {#if error}
        <div class="token-error" role="alert">
          <p>{error}</p>
          <button class="secondary-button" type="button" onclick={loadTokens}>Try again</button>
        </div>
      {/if}

      <form class="token-form" onsubmit={(event) => { event.preventDefault(); void requestToken(); }}>
        <label class="token-label" for="token-name">Token name</label>
        <input id="token-name" bind:value={name} placeholder="Lore CLI token" maxlength="255" />
        <label class="token-label" for="token-scope">Scope</label>
        <select id="token-scope" bind:value={scope}>
          <option value="lore:read">Read Lore repositories</option>
          <option value="lore:write">Read and write Lore repositories</option>
        </select>
        <label class="token-label" for="token-expiry">Expires in</label>
        <select id="token-expiry" bind:value={expiresInDays}>
          <option value={30}>30 days</option><option value={90}>90 days</option><option value={365}>365 days</option>
        </select>
        <button class="primary-button" type="submit" aria-label="Regenerate token" disabled={loading}>Create token</button>
      </form>

      {#if tokenData}
        <div class="token-reveal" aria-live="polite">
          <strong>Token created — copy it now. It will not be shown again.</strong>
          <textarea id="lore-token" class="token-value" readonly rows="3" value={tokenData.token}></textarea>
          <div class="token-actions">
            <button class="primary-button" type="button" onclick={copyToken}>{copied ? 'Copied' : 'Copy token'}</button>
            <button class="secondary-button" type="button" onclick={copyCommand}>{cmdCopied ? 'Copied' : 'Copy command'}</button>
          </div>

          <div class="token-instructions">
            <h3>Use it with the Lore CLI</h3>
            <ol>
              <li>Keep this token private. SourceLab will not show it again.</li>
              <li>
                Log in with the auth URL advertised by this deployment. The token
                stays in <code>LORE_TOKEN</code> instead of the Lore process arguments.
                <code class="command-line">{loginCommand}</code>
              </li>
              <li>
                Clone a repository.
                <code class="command-line">{cloneCommand}</code>
              </li>
            </ol>
            {#if !tokenData.auth_url}
              <p class="auth-url-note">
                {#if resolvedAuthUrl}
                  No auth URL was advertised; using this page's origin ({resolvedAuthUrl}).
                {:else}
                  No auth URL was advertised. Add --auth-url with your SourceLab URL before logging in.
                {/if}
              </p>
            {/if}
          </div>
        </div>
      {/if}

      <div class="token-list">
        <h3>Active tokens</h3>
        {#if loading && tokens.length === 0}<div class="token-loading">Loading tokens…</div>
        {:else if tokens.length === 0}<p class="expiration">No managed tokens yet.</p>
        {:else}
          {#each tokens as token (token.id)}
            <article class="token-row">
              <div><strong>{token.name}</strong><p>{token.scopes} · Expires {token.expires_at}</p></div>
              <button class="secondary-button" type="button" onclick={() => revokeToken(token.id)} disabled={loading}>Revoke</button>
            </article>
          {/each}
        {/if}
      </div>
    </section>
    <NotificationPreferences />
  </main>
{/if}

<style>
  .page-state { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .preferences-page { width: min(var(--layout-reading), calc(100% - var(--space-6) * 2)); margin: var(--space-12) auto var(--space-16); }
  .preferences-heading { padding-bottom: var(--space-8); border-bottom: 1px solid var(--color-line-1); }
  .eyebrow { margin: 0 0 var(--space-3); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: .12em; text-transform: uppercase; }
  h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); letter-spacing: -.04em; }
  .intro { max-width: 560px; margin: var(--space-3) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .token-panel { margin-top: var(--space-8); padding: var(--space-6); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .panel-heading { display: flex; align-items: start; justify-content: space-between; gap: var(--space-4); }
  h2 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .status { flex: none; padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-signal-1); background: var(--color-signal-subtle); font: var(--type-caption) var(--font-ui); }
  .panel-copy { margin: var(--space-4) 0 var(--space-6); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .token-label { display: block; margin-bottom: var(--space-2); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .token-form { display: grid; gap: var(--space-2); margin-bottom: var(--space-6); }
  input, select { min-height: 40px; box-sizing: border-box; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .token-value { display: block; width: 100%; max-width: 100%; box-sizing: border-box; overflow-wrap: anywhere; white-space: pre-wrap; resize: vertical; padding: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); line-height: 1.6; }
  .token-value:focus { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }
  button { min-height: 40px; padding: var(--space-2) var(--space-3); border-radius: var(--radius-control); font: 600 var(--type-meta) var(--font-ui); cursor: pointer; }
  .primary-button { border: 1px solid var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); }
  .token-form .primary-button { justify-self: start; margin-top: var(--space-2); }
  .primary-button:hover { border-color: var(--color-signal-2); background: var(--color-signal-2); }
  .secondary-button { border: 1px solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-3); }
  .secondary-button:hover { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  button:disabled { color: var(--color-ink-disabled); border-color: var(--color-line-1); background: var(--color-surface-2); cursor: wait; }
  .expiration { margin: var(--space-4) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .token-loading { padding: var(--space-5); border: 1px dashed var(--color-line-2); color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .token-reveal { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-3); margin: var(--space-6) 0; padding: var(--space-4); border: 1px solid var(--color-signal-1); border-radius: var(--radius-control); }
  .token-reveal > * { min-width: 0; }
  .token-actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .token-instructions { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-3); min-width: 0; margin-top: var(--space-2); padding-top: var(--space-4); border-top: 1px solid var(--color-line-1); }
  .token-instructions h3 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); }
  .token-instructions ol { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-3); min-width: 0; margin: 0; padding-left: var(--space-5); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .token-instructions li { min-width: 0; overflow-wrap: anywhere; }
  .command-line { display: block; box-sizing: border-box; max-width: 100%; margin-top: var(--space-2); padding: var(--space-2) var(--space-3); overflow-x: auto; overflow-wrap: anywhere; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); white-space: pre-wrap; }
  .auth-url-note { margin: 0; overflow-wrap: anywhere; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .token-list { margin-top: var(--space-8); }
  .token-list h3 { margin: 0 0 var(--space-3); font: 600 var(--type-subheading) var(--font-ui); }
  .token-row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); padding: var(--space-3) 0; border-top: 1px solid var(--color-line-1); }
  .token-row p { margin: var(--space-1) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .token-error { padding: var(--space-4); border: 1px solid var(--color-status-error); border-radius: var(--radius-control); color: var(--color-status-error); font: var(--type-body) var(--font-ui); }
  .token-error p { margin: 0 0 var(--space-3); }
  :global(:focus-visible) { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }
  @media (max-width: 640px) {
    .preferences-page { width: calc(100% - var(--space-6) * 2); margin-top: var(--space-8); }
    .token-panel { padding: var(--space-4); }
    .panel-heading { display: grid; }
    .status { justify-self: start; }
  }
  /* biome-ignore lint/complexity/noImportantStyles lint/style/noDescendingSpecificity: The reduced-motion override must beat component transitions, which the universal selector cannot do without !important. */
  @media (prefers-reduced-motion: reduce) { *, *::before, *::after { transition-duration: .01ms !important; } }
</style>
