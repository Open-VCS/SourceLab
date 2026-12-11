<script lang="ts">
  import { tick } from 'svelte';
  import ExternalSignIn from './ExternalSignIn.svelte';
  import PasskeySignIn from './PasskeySignIn.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { goto } from '$app/navigation';
  import { browser } from '$app/environment';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { authenticate, authState } from '$lib/auth.svelte';

  let email = $state('');
  let password = $state('');
  let pending = $state(false);
  let code = $state('');
  let factor = $state<HTMLInputElement>();

  // Only same-origin absolute paths are accepted so the query cannot bounce
  // the browser to another site after sign-in.
  const requestedReturnTo = $derived(browser ? (page.url.searchParams.get('return_to') ?? '').trim() : '');
  const returnTo = $derived(
    requestedReturnTo.startsWith('/') &&
      !requestedReturnTo.startsWith('//') &&
      !requestedReturnTo.startsWith('/\\')
      ? requestedReturnTo
      : '/',
  );

  const handleSubmit = async (event: SubmitEvent): Promise<void> => {
    event.preventDefault();
    // Password managers can populate the inputs without dispatching the input
    // events `bind:value` depends on, leaving the reactive state stale (often
    // empty). Read the submitted form data so autofilled credentials are used.
    const form = event.currentTarget;
    const data = form instanceof HTMLFormElement ? new FormData(form) : null;
    const submittedEmail = String(data?.get('email') ?? email);
    const submittedPassword = String(data?.get('password') ?? password);
    email = submittedEmail;
    password = submittedPassword;
    pending = true;
    const proof = String(data?.get('second-factor') ?? code).trim();
    const ok = await (proof ? authenticate(submittedEmail, submittedPassword, proof) : authenticate(submittedEmail, submittedPassword));
    if (ok) {
      void goto(returnTo === '/' ? resolve('/') : returnTo, { replaceState: true });
    } else {
      pending = false;
      if (authState.needsSecondFactor) { code = ''; await tick(); factor?.focus(); }
    }
  };
</script>

<svelte:head>
  <title>Sign in — SourceLab</title>
</svelte:head>

<section class="auth-page" aria-labelledby="sign-in-title">
  <div class="auth-card">
    <h1 id="sign-in-title">Sign in to SourceLab</h1>

    {#if authState.error}
      <div class="auth-error" role="alert" aria-live="assertive">
        {authState.error}
      </div>
    {/if}

    <form onsubmit={handleSubmit} novalidate>
      <div class="auth-field">
        <label for="sign-in-email">Email</label>
        <input
          id="sign-in-email"
          type="email"
          name="email"
          autocomplete="username"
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
        <label for="sign-in-password">Password</label>
        <input
          id="sign-in-password"
          type="password"
          name="password"
          autocomplete="current-password"
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          required
          bind:value={password}
          disabled={pending}
        />
      </div>

      {#if authState.needsSecondFactor}
        <div class="auth-field">
          <label for="sign-in-factor">Authenticator or recovery code</label>
          <input id="sign-in-factor" name="second-factor" autocomplete="one-time-code" autocapitalize="none"
            spellcheck="false" maxlength="35" bind:value={code} bind:this={factor} disabled={pending}
            aria-describedby="factor-help" />
          <small id="factor-help">Enter a fresh six-digit code or an unused recovery code.</small>
        </div>
      {/if}
      <button type="submit" class="auth-submit" disabled={pending}>
        {pending ? 'Signing in…' : 'Sign in'}
      </button>
    </form>

    <PasskeySignIn {returnTo} />
    <ExternalSignIn />

    <p class="auth-alt">
      {#if instanceInfo.canStartRegistration}
        Don't have an account? <a href={resolve('/register')}>Create one</a>
      {:else}
        Registration is disabled on this instance.
      {/if}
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
