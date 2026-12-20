<script lang="ts">
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
  import {
    issueRegistryCredential, listRegistryCredentials, revokeRegistryCredential,
    type RegistryCredential, type RegistryCredentialList, type RegistryIssuedCredential,
  } from '$lib/api/repository-registry-credentials';

  let { repoId }: { repoId: string } = $props();
  let results = $state<RegistryCredentialList>();
  let issued = $state<RegistryIssuedCredential>();
  let name = $state('');
  let days = $state<number | undefined>(7);
  let push = $state(false);
  let busy = $state(true);
  let error = $state('');
  let notice = $state('');
  let confirmation = $state('');
  let offset = $state(0);
  const originHost = $derived(results ? new URL(results.origin).host : '');
  const expiry = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
  const active = (item: RegistryCredential) => !item.revoked_at && Date.parse(item.expires_at) > Date.now();

  $effect(() => {
    const controller = new AbortController();
    void load(repoId, 0, controller.signal);
    return () => controller.abort();
  });

  async function load(id: string, page: number, signal?: AbortSignal) {
    busy = true;
    error = '';
    try {
      const data = await listRegistryCredentials(id, page, signal);
      if (signal?.aborted || id !== repoId) return;
      results = data;
      offset = page;
    } catch (cause) {
      if (!signal?.aborted && id === repoId) error = cause instanceof Error ? cause.message : 'Could not load registry credentials.';
    } finally {
      if (!signal?.aborted && id === repoId) busy = false;
    }
  }

  async function issue(event: SubmitEvent) {
    event.preventDefault();
    if (busy || issued || !results || !name.trim() || days === undefined || !Number.isInteger(days) || days < 1 || days > results.max_expiry_days) return;
    const id = repoId;
    busy = true;
    error = '';
    notice = '';
    try {
      const credential = await issueRegistryCredential(id, name.trim(), days, push);
      if (id !== repoId) return;
      issued = credential;
      name = '';
      push = false;
      await load(id, 0);
    } catch (cause) {
      if (id === repoId) error = cause instanceof Error ? cause.message : 'Could not issue the registry credential.';
    } finally {
      if (id === repoId) busy = false;
    }
  }

  async function revoke(credential: RegistryCredential) {
    if (busy) return;
    const id = repoId;
    busy = true;
    error = '';
    notice = '';
    try {
      await revokeRegistryCredential(id, credential.id);
      if (id !== repoId) return;
      if (issued?.id === credential.id) issued = undefined;
      confirmation = '';
      notice = 'Registry credential revoked.';
      await load(id, offset);
    } catch (cause) {
      if (id === repoId) error = cause instanceof Error ? cause.message : 'Could not revoke the registry credential.';
    } finally {
      if (id === repoId) busy = false;
    }
  }
</script>

<SettingsPanel heading="repository-registry-credentials" title="Container registry credentials"
  description="Create repository-scoped credentials for OCI clients. These credentials cannot sign in to SourceLab or Lore.">
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if !results}
    {#if busy}<p role="status">Loading registry credentials…</p>
    {:else}<button type="button" onclick={() => load(repoId, 0)}>Try again</button>{/if}
  {:else}
    <p>Image path: <code>{originHost}/{results.namespace}&lt;image&gt;</code></p>
    {#if !results.can_push}<p>Archived repositories allow pulls only.</p>{/if}
    <form onsubmit={issue}>
      <label>Registry credential name <input required maxlength="100" bind:value={name} /></label>
      <label>Expiry in days <input required type="number" min="1" max={results.max_expiry_days} bind:value={days} /></label>
      {#if results.can_push}
        <label>Registry access
          <select bind:value={push}><option value={false}>Pull only</option><option value={true}>Pull and push</option></select>
        </label>
      {/if}
      <button type="submit" disabled={busy || !!issued}>Create registry credential</button>
    </form>
    {#if issued}
      <section class="credential" aria-label="New registry credential">
        <p>Save this secret now. It won’t be shown again.</p>
        <p>Run <code>docker login {originHost} --username {issued.id}</code> and enter the secret when prompted.</p>
        <label>Registry secret <input readonly value={issued.secret} autocomplete="off" spellcheck={false} /></label>
        <button type="button" onclick={() => { issued = undefined; }}>Hide registry secret</button>
      </section>
    {/if}
    {#if results.items.length}
      <ul aria-label="Registry credentials">
        {#each results.items as credential (credential.id)}
          <li>
            <strong>{credential.name}</strong> · {credential.revoked_at ? 'Revoked' : active(credential) ? 'Active' : 'Expired'}
            · {credential.may_push ? 'Pull and push' : 'Pull only'} · Expires {expiry.format(new Date(credential.expires_at))}
            {#if active(credential)}
              <div class="actions">
                {#if confirmation === credential.id}
                  <button type="button" disabled={busy} onclick={() => revoke(credential)}>Confirm revoke</button>
                  <button type="button" disabled={busy} onclick={() => { confirmation = ''; }}>Cancel</button>
                {:else}
                  <button type="button" disabled={busy} onclick={() => { confirmation = credential.id; }}>Revoke registry credential</button>
                {/if}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {:else}
      <p>No registry credentials have been created.</p>
    {/if}
    {#if offset > 0 || results.next_offset !== null}
      <nav class="actions" aria-label="Registry credential pages">
        <button type="button" disabled={busy || offset === 0} onclick={() => load(repoId, Math.max(0, offset - 50))}>Previous page</button>
        <button type="button" disabled={busy || results.next_offset === null} onclick={() => { if (results?.next_offset != null) void load(repoId, results.next_offset); }}>Next page</button>
      </nav>
    {/if}
  {/if}
</SettingsPanel>

<style>
  form, label, .credential { display: grid; min-width: 0; gap: var(--space-2); }
  button { justify-self: start; }
  ul { display: grid; gap: var(--space-3); margin: 0; padding-inline-start: var(--space-5); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
