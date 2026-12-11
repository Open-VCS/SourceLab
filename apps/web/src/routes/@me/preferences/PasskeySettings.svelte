<script lang="ts">
  import { onMount } from 'svelte';
  import { fetchAccountCredentialStatus } from '$lib/api/auth';
  import { enrollPasskey, listPasskeys, passkeyBrowserAvailable, readPasskeyStatus, removePasskey, type Passkey } from '$lib/api/passkeys';

  let available = $state(false);
  let ready = $state(false);
  let localPassword = $state(false);
  let requiresFactor = $state(false);
  let browserAvailable = $state(false);
  let keys = $state<Passkey[]>([]);
  let name = $state('');
  let password = $state('');
  let code = $state('');
  let remove = $state<Passkey>();
  let pending = $state(false);
  let error = $state('');
  let result = $state('');

  onMount(() => {
    void Promise.all([readPasskeyStatus(), listPasskeys(), fetchAccountCredentialStatus()]).then(([status, records, account]) => {
      available = status.enabled;
      browserAvailable = passkeyBrowserAvailable(status.origin);
      keys = records;
      localPassword = account.has_local_password;
      requiresFactor = account.requires_factor;
      ready = true;
    }).catch(() => { /* Passkey controls are unavailable on older servers. */ });
  });

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (pending || !password) return;
    pending = true;
    result = '';
    error = '';
    const data = { current_password: password, code };
    const target = remove;
    password = '';
    code = '';
    try {
      if (target) {
        await removePasskey(target.id, data);
        keys = keys.filter((key) => key.id !== target.id);
        remove = undefined;
        result = 'Passkey removed.';
      } else {
        keys = [await enrollPasskey({ ...data, name }), ...keys];
        name = '';
        result = 'Passkey added.';
      }
    } catch (cause: unknown) {
      if (!(cause instanceof DOMException && cause.name === 'NotAllowedError')) {
        error = cause instanceof Error ? cause.message : 'Could not save the passkey.';
      }
    } finally {
      pending = false;
    }
  }
</script>

{#if ready && (available || keys.length > 0)}
  <section class="passkeys" aria-labelledby="passkeys-title">
    <h2 id="passkeys-title">Passkeys</h2>
    <p>Sign in with a device PIN, biometrics or a compatible security key. Keep your password and recovery codes available.</p>
    {#if keys.length}
      <ul>
        {#each keys as key (key.id)}
          <li>
            <strong>{key.name}</strong>
            <span>{key.rp_id} · Added {new Date(key.enrolled_at * 1000).toLocaleDateString()}</span>
            {#if localPassword}
              <button type="button" disabled={pending} onclick={() => { remove = key; password = ''; code = ''; result = ''; }}>Remove {key.name}</button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if !localPassword}
      <p>Passkeys on SourceLab require a local password. Your provider manages your external sign-in.</p>
    {:else if !available}
      <p>Passkey sign-in is disabled on this instance. You can still remove saved passkeys.</p>
    {:else if !browserAvailable}
      <p>Open the configured SourceLab HTTPS address in a browser that supports passkeys.</p>
    {/if}
    {#if error}<p role="alert">{error}</p>{/if}
    {#if result}<p role="status">{result}</p>{/if}

    {#if localPassword && ((available && browserAvailable) || remove)}
      <form onsubmit={submit}>
        {#if remove}
          <p>Remove <strong>{remove.name}</strong>? It will no longer sign in to this account.</p>
        {:else}
          <label for="new-passkey-name">Passkey name</label>
          <input id="new-passkey-name" bind:value={name} disabled={pending} maxlength="64" required />
        {/if}
        <label for="passkey-current-password">Current password</label>
        <input id="passkey-current-password" type="password" autocomplete="current-password" bind:value={password} disabled={pending} required />
        {#if requiresFactor}
          <label for="passkey-current-factor">Authenticator or recovery code</label>
          <input id="passkey-current-factor" type="text" autocomplete="one-time-code" maxlength="35" bind:value={code} disabled={pending} required />
        {/if}
        <div class="actions">
          <button type="submit" disabled={pending}>{pending ? 'Working…' : remove ? 'Confirm removal' : 'Add passkey'}</button>
          {#if remove}<button type="button" disabled={pending} onclick={() => { remove = undefined; password = ''; code = ''; }}>Cancel</button>{/if}
        </div>
      </form>
    {/if}
  </section>
{/if}

<style>
  .passkeys { display: grid; gap: var(--space-3); padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); min-width: 0; overflow-wrap: anywhere; }
  h2, p, ul { margin: 0; }
  ul, li, form { display: grid; gap: var(--space-2); }
  ul { padding: 0; list-style: none; }
  li { padding: var(--space-2) 0; border-block-end: 1px solid var(--color-line-1); }
  button { justify-self: start; padding: var(--space-2) var(--space-3); }
  input { max-width: 28rem; min-width: 0; padding: var(--space-2); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
