<script lang="ts">
  import { tick } from 'svelte';
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
  import { authState } from '$lib/auth.svelte';
  import {
    confirmEmailVerification, emailVerificationStatus, requestEmailVerification, type EmailVerification,
  } from '$lib/api/auth';

  const { onVerified }: { onVerified?: () => void } = $props();
  let view = $state<EmailVerification>();
  let error = $state('');
  let notice = $state('');
  let working = $state(false);
  let code = $state('');
  let input = $state<HTMLInputElement>();
  let verifiedStatus = $state<HTMLParagraphElement>();
  let reload = $state(0);
  let controller: AbortController | undefined;

  $effect(() => {
    const email = authState.user?.email;
    void reload;
    view = undefined;
    error = '';
    working = false;
    notice = '';
    code = '';
    if (!email) return;

    const next = new AbortController();
    controller = next;
    void emailVerificationStatus(next.signal).then((current) => {
      if (!next.signal.aborted) view = current;
    }).catch(() => {
      if (!next.signal.aborted) error = 'Could not load your email verification status.';
    });
    return () => next.abort();
  });

  async function verify(send: boolean) {
    if (working || !controller || controller.signal.aborted) return;
    const { signal } = controller;
    working = true;
    error = '';
    notice = '';
    try {
      const next = send ? await requestEmailVerification(signal) : await confirmEmailVerification(code.trim(), signal);
      if (signal.aborted) return;
      view = next;
      code = '';
      if (next.verified) onVerified?.();
      if (send) notice = 'The relay accepted your code. Check your inbox and spam folder.';
      await tick();
      if (!signal.aborted) {
        if (view?.verified) verifiedStatus?.focus();
        else input?.focus();
      }
    } catch (cause) {
      if (signal.aborted) return;
      error = cause instanceof Error ? cause.message : 'Could not update email verification.';
      try {
        // An unconfirmed relay response can still mean a code reached the inbox.
        // Also refresh the form if the previous code expired or used its attempts.
        const current = await emailVerificationStatus(signal);
        if (!signal.aborted) view = current;
      } catch { /* Keep the actionable error from the original operation. */ }
    } finally {
      if (!signal.aborted) working = false;
    }
  }
</script>

<SettingsPanel id="email-verification" heading="email-verification-heading" title="Email verification"
  description="Confirm that you can receive email at your current login address. This does not change how you sign in or subscribe you to email.">
  {#if error}<p role="alert">{error}</p>{/if}
  {#if !view}
    {#if error}
      <div><button type="button" onclick={() => reload++}>Try again</button></div>
    {:else}
      <p role="status">Checking email verification…</p>
    {/if}
  {:else if view.verified}
    <p role="status" tabindex="-1" bind:this={verifiedStatus}>Your current email is verified.</p>
  {:else if !view.available}
    <p role="status">{view.reason}</p>
  {:else}
    <p>Current address: <strong>{authState.user?.email}</strong></p>
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if view.pending}
      <form onsubmit={(event) => { event.preventDefault(); void verify(false); }}>
        <label for="email-verification-code">Verification code</label>
        <input id="email-verification-code" name="code" autocomplete="one-time-code" autocapitalize="off"
          spellcheck={false} maxlength="43" bind:value={code} bind:this={input} required />
        <div class="settings-actions">
          <button type="submit" aria-disabled={working || undefined}>Verify email</button>
          <button type="button" aria-disabled={working || undefined} onclick={() => void verify(true)}>Send a new code</button>
        </div>
      </form>
    {:else}
      <div><button type="button" aria-disabled={working || undefined} onclick={() => void verify(true)}>Send verification code</button></div>
    {/if}
    {#if working}<p role="status">Working…</p>{/if}
  {/if}
</SettingsPanel>
