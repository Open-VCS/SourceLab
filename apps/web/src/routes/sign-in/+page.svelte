<script lang="ts">
  import AuthPage from '$lib/components/AuthPage.svelte';
  import { tick } from 'svelte';
  import ExternalSignIn from './ExternalSignIn.svelte';
  import PasskeySignIn from './PasskeySignIn.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { goto } from '$app/navigation';
  import { browser } from '$app/env';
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
  <title>Sign in — {instanceInfo.name}</title>
</svelte:head>

<AuthPage title="Sign in to {instanceInfo.name}" titleId="sign-in-title" error={authState.error}>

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
</AuthPage>
