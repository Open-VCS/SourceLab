<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import {
    approveDevice,
    denyDevice,
    fetchDeviceAuthorization,
    type DeviceAuthorization,
    type DeviceScope,
  } from '$lib/api/lore';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  initialiseAuth();

  type Decision = 'approved' | 'denied';

  const userCode = $derived((page.url.searchParams.get('user_code') ?? '').trim());
  const returnTo = $derived(
    userCode ? `/device?user_code=${encodeURIComponent(userCode)}` : '/device',
  );

  let authorization = $state<DeviceAuthorization | null>(null);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let loading = $state(true);
  let submitting = $state<Decision | null>(null);
  let decision = $state<Decision | null>(null);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  let error = $state<string | null>(null);
  let loadedCode = '';

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const settledStatus = $derived(
    decision ?? (authorization && authorization.status !== 'pending' ? authorization.status : null),
  );

  const load = async (code: string): Promise<void> => {
    loading = true;
    error = null;
    try {
      authorization = await fetchDeviceAuthorization(code);
    } catch (cause: unknown) {
      authorization = null;
      error = cause instanceof Error ? cause.message : 'Unable to load this device request';
    } finally {
      loading = false;
    }
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const decide = async (choice: Decision): Promise<void> => {
    if (authorization?.status !== 'pending' || submitting || decision) return;
    submitting = choice;
    error = null;
    try {
      const result = choice === 'approved'
        ? await approveDevice(authorization.user_code)
        : await denyDevice(authorization.user_code);
      decision = result.status;
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to record your decision';
    } finally {
      submitting = null;
    }
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const describeScope = (scope: DeviceScope): string =>
    scope === 'lore:write'
      ? 'Read and write repository content'
      : 'Read repositories and their metadata';

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const settledMessage = (status: string): string => {
    switch (status) {
      case 'approved':
        return 'This request has already been approved. Return to your device to finish signing in.';
      case 'denied':
        return 'This request was denied. The device cannot sign in with this code.';
      case 'consumed':
        return 'This request was already completed. If you did not expect it, review your active Lore tokens.';
      case 'expired':
        return 'This request has expired. Start a new sign-in from your device to get a fresh code.';
      default:
        return 'This request is no longer pending.';
    }
  };

  // Read `page.url` only inside effects: eager access breaks prerendered SSR.
  $effect(() => {
    if (authState.status === 'anonymous') {
      void goto(`/sign-in?return_to=${encodeURIComponent(returnTo)}`, { replaceState: true });
    }
  });

  $effect(() => {
    if (!authState.isAuthenticated) return;
    if (userCode === '') {
      loading = false;
      return;
    }
    if (loadedCode === userCode) return;
    loadedCode = userCode;
    void load(userCode);
  });
</script>

<svelte:head>
  <title>Approve device sign-in — SourceLab</title>
  <meta name="description" content="Review and approve a device sign-in request for your SourceLab account." />
</svelte:head>

<section class="device-page" aria-labelledby="device-title">
  {#if authState.status === 'loading'}
    <div class="device-card" aria-live="polite" aria-busy="true">
      <p class="device-muted">Checking your session…</p>
    </div>
  {:else if authState.status === 'anonymous'}
    <div class="device-card" aria-live="polite">
      <p class="device-muted">Redirecting you to sign in…</p>
    </div>
  {:else if userCode === ''}
    <div class="device-card">
      <p class="eyebrow">Device sign-in</p>
      <h1 id="device-title">Device approval</h1>
      <p class="device-copy">
        This page is missing a verification code. Return to your device and open the sign-in link it
        shows, or enter the code it displays on the sign-in page.
      </p>
      <a class="device-link" href="/dashboard">Back to your dashboard</a>
    </div>
  {:else if loading}
    <div class="device-card" aria-live="polite" aria-busy="true">
      <p class="device-muted">Loading this device request…</p>
    </div>
  {:else if authorization === null}
    <div class="device-card">
      <p class="eyebrow">Device sign-in</p>
      <h1 id="device-title">Request not available</h1>
      <div class="device-error" role="alert">{error ?? 'This device request could not be found.'}</div>
      <p class="device-copy">
        Check that the code in the link matches the one shown on your device. Invalid and expired
        codes cannot be approved.
      </p>
      <a class="device-link" href="/dashboard">Back to your dashboard</a>
    </div>
  {:else}
    <div class="device-card" aria-busy={submitting !== null}>
      <p class="eyebrow">Device sign-in</p>
      <h1 id="device-title">Approve this device?</h1>
      <p class="device-copy">
        A device is asking to sign in to your SourceLab account through
        <code class="device-client">{authorization.client_id}</code>.
      </p>

      <div class="device-code-block">
        <span class="device-label" id="device-code-label">Verification code</span>
        <code class="device-code" aria-labelledby="device-code-label">{authorization.user_code}</code>
      </div>

      <section class="device-scopes" aria-labelledby="device-scopes-title">
        <h2 id="device-scopes-title">This device will be able to</h2>
        <ul>
          {#each authorization.scopes as scope (scope)}
            <li>{describeScope(scope)}</li>
          {/each}
        </ul>
      </section>

      {#if error}
        <div class="device-error" role="alert" aria-live="assertive">{error}</div>
      {/if}

      {#if settledStatus}
        <div class="device-settled" role="status" aria-live="polite">
          <strong>{settledStatus === 'approved' ? 'Device approved' : 'Request closed'}</strong>
          <p>{settledMessage(settledStatus)}</p>
        </div>
      {:else}
        <p class="device-warning">
          Only approve if you started this sign-in on a device you trust.
        </p>
        <div class="device-actions">
          <button
            type="button"
            class="device-approve"
            onclick={() => void decide('approved')}
            disabled={submitting !== null}
          >
            {submitting === 'approved' ? 'Approving…' : 'Approve device'}
          </button>
          <button
            type="button"
            class="device-deny"
            onclick={() => void decide('denied')}
            disabled={submitting !== null}
          >
            {submitting === 'denied' ? 'Denying…' : 'Deny'}
          </button>
        </div>
      {/if}
    </div>
  {/if}
</section>

<style>
  .device-page {
    display: flex;
    justify-content: center;
    padding: var(--space-12) var(--space-6);
  }

  .device-card {
    width: 100%;
    max-width: 520px;
    padding: var(--space-8);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }

  .eyebrow {
    margin: 0 0 var(--space-3);
    color: var(--color-signal-1);
    font: 600 var(--type-overline) var(--font-ui);
    letter-spacing: 0.08em;
    text-transform: uppercase;
  }

  h1 {
    margin: 0 0 var(--space-4);
    font: 650 var(--type-heading) var(--font-ui);
    letter-spacing: -0.035em;
  }

  .device-copy {
    margin: 0 0 var(--space-6);
    color: var(--color-ink-2);
    font: var(--type-body-lg) var(--font-ui);
  }

  .device-client {
    padding: 0 var(--space-1);
    border-radius: var(--radius-control);
    color: var(--color-ink-1);
    background: var(--color-surface-3);
    font: var(--type-code) var(--font-mono);
  }

  .device-code-block {
    margin-bottom: var(--space-6);
    padding: var(--space-4);
    border: 1px solid var(--color-signal-subtle);
    border-radius: var(--radius-panel);
    background: var(--color-surface-2);
    text-align: center;
  }

  .device-label {
    display: block;
    margin-bottom: var(--space-2);
    color: var(--color-ink-3);
    font: 600 var(--type-overline) var(--font-ui);
    letter-spacing: 0.08em;
    text-transform: uppercase;
  }

  .device-code {
    color: var(--color-signal-2);
    font: 600 28px / 1.2 var(--font-mono);
    letter-spacing: 0.12em;
  }

  .device-scopes {
    margin-bottom: var(--space-6);
  }

  .device-scopes h2 {
    margin: 0 0 var(--space-2);
    color: var(--color-ink-2);
    font: 600 var(--type-body) var(--font-ui);
  }

  .device-scopes ul {
    margin: 0;
    padding-left: var(--space-5);
    color: var(--color-ink-1);
    font: var(--type-body) var(--font-ui);
  }

  .device-scopes li + li {
    margin-top: var(--space-1);
  }

  .device-warning {
    margin: 0 0 var(--space-4);
    color: var(--color-status-attention);
    font: var(--type-meta) var(--font-ui);
  }

  .device-actions {
    display: flex;
    gap: var(--space-3);
    flex-wrap: wrap;
  }

  .device-approve,
  .device-deny {
    min-height: 40px;
    padding: var(--space-2) var(--space-5);
    border: 1px solid var(--color-line-2);
    border-radius: var(--radius-control);
    font: 600 var(--type-body) var(--font-ui);
    cursor: pointer;
  }

  .device-approve {
    color: var(--color-canvas);
    background: var(--color-signal-1);
    border-color: var(--color-signal-1);
  }

  .device-approve:hover:not(:disabled) {
    background: var(--color-signal-2);
    border-color: var(--color-signal-2);
  }

  .device-deny {
    color: var(--color-ink-1);
    background: transparent;
  }

  .device-deny:hover:not(:disabled) {
    background: var(--color-surface-3);
  }

  .device-approve:disabled,
  .device-deny:disabled {
    opacity: 0.6;
    cursor: wait;
  }

  .device-error {
    margin-bottom: var(--space-4);
    padding: var(--space-3);
    border: 1px solid var(--color-status-error);
    border-radius: var(--radius-control);
    color: var(--color-status-error);
    font: var(--type-meta) var(--font-ui);
  }

  .device-settled {
    margin-top: var(--space-4);
    padding: var(--space-4);
    border: 1px solid var(--color-signal-subtle);
    border-radius: var(--radius-control);
    background: var(--color-surface-2);
  }

  .device-settled strong {
    display: block;
    margin-bottom: var(--space-1);
    color: var(--color-signal-1);
    font: 600 var(--type-subheading) var(--font-ui);
  }

  .device-settled p {
    margin: 0;
    color: var(--color-ink-2);
    font: var(--type-body) var(--font-ui);
  }

  .device-muted {
    margin: 0;
    color: var(--color-ink-2);
    font: var(--type-body) var(--font-ui);
  }

  .device-link {
    color: var(--color-signal-1);
    font: 600 var(--type-body) var(--font-ui);
    text-decoration: underline;
    text-underline-offset: var(--space-1);
  }

  .device-link:hover {
    color: var(--color-signal-2);
  }

  @media (max-width: 640px) {
    .device-page {
      padding: var(--space-6) var(--space-4);
    }

    .device-card {
      padding: var(--space-6);
    }

    .device-actions {
      flex-direction: column;
    }
  }
</style>
