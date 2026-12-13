<script lang="ts">
  import { page } from '$app/state';
  import { browser } from '$app/env';
  import { tick } from 'svelte';
  import { ExternalAuthError, finishWebOIDC, startWebOIDC, webOIDCStatus, type WebOIDCStatus } from '$lib/api/web-oidc';

  let info = $state<WebOIDCStatus>();
  let busy = $state(false);
  let error = $state('');
  let needsFactor = $state(false);
  let factorInput = $state<HTMLInputElement>();
  const returned = $derived(browser ? page.url.searchParams.get('oidc') : null);

  $effect(() => {
    const controller = new AbortController();
    void webOIDCStatus(controller.signal).then((next) => {
      if (!controller.signal.aborted) info = next;
    }).catch(() => undefined);
    return () => controller.abort();
  });

  async function start() {
    if (busy) return;
    busy = true;
    error = '';
    try { window.location.assign(await startWebOIDC('sign_in')); }
    catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not start external sign-in.';
      busy = false;
    }
  }

  async function finish(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    const proof = String(new FormData(event.currentTarget as HTMLFormElement).get('factor') ?? '').trim();
    busy = true;
    error = '';
    try {
      await finishWebOIDC('sign_in', proof);
      window.location.assign('/');
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not complete external sign-in.';
      busy = false;
      if (cause instanceof ExternalAuthError && cause.factorRequired) {
        needsFactor = true;
        await tick();
        factorInput?.focus();
      }
    }
  }
</script>

{#if info?.enabled || returned === 'failed' || returned === 'continue'}
  <section class="external" aria-label="External sign-in">
    {#if error}
      <p role="alert" class="error">{error}</p>
    {:else if returned === 'failed'}
      <p role="alert" class="error">External sign-in could not be verified. Use local sign-in or start again.</p>
    {/if}
    {#if returned === 'continue' && info?.pending === 'link'}
      <p>External identity verified. Confirm the link in your SourceLab preferences.</p>
      <a href="/@me/preferences?oidc=continue">Finish linking in Preferences</a>
    {:else if returned === 'continue' && info?.pending === 'sign_in'}
      <form onsubmit={finish}>
        <p>Your external identity was verified. Continue to your linked SourceLab account.</p>
        {#if needsFactor}
          <label for="oidc-sign-in-factor">Authenticator or recovery code</label>
          <input id="oidc-sign-in-factor" name="factor" autocomplete="one-time-code" spellcheck="false"
            maxlength="35" required bind:this={factorInput} disabled={busy} />
        {/if}
        <button type="submit" disabled={busy}>Continue external sign-in</button>
      </form>
    {:else if info?.enabled}
      {#if returned === 'continue'}<p>This external sign-in attempt has expired. Start again.</p>{/if}
      <button type="button" disabled={busy} onclick={() => void start()}>Sign in with external provider</button>
    {/if}
  </section>
{/if}

<style>
  .external { display: grid; gap: var(--space-2); margin-top: var(--space-4); padding-block: var(--space-4); border-top: var(--border-width) solid var(--color-line-1); }
  form { display: grid; gap: var(--space-2); }
  p { overflow-wrap: anywhere; margin: 0; }
  p.error { color: var(--color-status-error); }
  button, input { font: var(--type-body) var(--font-ui); color: var(--color-ink-1); padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); min-width: 0; }
  button { cursor: pointer; width: 100%; }
  a { color: var(--color-signal-1); }
</style>
