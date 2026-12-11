<script lang="ts">
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { onMount, tick } from 'svelte';
  import { AuthRequestError, fetchAccountCredentialStatus, updateAccountCredentials, type AccountCredentialStatus } from '$lib/api/auth';
  import { authState, updateSignedInUser } from '$lib/auth.svelte';

  type Change = 'email' | 'password';
  let capabilities = $state<AccountCredentialStatus>();
  let loadFailed = $state(false);
  let action = $state<Change>();
  let pending = $state(false);
  let error = $state('');
  let notice = $state('');
  let form = $state<HTMLFormElement>();
  let emailButton = $state<HTMLButtonElement>();
  let passwordButton = $state<HTMLButtonElement>();

  async function load() {
    loadFailed = false;
    try { capabilities = await fetchAccountCredentialStatus(); }
    catch { loadFailed = true; }
  }
  onMount(() => { void load(); });

  function close() {
    const last = action;
    action = undefined;
    error = '';
    if (last === 'email') emailButton?.focus();
    else if (last === 'password') passwordButton?.focus();
  }

  async function open(next: Change) {
    if (pending) return;
    if (action === next) {
      close();
      return;
    }
    action = next;
    error = '';
    notice = '';
    await tick();
    form?.querySelector('input')?.focus();
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!action || pending || !(event.currentTarget instanceof HTMLFormElement)) return;
    const editor = event.currentTarget;
    const fields = new FormData(editor);
    const current = String(fields.get('current_password') ?? '');
    const proof = String(fields.get('code') ?? '').trim();
    const nextEmail = String(fields.get('email') ?? '').trim();
    const nextPassword = String(fields.get('new_password') ?? '');
    const mode = action;
    notice = '';
    error = '';
    if (mode === 'password' && nextPassword !== fields.get('confirm_password')) {
      error = 'The new passwords don’t match.';
      editor.querySelector<HTMLInputElement>('[name="confirm_password"]')?.focus();
      return;
    }
    for (const input of editor.querySelectorAll<HTMLInputElement>('input[type="password"], input[name="code"]')) {
      input.value = '';
    }
    pending = true;
    try {
      const common = { current_password: current, code: proof || undefined };
      const updated = await updateAccountCredentials(mode === 'email'
        ? { ...common, email: nextEmail }
        : { ...common, new_password: nextPassword });
      updateSignedInUser(updated);
      pending = false;
      await tick();
      close();
      notice = mode === 'email'
        ? 'Login email changed. Other browser sessions were signed out.'
        : 'Password changed. Other browser sessions were signed out.';
    } catch (cause) {
      if (cause instanceof AuthRequestError && cause.code === 'mfa_required' && capabilities) {
        capabilities = { ...capabilities, requires_factor: true };
      }
      if (cause instanceof Error && cause.message === 'invalid credentials') {
        error = 'The current password is incorrect, or your session changed.';
      } else {
        error = cause instanceof Error ? cause.message : 'Could not save your account change.';
      }
    } finally {
      pending = false;
    }
  }
</script>

<section class="credentials" aria-labelledby="credentials-heading">
  <div>
    <h2 id="credentials-heading">Sign-in credentials</h2>
    <p>Manage the email and password you use to sign in to SourceLab.</p>
  </div>
  {#if authState.user?.email}
    <dl>
      <div><dt>Current login email</dt><dd>{authState.user.email}</dd></div>
    </dl>
  {/if}
  {#if notice}<p class="notice" role="status">{notice}</p>{/if}
  {#if loadFailed}
    <p role="alert">Could not load your sign-in settings.</p>
    <div class="actions"><button type="button" onclick={load}>Try again</button></div>
  {:else if !capabilities}
    <p role="status">Loading sign-in settings…</p>
  {:else if !capabilities.has_local_password}
    <p>This account has no local password. Manage sign-in with your identity provider, or contact an instance administrator if you need local access.</p>
  {:else}
    <div class="actions">
      <button type="button" bind:this={emailButton} disabled={pending} aria-expanded={action === 'email'} onclick={() => void open('email')}>Change login email</button>
      <button type="button" bind:this={passwordButton} disabled={pending} aria-expanded={action === 'password'} onclick={() => void open('password')}>Change password</button>
    </div>
    {#if action}
      {#key action}
        <form bind:this={form} onsubmit={submit} class="editor" aria-label={action === 'email' ? 'Change login email' : 'Change password'}>
          {#if action === 'email'}
            <label for="account-new-email">New login email</label>
            <input id="account-new-email" name="email" type="email" autocomplete="email" maxlength="254" required disabled={pending} />
            <p>This address is used for local sign-in only. It isn’t verified, and SourceLab won’t send a confirmation or change your linked sign-in providers or invitations.</p>
          {:else}
            <label for="account-new-password">New password</label>
            <input id="account-new-password" name="new_password" type="password" autocomplete="new-password" minlength={instanceInfo.minimumPasswordLength} maxlength="1024" required disabled={pending} />
            <label for="account-confirm-password">Confirm new password</label>
            <input id="account-confirm-password" name="confirm_password" type="password" autocomplete="new-password" minlength={instanceInfo.minimumPasswordLength} maxlength="1024" required disabled={pending} />
            <p>Use at least {instanceInfo.minimumPasswordLength} characters. Spaces are allowed.</p>
          {/if}
          <label for="account-current-password">Current password</label>
          <input id="account-current-password" type="password" name="current_password" autocomplete="current-password" required disabled={pending} />
          {#if capabilities.requires_factor}
            <label for="account-credentials-code">Authenticator or recovery code</label>
            <input id="account-credentials-code" name="code" autocomplete="one-time-code" maxlength="35" required disabled={pending} />
          {/if}
          <p>Saving signs out other browser sessions. This browser stays signed in, and independent Lore automation credentials aren’t revoked.</p>
          {#if error}<p class="error" role="alert">{error}</p>{/if}
          <div class="actions">
            <button type="button" disabled={pending} onclick={close}>Cancel</button>
            <button type="submit" class="primary" disabled={pending}>{pending ? 'Saving…' : action === 'email' ? 'Save login email' : 'Save password'}</button>
          </div>
        </form>
      {/key}
    {/if}
  {/if}
</section>

<style>
  .credentials { display: grid; gap: var(--space-4); min-width: 0; padding: clamp(var(--space-3), 3vw, var(--space-5)); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  p { margin: 0; color: var(--color-ink-2); overflow-wrap: anywhere; }
  h2 + p { margin-top: var(--space-1); }
  dl, dd { margin: 0; }
  dt { color: var(--color-ink-2); font: 650 var(--type-meta) var(--font-ui); }
  dd { overflow-wrap: anywhere; color: var(--color-ink-1); }
  .actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  .editor { display: grid; gap: var(--space-2); max-width: 52ch; padding-top: var(--space-3); border-top: 1px solid var(--color-line-1); }
  label { margin-top: var(--space-1); color: var(--color-ink-1); font: 650 var(--type-meta) var(--font-ui); }
  .editor p { margin-block-end: var(--space-2); font: var(--type-meta) var(--font-ui); }
  .editor input, button { min-height: 40px; min-width: 0; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .editor input { width: 100%; }
  button { font-weight: 650; cursor: pointer; }
  button:not(:disabled):hover { background: var(--color-surface-3); }
  button:disabled { opacity: .65; cursor: not-allowed; }
  .primary { color: var(--color-signal-1); background: var(--color-surface-selected); border-color: var(--color-signal-1); }
  .credentials :is(input, button):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  p.notice { color: var(--color-signal-1); }
  p.error { color: var(--color-status-error); }
  @media (max-width: 560px) { .editor input, button { min-height: 44px; } }
</style>
