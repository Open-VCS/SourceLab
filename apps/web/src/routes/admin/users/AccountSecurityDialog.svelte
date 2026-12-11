<script lang="ts">
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { onMount } from 'svelte';
  import {
    type AdminCredentialCapabilities, changeAdminAccountSecurity, readAdminAccountSecurity,
  } from '$lib/api/admin-account-security';
  import { authState, updateSignedInUser } from '$lib/auth.svelte';
  import type { AdminAccount } from '$lib/api/admin-users';

  let { account, close, saved }: { account: AdminAccount; close: () => void; saved: (notice: string) => void } = $props();
  type Action = 'username' | 'email' | 'password' | 'factor';
  let dialog: HTMLDialogElement;
  let capability = $state<AdminCredentialCapabilities>();
  let selected = $state<Action | ''>('');
  let touched = $state(false);
  let available = $derived(Boolean(!capability?.target_is_actor && capability?.actor_can_reauthenticate && capability.target_has_local_password && !capability.target_linked_provider));
  let email = $state('');
  let username = $state('');
  let newPassword = $state('');
  let passwordProof = $state('');
  let code = $state('');
  let busy = $state(false);
  let loading = $state(true);
  let error = $state('');

  onMount(() => {
    const cancel = new AbortController();
    if (!dialog.open) dialog.showModal();
    void readAdminAccountSecurity(account.id, cancel.signal)
      .then((result) => { if (!cancel.signal.aborted) capability = result; })
      .catch((cause) => { if (!cancel.signal.aborted) error = message(cause); })
      .finally(() => { if (!cancel.signal.aborted) loading = false; });
    return () => cancel.abort();
  });

  function message(cause: unknown): string {
    return cause instanceof Error ? cause.message : 'Could not update account security.';
  }

  function selectAction() {
    touched = false;
    email = '';
    username = '';
    newPassword = '';
    passwordProof = '';
    code = '';
    error = '';
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !selected || !touched || !capability?.actor_can_reauthenticate) return;
    if (selected !== 'username' && (selected === 'factor' ? capability.target_is_actor || !capability.target_has_web_factor : !available)) return;
    const action = selected === 'username' ? { username } : selected === 'email' ? { email } : selected === 'password' ? { new_password: newPassword } : { disable_totp: true as const };
    const status = selected === 'username' ? 'Username changed.' : selected === 'email' ? 'Login email changed.' : selected === 'password' ? 'Password replaced.' : 'SourceLab authenticator disabled.';
    busy = true;
    error = '';
    try {
      await changeAdminAccountSecurity(account.id, { current_password: passwordProof, code }, action);
      const current = authState.user;
      if (selected === 'username' && current?.id === account.id) updateSignedInUser({ ...current, username: username.trim().toLowerCase() });
      saved(`@${account.username}: ${status}`);
    } catch (cause) {
      error = message(cause);
    } finally {
      busy = false;
      passwordProof = '';
      newPassword = '';
      code = '';
    }
  }
</script>

<dialog bind:this={dialog} onclose={close} oncancel={(event) => { if (busy) event.preventDefault(); }} aria-labelledby="security-title">
  <form onsubmit={submit}>
    <h2 id="security-title">Account security</h2>
    <p>Manage SourceLab sign-in for <strong>@{account.username}</strong>.</p>
    {#if loading}
      <p role="status">Checking available actions…</p>
    {:else if capability}
      {#if !capability.actor_can_reauthenticate}
        <p>Another administrator with a local password must perform security changes.</p>
      {:else}
        {#if capability.target_is_actor}<p>To change your own email, password, or authenticator, use personal Settings.</p>{:else if !available}<p>External-provider login details cannot be edited here.</p>{/if}
          <label for="account-security-change">Security action</label>
          <select id="account-security-change" bind:value={selected} onchange={selectAction} disabled={busy} required>
            <option value="">Choose an action</option>
            <option value="username">Change username</option>
            {#if available}
              <option value="email">Change login email</option>
              <option value="password">Replace password</option>
            {/if}
            {#if !capability.target_is_actor && capability.target_has_web_factor}<option value="factor">Disable SourceLab authenticator</option>{/if}
          </select>
          {#if selected === 'username'}
            <label for="account-security-username">New username</label>
            <input id="account-security-username" bind:value={username} minlength="2" maxlength="39" autocomplete="off" required disabled={busy} />
            <p>Use letters, numbers and single separating hyphens. Old web links and Lore clone URLs continue to work, but sign-in by username uses the new name. Email and linked providers stay the same.</p>
          {:else if selected === 'email'}
            <label for="account-security-email">New login email</label>
            <input id="account-security-email" type="email" bind:value={email} maxlength="254" autocomplete="off" required disabled={busy} />
            <p>This immediately changes the address the user signs in with. No email verification or notification is sent.</p>
          {:else if selected === 'password'}
            <label for="account-security-password">Replacement password</label>
            <input id="account-security-password" type="password" bind:value={newPassword} minlength={instanceInfo.minimumPasswordLength} maxlength="1024" autocomplete="new-password" required disabled={busy} />
            <p>Use at least {instanceInfo.minimumPasswordLength} characters.</p>
            <p>This becomes the account’s login password, not a one-time password. Share it privately. SourceLab does not send it or force a change on next sign-in.</p>
          {:else if selected === 'factor'}
            <p>This removes the user’s SourceLab authenticator and recovery codes. It does not change MFA at an external identity provider.</p>
          {/if}
          {#if selected}
            {#if selected !== 'username'}<p>The target’s browser sessions and managed Lore access tokens are revoked.</p>{/if}
            <label for="account-security-proof">Your administrator password</label>
            <input id="account-security-proof" type="password" bind:value={passwordProof} autocomplete="current-password" required disabled={busy} />
            {#if capability.actor_requires_factor}
              <label for="account-security-code">Your authenticator or recovery code</label>
              <input id="account-security-code" bind:value={code} autocomplete="one-time-code" required disabled={busy} />
            {/if}
            <label class="check"><input type="checkbox" bind:checked={touched} disabled={busy} /> Confirm this security change for @{account.username}</label>
          {/if}
      {/if}
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="buttons">
      <button type="button" disabled={busy} onclick={() => dialog.close()}>Close</button>
      {#if selected}<button type="submit" class="primary" disabled={busy || !touched}>{busy ? 'Saving…' : 'Apply security change'}</button>{/if}
    </div>
  </form>
</dialog>

<style>
  dialog { width: min(33rem, calc(100% - 2rem)); max-width: calc(100% - 2rem); max-height: calc(100dvh - 2rem); overflow: auto; border: 1px solid var(--sl-border, #64748b); border-radius: .85rem; background: var(--sl-panel-solid, var(--sl-bg, #f8fafc)); color: var(--sl-text); padding: 1rem; }
  dialog::backdrop { background: rgb(0 0 0 / .45); }
  form { display: grid; gap: .65rem; }
  h2, p { margin: 0; overflow-wrap: anywhere; }
  input:not([type='checkbox']), select, button { min-height: 2.4rem; border: 1px solid var(--sl-border, #64748b); border-radius: .55rem; padding: .4rem .65rem; font: inherit; color: inherit; background: var(--sl-surface-2, transparent); min-width: 0; }
  .check, .buttons { display: flex; gap: .6rem; align-items: center; }
  .buttons { justify-content: end; flex-wrap: wrap; }
  .primary { background: var(--sl-primary-strong, #2356af); color: white; border-color: transparent; }
  button:disabled { cursor: not-allowed; opacity: .6; }
  .error { border: 1px solid var(--sl-danger, #b91c1c); border-radius: .6rem; padding: .6rem; }
</style>
