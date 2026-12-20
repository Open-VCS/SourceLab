<script lang="ts">
  import AuthPage from '$lib/components/AuthPage.svelte';
  import { onMount } from 'svelte';
  import { readRegistrationWelcome } from '$lib/api/registration-welcome';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { authState, registerUser } from '$lib/auth.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';

  let welcome = $state('');
  onMount(() => {
    const request = new AbortController();
    void readRegistrationWelcome(request.signal).then((markdown) => {
      if (!request.signal.aborted) welcome = markdown;
    }).catch(() => {
      // Optional public content must never block account creation.
    });
    return () => request.abort();
  });

  let username = $state('');
  let email = $state('');
  let password = $state('');
  let pending = $state(false);
  const inviteOnly = $derived(!instanceInfo.allowPublicRegistration && instanceInfo.allowInvitationRegistration);

  const handleSubmit = async (event: SubmitEvent): Promise<void> => {
    event.preventDefault();
    // Password managers can populate the inputs without dispatching the input
    // events `bind:value` depends on, leaving the reactive state stale (often
    // empty). Read the submitted form data so generated and autofilled
    // credentials are submitted exactly as shown.
    const form = event.currentTarget;
    const data = form instanceof HTMLFormElement ? new FormData(form) : null;
    const submittedUsername = String(data?.get('username') ?? username);
    const submittedEmail = String(data?.get('email') ?? email);
    const submittedPassword = String(data?.get('password') ?? password);
    username = submittedUsername;
    email = submittedEmail;
    password = submittedPassword;
    pending = true;

    const inviteCode = instanceInfo.allowInvitationRegistration ? String(data?.get('invite_code') ?? '').trim() : '';
    const ok = await (inviteCode
      ? registerUser(submittedUsername, submittedEmail, submittedPassword, inviteCode)
      : registerUser(submittedUsername, submittedEmail, submittedPassword));
    if (ok) {
      void goto(resolve('/'), { replaceState: true });
    } else {
      pending = false;
    }
  };
</script>

<svelte:head>
  <title>Register — {instanceInfo.name}</title>
</svelte:head>

<AuthPage title="Create your account" titleId="register-title" error={authState.error}>

    {#if instanceInfo.canStartRegistration}
    {#if welcome}<div class="registration-welcome"><MarkdownView source={welcome} compact /></div>{/if}
    {#if inviteOnly}<p>Registration requires an invitation from an instance administrator.</p>{/if}
    <form onsubmit={handleSubmit} novalidate>
      <div class="auth-field">
        <label for="register-username">Username</label>
        <input
          id="register-username"
          type="text"
          name="username"
          autocomplete="username"
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          required
          bind:value={username}
          disabled={pending}
        />
      </div>

      <div class="auth-field">
        <label for="register-email">Email</label>
        <input
          id="register-email"
          type="email"
          name="email"
          autocomplete="email"
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          inputmode="email"
          required
          bind:value={email}
          disabled={pending}
        />
      </div>

      <div class="auth-field">
        <label for="register-password">Password</label>
        <input
          id="register-password"
          type="password"
          name="password"
          autocomplete="new-password"
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          required
          minlength={instanceInfo.minimumPasswordLength}
          maxlength="1024"
          aria-describedby="register-password-help"
          bind:value={password}
          disabled={pending}
        />
        <p id="register-password-help">Use at least {instanceInfo.minimumPasswordLength} characters.</p>
      </div>

      {#if instanceInfo.allowInvitationRegistration}
        <div class="auth-field">
          <label for="register-invite">Invitation code</label>
          <input id="register-invite" type="password" name="invite_code" autocomplete="off"
            autocapitalize="none" spellcheck="false" maxlength="43" required={inviteOnly} disabled={pending} />
        </div>
      {/if}
      <button type="submit" class="auth-submit" disabled={pending}>
        {pending ? 'Creating account…' : 'Create account'}
      </button>
    </form>
    {:else}
      <p class="auth-alt" role="status">Registration is disabled on this instance. Contact an administrator if you need an account.</p>
    {/if}

    <p class="auth-alt">
      Already have an account?
      <a href={resolve('/sign-in')}>Sign in</a>
    </p>
</AuthPage>

<style>
  .registration-welcome {
    margin-bottom: var(--space-5);
    min-width: 0;
  }
</style>
