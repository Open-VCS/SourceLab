<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import { finishPasskeyLogin, passkeyBrowserAvailable, readPasskeyStatus, requestPasskeyAssertion } from '$lib/api/passkeys';
  import { AuthRequestError } from '$lib/api/auth';
  import { acceptAuthenticatedUser } from '$lib/auth.svelte';

  let { returnTo }: { returnTo: string } = $props();
  let available = $state(false);
  let pending = $state(false);
  let assertion = $state<PublicKeyCredential>();
  let needsCode = $state(false);
  let code = $state('');
  let error = $state('');
  let factorInput = $state<HTMLInputElement>();
  onMount(() => {
    void readPasskeyStatus().then((value) => {
      available = value.enabled && passkeyBrowserAvailable(value.origin);
    }).catch(() => { /* Older or unavailable servers still support password sign-in. */ });
  });

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (pending || (needsCode && !code.trim())) return;
    pending = true;
    error = '';
    try {
      assertion ??= await requestPasskeyAssertion();
      const { user } = await finishPasskeyLogin(assertion, needsCode ? code.trim() : undefined);
      acceptAuthenticatedUser(user);
      await goto(returnTo, { replaceState: true });
    } catch (cause: unknown) {
      if (cause instanceof AuthRequestError && (cause.code === 'mfa_required' || cause.code === 'mfa_invalid')) {
        needsCode = true;
        code = '';
        error = cause.code === 'mfa_invalid' ? cause.message : '';
        pending = false;
        await tick();
        factorInput?.focus();
      } else {
        assertion = undefined;
        needsCode = false;
        code = '';
        if (!(cause instanceof DOMException && cause.name === 'NotAllowedError')) {
          error = cause instanceof Error ? cause.message : 'Passkey sign-in failed.';
        }
      }
    } finally {
      pending = false;
    }
  }
</script>

{#if available}
  <form class="passkey-signin" onsubmit={submit}>
    {#if error}<p class="auth-error" role="alert">{error}</p>{/if}
    {#if needsCode}
      <label for="passkey-factor">Authenticator or recovery code</label>
      <input id="passkey-factor" type="text" autocomplete="one-time-code" maxlength="35" bind:value={code} bind:this={factorInput} disabled={pending} required />
      <p>This account still requires its configured second factor.</p>
    {/if}
    <button type="submit" class="auth-submit" disabled={pending}>
      {pending ? 'Verifying…' : needsCode ? 'Verify second factor' : 'Sign in with a passkey'}
    </button>
  </form>
{/if}

<style>
  .passkey-signin { display: grid; gap: var(--space-2); margin-top: var(--space-3); }
  p { margin: 0; }
  input { min-width: 0; padding: var(--space-2); }
</style>
