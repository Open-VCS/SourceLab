<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { beginTOTP, confirmTOTP, disableTOTP, loadTOTP, type FactorSetup, type FactorStatus } from '$lib/api/auth';

  let status = $state<FactorStatus>();
  let setup = $state<FactorSetup>();
  let codes = $state<string[]>([]);
  let password = $state('');
  let code = $state('');
  let pending = $state(false);
  let turningOff = $state(false);
  let error = $state('');
  let notice = $state('');
  let recoveryTitle = $state<HTMLElement>();

  const refresh = async () => {
    try { status = await loadTOTP(); }
    catch { error = 'Could not load authenticator settings.'; }
  };
  onMount(() => { void refresh(); });
  const submit = async (event: SubmitEvent) => {
    event.preventDefault();
    if (!status || pending) return;
    const data = event.currentTarget instanceof HTMLFormElement ? new FormData(event.currentTarget) : null;
    const pwd = String(data?.get('password') ?? password);
    const proof = String(data?.get('code') ?? code).trim();
    password = ''; code = ''; pending = true; error = ''; notice = '';
    try {
      if (turningOff) {
        await disableTOTP(pwd, proof);
        turningOff = false;
        notice = 'Authenticator turned off. Other browser sessions were signed out.';
        await refresh();
      } else if (setup) {
        codes = await confirmTOTP(pwd, proof);
        setup = undefined;
        notice = 'Authenticator enabled. Other browser sessions were signed out.';
        await refresh();
        await tick();
        recoveryTitle?.focus();
      } else { setup = await beginTOTP(pwd); }
    } catch (cause: unknown) { error = cause instanceof Error ? cause.message : 'Could not update authenticator.'; }
    finally { pending = false; }
  };
  const copy = async () => {
    try { await navigator.clipboard.writeText(codes.join('\n')); notice = 'Recovery codes copied.'; }
    catch { notice = 'Select and save the codes manually.'; }
  };
</script>

<section class="factor-panel" aria-labelledby="factor-heading">
  <h2 id="factor-heading">Two-factor authentication</h2>
  <p>Add an authenticator app for browser sign-in. Existing native Lore tokens are managed separately.</p>
  {#if error}<p role="alert" class="error">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if codes.length}
    <h3 tabindex="-1" bind:this={recoveryTitle}>Save your recovery codes</h3>
    <p>Each works once. They are shown only now. Keep them somewhere safe, separate from your password.</p>
    <ul>{#each codes as item (item)}<li><code>{item}</code></li>{/each}</ul>
    <div class="buttons">
      <button type="button" onclick={copy}>Copy recovery codes</button>
      <button type="button" onclick={() => { codes = []; }}>I’ve saved the codes</button>
    </div>
  {:else if status?.enabled && !turningOff}
    <p>Authenticator enabled</p>
    <button type="button" onclick={() => { turningOff = true; }}>Turn off authenticator</button>
  {:else if status && (status.enrollment_available || turningOff)}
    {#if setup}
      <p>Use this key for a time-based authenticator entry. Setup expires after five minutes.</p>
      <p><code class="setup-key">{setup.secret}</code></p>
      <p><a href={setup.uri}>Open in authenticator app</a></p>
    {:else if turningOff}
      <p>Enter your password and a fresh authenticator code or unused recovery code to turn it off.</p>
    {/if}
    <form onsubmit={submit}>
      <label for="factor-password">Current password</label>
      <input id="factor-password" name="password" type="password" autocomplete="current-password" required disabled={pending} bind:value={password} />
      {#if setup || turningOff}
        <label for="factor-proof">{turningOff ? 'Authenticator or recovery code' : 'Six-digit authenticator code'}</label>
        <input id="factor-proof" name="code" autocomplete="one-time-code" inputmode={turningOff ? 'text' : 'numeric'}
          maxlength={turningOff ? 35 : 6} required disabled={pending} bind:value={code} />
      {/if}
      <div class="buttons">
        <button type="submit" disabled={pending}>{pending ? 'Working…' : turningOff ? 'Confirm turn off' : setup ? 'Confirm authenticator' : 'Set up authenticator'}</button>
        {#if setup || turningOff}
          <button type="button" disabled={pending} onclick={() => { setup = undefined; turningOff = false; password = ''; code = ''; }}>
            {setup ? 'Hide setup key' : 'Cancel'}
          </button>
        {/if}
      </div>
    </form>
  {:else if status}
    <p>New enrollment is not configured. Ask your instance administrator to configure the encryption key.</p>
  {:else if !error}<p role="status">Loading authenticator settings…</p>{/if}
</section>

<style>
  .factor-panel { padding: var(--space-6); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); min-width: 0; }
  h2, h3 { margin: 0 0 var(--space-2); }
  p { color: var(--color-ink-2); margin-bottom: var(--space-4); }
  .error { color: var(--color-status-error); }
  form { display: grid; gap: var(--space-2); max-width: 36rem; }
  input, button { padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); min-height: 40px; }
  input { width: 100%; min-width: 0; }
  button { cursor: pointer; }
  button:disabled { opacity: .65; cursor: wait; }
  .buttons { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  ul { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,20rem),1fr)); gap: var(--space-2); }
  code { overflow-wrap: anywhere; }
  .setup-key { user-select: all; }
</style>
