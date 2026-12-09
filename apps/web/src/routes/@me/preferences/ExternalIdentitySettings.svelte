<script lang="ts">
  import { page } from '$app/state';
  import { finishWebOIDC, startWebOIDC, unlinkWebOIDC, webOIDCStatus, type WebOIDCStatus } from '$lib/api/web-oidc';

  let info = $state<WebOIDCStatus>();
  let busy = $state(false);
  let error = $state('');
  let message = $state('');
  const linking = $derived(info?.pending === 'link' && page.url.searchParams.get('oidc') === 'continue');

  $effect(() => {
    const controller = new AbortController();
    void webOIDCStatus(controller.signal).then((next) => {
      if (!controller.signal.aborted) info = next;
    }).catch(() => undefined);
    return () => controller.abort();
  });

  async function confirmLink() {
    if (busy) return;
    busy = true;
    error = '';
    message = '';
    try {
      await finishWebOIDC('link');
      info = await webOIDCStatus();
      message = 'External identity linked.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not link the external identity.';
    } finally { busy = false; }
  }

  async function changeLink(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget as HTMLFormElement;
    const data = new FormData(form);
    const password = String(data.get('password') ?? '');
    const factor = String(data.get('factor') ?? '').trim();
    busy = true;
    error = '';
    message = '';
    try {
      if (info?.linked) {
        await unlinkWebOIDC(password, factor);
        window.location.assign('/@me/preferences');
      } else {
        window.location.assign(await startWebOIDC('link', password, factor));
      }
      form.reset();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not update the external identity.';
    } finally { busy = false; }
  }
</script>

{#if info?.enabled || info?.linked}
  <section class="external" aria-labelledby="external-identity-heading">
    <h2 id="external-identity-heading">External identity</h2>
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    {#if message}<p role="status">{message}</p>{/if}
    {#if linking}
      <p>Your external identity was verified. Confirm that you intend to use it to sign in to this SourceLab account.</p>
      <button type="button" disabled={busy} onclick={() => void confirmLink()}>Confirm identity link</button>
    {:else}
      <p>{info.linked ? 'An external identity is linked. Unlinking ends SourceLab sessions opened with that identity.' : 'Link the configured external provider to your existing account. Your local password sign-in will still work.'}</p>
      <form onsubmit={changeLink}>
        <label for="oidc-account-password">Current SourceLab password</label>
        <input id="oidc-account-password" type="password" name="password" autocomplete="current-password" required disabled={busy} />
        <label for="oidc-account-factor">Authenticator or recovery code (if enabled)</label>
        <input id="oidc-account-factor" name="factor" autocomplete="one-time-code" spellcheck="false" maxlength="35" disabled={busy} />
        <button type="submit" disabled={busy}>{info.linked ? 'Unlink external identity' : 'Link external identity'}</button>
      </form>
    {/if}
  </section>
{/if}

<style>
  .external { padding: var(--space-4); margin-block: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); min-width: 0; }
  form { display: grid; gap: var(--space-2); max-width: 480px; }
  h2, p { overflow-wrap: anywhere; }
  p.error { color: var(--color-status-error); }
  button, input { font: var(--type-body) var(--font-ui); color: var(--color-ink-1); padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); min-width: 0; }
  button { cursor: pointer; justify-self: start; }
</style>
