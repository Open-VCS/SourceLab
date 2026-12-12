<script lang="ts">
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
  <title>Register — SourceLab</title>
</svelte:head>

<section class="auth-page" aria-labelledby="register-title">
  <div class="auth-card">
    <h1 id="register-title">Create your account</h1>

    {#if authState.error}
      <div class="auth-error" role="alert" aria-live="assertive">
        {authState.error}
      </div>
    {/if}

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
  </div>
</section>

<style>
  .auth-page {
    display: flex;
    justify-content: center;
    padding: var(--space-20) var(--space-6);
  }

  .auth-card {
    width: 100%;
    max-width: 400px;
    padding: var(--space-8);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }

  .auth-card h1 {
    margin: 0 0 var(--space-6);
    font: 650 var(--type-heading) var(--font-ui);
    letter-spacing: -0.035em;
  }

  .registration-welcome {
    margin-bottom: var(--space-5);
    min-width: 0;
  }

  .auth-error {
    margin-bottom: var(--space-4);
    padding: var(--space-3);
    border: 1px solid var(--color-status-error);
    border-radius: var(--radius-control);
    color: var(--color-status-error);
    font: var(--type-meta) var(--font-ui);
  }

  .auth-field {
    margin-bottom: var(--space-4);
  }

  .auth-field label {
    display: block;
    margin-bottom: var(--space-2);
    color: var(--color-ink-2);
    font: 500 var(--type-body) var(--font-ui);
  }

  .auth-field input {
    width: 100%;
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-control);
    color: var(--color-ink-1);
    background: var(--color-surface-2);
    font: var(--type-body) var(--font-ui);
  }

  .auth-field input:focus-visible {
    outline: 2px solid var(--color-signal-1);
    outline-offset: var(--space-1);
  }

  .auth-field input:disabled {
    color: var(--color-ink-disabled);
    cursor: wait;
  }

  .auth-submit {
    width: 100%;
    min-height: 40px;
    margin-top: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-signal-1);
    border-radius: var(--radius-control);
    color: var(--color-canvas);
    background: var(--color-signal-1);
    font: 600 var(--type-body) var(--font-ui);
    cursor: pointer;
  }

  .auth-submit:hover:not(:disabled) {
    background: var(--color-signal-2);
    border-color: var(--color-signal-2);
  }

  .auth-submit:disabled {
    opacity: 0.6;
    cursor: wait;
  }

  .auth-alt {
    margin: var(--space-6) 0 0;
    color: var(--color-ink-3);
    font: var(--type-meta) var(--font-ui);
    text-align: center;
  }

  .auth-alt a {
    color: var(--color-signal-1);
    text-decoration: underline;
    text-underline-offset: var(--space-1);
  }

  .auth-alt a:hover {
    color: var(--color-signal-2);
  }
</style>
