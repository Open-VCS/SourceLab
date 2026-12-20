<script lang="ts">
  import { tick } from 'svelte';
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { fetchRepositorySearch, type RepositorySearchResponse } from '$lib/api/search';
  import {
    createPersonalToken, listPersonalTokens, revokePersonalToken,
    type PersonalScope, type PersonalToken,
  } from '$lib/api/personal-api-tokens';

  const options: { scope: PersonalScope; label: string }[] = [
    { scope: 'repository:read', label: 'Read repository information' },
    { scope: 'issues:read', label: 'Read issues' },
    { scope: 'pull_requests:read', label: 'List pull requests' },
  ];
  let open = $state(false);
  let loaded = $state(false);
  let busy = $state(false);
  let searching = $state(false);
  let searched = $state(false);
  let error = $state('');
  let message = $state('');
  let query = $state('');
  let repositories = $state<RepositorySearchResponse>([]);
  let repository = $state('');
  let tokens = $state<PersonalToken[]>([]);
  let scopes = $state<PersonalScope[]>([]);
  let name = $state('');
  let days = $state<number | undefined>(30);
  let issued = $state<{ id: string; secret: string } | null>(null);
  let confirming = $state('');
  let secretInput = $state<HTMLInputElement>();
  let confirmation = $state<HTMLButtonElement>();
  const readOnly = $derived(instanceInfo.readOnly);
  const selected = $derived(repositories.find((repo) => repo.id === repository));

  $effect(() => {
    if (!open) {
      issued = null;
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
      const result = await listPersonalTokens(signal);
      if (signal?.aborted) return;
      tokens = result;
      loaded = true;
    } catch (cause) {
      if (!signal?.aborted) error = cause instanceof Error ? cause.message : 'Unable to load personal API tokens.';
    } finally {
      if (!signal?.aborted) busy = false;
    }
  }

  async function search(event: SubmitEvent) {
    event.preventDefault();
    if (searching || !query.trim()) return;
    searching = true;
    searched = false;
    error = '';
    repository = '';
    scopes = [];
    try {
      repositories = await fetchRepositorySearch({ q: query, limit: 20 });
      searched = true;
    } catch (cause) {
      repositories = [];
      error = cause instanceof Error ? cause.message : 'Unable to find repositories.';
    } finally {
      searching = false;
    }
  }

  async function create(event: SubmitEvent) {
    event.preventDefault();
    if (readOnly || busy || issued || !name.trim() || !selected || !days || !scopes.length) return;
    busy = true;
    error = '';
    message = '';
    try {
      const { token, ...item } = await createPersonalToken({
        name: name.trim(), repository_id: selected.id, scopes, expires_in_days: days,
      });
      tokens = [item, ...tokens].slice(0, 128);
      name = '';
      if (open) {
        issued = { id: item.id, secret: token };
        await tick();
        secretInput?.focus();
        secretInput?.select();
      }
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Unable to create a personal API token.';
    } finally {
      busy = false;
    }
  }

  async function askToRevoke(id: string) {
    confirming = id;
    await tick();
    confirmation?.focus();
  }

  async function revoke(id: string) {
    if (readOnly || busy) return;
    busy = true;
    error = '';
    message = '';
    try {
      await revokePersonalToken(id);
      tokens = tokens.map((token) => token.id === id ? { ...token, revoked_at: Date.now() / 1000 } : token);
      if (issued?.id === id) issued = null;
      confirming = '';
      message = 'Personal API token revoked.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Unable to revoke the token.';
    } finally {
      busy = false;
    }
  }

  async function copy() {
    if (!issued) return;
    try {
      await navigator.clipboard.writeText(issued.secret);
      message = 'Personal API token copied.';
    } catch {
      secretInput?.focus();
      secretInput?.select();
      error = 'Copy the selected token manually.';
    }
  }
  const status = (token: PersonalToken) => token.revoked_at ? 'Revoked' :
    token.expires_at * 1000 <= Date.now() ? 'Expired' : 'Active';
</script>

<SettingsPanel heading="personal-api-token-heading" title="Personal API tokens" eyebrow="Web API"
  description="Give automation read-only access to one repository. These tokens cannot sign in, use Lore, or change anything.">
  <details bind:open>
    <summary>Manage personal API tokens</summary>
    <div class="body">
      {#if error}<p role="alert">{error}</p>{/if}
      {#if message}<p role="status">{message}</p>{/if}
      {#if !loaded}
        {#if busy}
          <p role="status">Loading personal API tokens…</p>
        {:else}
          <button type="button" onclick={() => load()}>Retry token list</button>
        {/if}
      {:else}
        {#if readOnly}
          <p>Token changes are unavailable while this instance is read-only.</p>
        {:else}
          <form class="field-stack" onsubmit={search}>
            <label>Find a repository
              <input required maxlength="100" bind:value={query} placeholder="Repository name" />
            </label>
            <button type="submit" disabled={searching || busy}>Find repository</button>
            {#if searched && repositories.length === 0}<p>No readable repositories found.</p>{/if}
          </form>
          <form class="field-stack" onsubmit={create}>
            <label>Repository
              <select required bind:value={repository} disabled={searching || !repositories.length}
                onchange={() => { scopes = []; }}>
                <option value="">Choose one repository</option>
                {#each repositories as repo (repo.id)}
                  <option value={repo.id}>{repo.owner}/{repo.slug}</option>
                {/each}
              </select>
            </label>
            <label>Token name <input required maxlength="100" bind:value={name} /></label>
            <label>Expiry in days <input required type="number" min="1" max="90" bind:value={days} /></label>
            <fieldset disabled={!selected || busy}>
              <legend>Read permissions</legend>
              {#each options as { scope, label } (scope)}
                {@const unavailable = scope === 'issues:read' && !selected?.issues_enabled ||
                  scope === 'pull_requests:read' && !selected?.pulls_enabled}
                <label class="checkbox">
                  <input type="checkbox" value={scope} bind:group={scopes} disabled={unavailable} />
                  {label}{unavailable && selected ? ' (disabled in this repository)' : ''}
                </label>
              {/each}
            </fieldset>
            <button type="submit" disabled={busy || searching || !!issued || !selected || !scopes.length}>Create personal API token</button>
          </form>
        {/if}
        {#if issued}
          <section class="field-stack secret" aria-label="New personal API token">
            <p>Save this token now. SourceLab won’t show it again.</p>
            <label>New token <input readonly bind:this={secretInput} value={issued.secret} spellcheck={false} autocomplete="off" /></label>
            <div class="actions">
              <button type="button" onclick={copy}>Copy token</button>
              <button type="button" onclick={() => { issued = null; }}>Hide token</button>
            </div>
          </section>
        {/if}
        {#if tokens.length}
          <ul aria-label="Personal API tokens">
            {#each tokens as token (token.id)}
              <li>
                <strong>{token.name}</strong>
                <p>{status(token)} · Expires {new Date(token.expires_at * 1000).toLocaleDateString()}</p>
                <p>Repository <code>{token.repository_id}</code></p>
                <p>{token.scopes.map((scope) => options.find((item) => item.scope === scope)?.label ?? scope).join(', ')}</p>
                {#if status(token) === 'Active' && !readOnly}
                  {#if confirming === token.id}
                    <p>This permanently disables the token. Any automation using it will lose access.</p>
                    <div class="actions">
                      <button type="button" bind:this={confirmation} disabled={busy} onclick={() => { confirming = ''; }}>Cancel</button>
                      <button type="button" disabled={busy} onclick={() => revoke(token.id)}>Confirm revoke token</button>
                    </div>
                  {:else}
                    <button type="button" disabled={busy} onclick={() => askToRevoke(token.id)}>Revoke {token.name}</button>
                  {/if}
                {/if}
              </li>
            {/each}
          </ul>
        {:else}
          <p>No personal API tokens yet.</p>
        {/if}
      {/if}
    </div>
  </details>
</SettingsPanel>

<style>
  summary { cursor: pointer; }
  .body, .field-stack, ul, li { display: grid; gap: var(--space-3); min-width: 0; }
  .body { margin-top: var(--space-4); }
  .field-stack > button { justify-self: start; }
  label:not(.checkbox) { display: grid; gap: var(--space-1); }
  .checkbox { display: flex; gap: var(--space-2); align-items: center; }
  fieldset, li, .secret { border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); padding: var(--space-3); min-width: 0; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  ul { padding: 0; margin: 0; list-style: none; }
  input, select { min-width: 0; max-width: 100%; }
</style>
