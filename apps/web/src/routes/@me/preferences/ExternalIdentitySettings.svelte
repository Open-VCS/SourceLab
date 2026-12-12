<script lang="ts">
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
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
  <SettingsPanel heading="external-identity-heading" title="External identity">
    {#if error}<p role="alert">{error}</p>{/if}
    {#if message}<p role="status">{message}</p>{/if}
    {#if linking}
      <p>Your external identity was verified. Confirm that you intend to use it to sign in to this VersionLab account.</p>
      <button type="button" disabled={busy} onclick={() => void confirmLink()}>Confirm identity link</button>
    {:else}
      <p>{info.linked ? 'An external identity is linked. Unlinking ends VersionLab sessions opened with that identity.' : 'Link the configured external provider to your existing account. Your local password sign-in will still work.'}</p>
      <form onsubmit={changeLink}>
        <label for="oidc-account-password">Current VersionLab password</label>
        <input id="oidc-account-password" type="password" name="password" autocomplete="current-password" required disabled={busy} />
        <label for="oidc-account-factor">Authenticator or recovery code (if enabled)</label>
        <input id="oidc-account-factor" name="factor" autocomplete="one-time-code" spellcheck="false" maxlength="35" disabled={busy} />
        <button type="submit" disabled={busy}>{info.linked ? 'Unlink external identity' : 'Link external identity'}</button>
      </form>
    {/if}
  </SettingsPanel>
{/if}
