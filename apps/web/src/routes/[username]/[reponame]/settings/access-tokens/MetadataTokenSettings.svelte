<script lang="ts">
  import {
    createMetadataToken,
    listMetadataTokens,
    revokeMetadataToken,
    type MetadataToken,
  } from '$lib/api/repository-metadata-tokens';

  let { repoId }: { repoId: string } = $props();
  let open = $state(false);
  let ready = $state(false);
  let busy = $state(false);
  let canCreate = $state(false);
  let tokens = $state<MetadataToken[]>([]);
  let name = $state('');
  let days = $state<number | undefined>(30);
  let secret = $state('');
  let confirming = $state('');
  let error = $state('');
  let message = $state('');

  $effect(() => {
    if (!open) {
      secret = '';
      confirming = '';
      return;
    }
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  });

  async function load(signal?: AbortSignal) {
    busy = true;
    error = '';
    try {
      const info = await listMetadataTokens(repoId, signal);
      if (signal?.aborted) return;
      tokens = info.tokens;
      canCreate = info.can_create;
      ready = true;
    } catch (cause) {
      if (!signal?.aborted) error = cause instanceof Error ? cause.message : 'Could not load metadata tokens.';
    } finally {
      if (!signal?.aborted) busy = false;
    }
  }

  async function issue(event: SubmitEvent) {
    event.preventDefault();
    if (!canCreate || !name.trim() || !days || busy || secret) return;
    busy = true;
    error = '';
    message = '';
    try {
      const { token, ...info } = await createMetadataToken(repoId, name.trim(), days);
      tokens = [info, ...tokens].slice(0, 128);
      if (open) secret = token;
      name = '';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not create metadata token.';
    } finally {
      busy = false;
    }
  }

  async function revoke(id: string) {
    if (busy) return;
    error = '';
    message = '';
    busy = true;
    try {
      await revokeMetadataToken(repoId, id);
      tokens = tokens.map((token) => token.id === id ? { ...token, revoked_at: Date.now() / 1000 } : token);
      secret = '';
      confirming = '';
      message = 'Metadata token revoked.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not revoke metadata token.';
    } finally {
      busy = false;
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(secret);
      message = 'Metadata token copied.';
    } catch {
      error = 'Select and copy the metadata token manually.';
    }
  }

  const tokenStatus = (token: MetadataToken) =>
    token.revoked_at ? 'Revoked' : token.expires_at * 1000 <= Date.now() ? 'Expired' : 'Active';
  const expiry = (token: MetadataToken) => new Date(token.expires_at * 1000).toLocaleDateString();
</script>

<details bind:open class="panel">
  <summary>Repository metadata API tokens</summary>
  <div class="contents">
    <p>Read basic information about this repository over the web API. These credentials cannot read source files, use Lore, submit CI results, or change anything.</p>
    <p><code>GET /api/v1/repos/{repoId}/metadata</code> with <code>Authorization: Bearer &lt;token&gt;</code>, or run <code>sourcelabctl metadata &lt;https-origin&gt; {repoId}</code> and enter the token when prompted.</p>
    {#if error}<p role="alert">{error}</p>{/if}
    {#if message}<p role="status">{message}</p>{/if}
    {#if !ready}
      {#if busy}
        <p role="status">Loading metadata tokens…</p>
      {:else}
        <button type="button" onclick={() => load()}>Reload metadata tokens</button>
      {/if}
    {:else}
      {#if canCreate}
        <form onsubmit={issue}>
          <div class="fields">
            <label>Metadata token name <input required maxlength="100" bind:value={name} placeholder="Inventory collector" /></label>
            <label>Metadata token expiry in days <input required type="number" min="1" max="365" bind:value={days} /></label>
          </div>
          <button type="submit" disabled={busy || !!secret}>Create metadata token</button>
        </form>
      {:else}
        <p>Archived repositories cannot create or use metadata tokens.</p>
      {/if}
      {#if secret}
        <section class="secret" aria-label="New metadata token">
          <p>Save this token now. It won’t be shown again.</p>
          <label>New metadata token <input readonly value={secret} spellcheck={false} autocomplete="off" /></label>
          <div class="actions">
            <button type="button" onclick={copy}>Copy metadata token</button>
            <button type="button" onclick={() => { secret = ''; message = ''; }}>Hide metadata token</button>
          </div>
        </section>
      {/if}
      {#if tokens.length}
        <ul aria-label="Metadata tokens">
          {#each tokens as token (token.id)}
            <li>
              <strong>{token.name}</strong> · {tokenStatus(token)} · Expires {expiry(token)}
              {#if tokenStatus(token) === 'Active'}
                {#if confirming === token.id}
                  <div class="actions">
                    <button type="button" disabled={busy} onclick={() => revoke(token.id)}>Confirm revoke metadata token</button>
                    <button type="button" disabled={busy} onclick={() => { confirming = ''; }}>Cancel</button>
                  </div>
                {:else}
                  <button type="button" disabled={busy} onclick={() => { confirming = token.id; }}>Revoke metadata token</button>
                {/if}
              {/if}
            </li>
          {/each}
        </ul>
      {:else}
        <p>No metadata tokens yet.</p>
      {/if}
    {/if}
  </div>
</details>

<style>
  .panel { min-width: 0; padding: var(--space-5); color: var(--color-ink-1); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  summary { cursor: pointer; font-weight: 650; }
  .contents, form, label, .secret { display: grid; min-width: 0; gap: var(--space-3); }
  .contents { padding-top: var(--space-3); color: var(--color-ink-2); overflow-wrap: anywhere; }
  .fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: var(--space-3); }
  button, input { min-width: 0; min-height: 40px; padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
  button { justify-self: start; }
  p, ul { margin: 0; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  li + li { margin-top: var(--space-2); }
</style>
