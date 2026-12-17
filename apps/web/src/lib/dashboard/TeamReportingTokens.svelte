<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
  import { fetchReportingTokens, findReportingRepositories, issueReportingToken, revokeReportingToken,
    type ReportingToken, type ReportingRepository, type ReportingScope } from '$lib/api/team-reporting-tokens';

  let { teamId }: { teamId: string } = $props();
  const fields = $props.id();
  const scopes: { id: ReportingScope; label: string }[] = [
    { id: 'team:repositories:read', label: 'List selected repositories' },
    { id: 'team:issues:read', label: 'Read selected repositories’ issues' },
  ];
  let tokens = $state<ReportingToken[]>();
  let listError = $state('');
  let searchError = $state('');
  let mutationError = $state('');
  let status = $state('');
  let denied = $state(false);
  let busy = $state(false);
  let searching = $state(false);
  let hasSearched = $state(false);
  let listing = $state(true);
  let name = $state('');
  let days = $state<number | undefined>(30);
  let scopeChoices = $state<ReportingScope[]>([]);
  let selection = $state<ReportingRepository[]>([]);
  let results = $state<ReportingRepository[]>([]);
  let query = $state('');
  let searched = $state('');
  let cursors = $state(['']);
  let next = $state('');
  let replacing = $state<ReportingToken>();
  let secret = $state('');
  let secretInput = $state<HTMLInputElement>();
  let tokenName = $state<HTMLInputElement>();
  let confirmDialog: HTMLDialogElement;
  let confirmCancel = $state<HTMLButtonElement>();
  let revokeTarget = $state<{ token: ReportingToken; repository?: ReportingRepository }>();
  let listController: AbortController | undefined;
  let searchController: AbortController | undefined;
  let mounted = true;
  const readOnly = $derived(instanceInfo.readOnly);
  const active = (record: ReportingToken) => !record.revoked_at && record.expires_at > Date.now() / 1000;

  onMount(() => {
    void load();
    return () => { mounted = false; listController?.abort(); searchController?.abort(); };
  });

  function accessError(reason: unknown): boolean {
    if (isRequestAccessDenied(reason) || reason instanceof RequestStatusError && reason.status === 404) {
      denied = true;
      tokens = undefined;
      results = [];
      selection = [];
      secret = '';
      return true;
    }
    return false;
  }

  async function load(): Promise<void> {
    listController?.abort();
    const c = new AbortController();
    listController = c;
    listing = true;
    listError = '';
    try {
      const records = await fetchReportingTokens(teamId, c.signal);
      if (!c.signal.aborted) { tokens = records; denied = false; }
    } catch (reason) {
      if (!c.signal.aborted && !accessError(reason)) listError = 'Could not load Team reporting tokens.';
    } finally {
      if (!c.signal.aborted) listing = false;
    }
  }

  async function search(): Promise<void> {
    searchController?.abort();
    const c = new AbortController();
    searchController = c;
    searching = true;
    hasSearched = true;
    searchError = '';
    results = [];
    next = '';
    try {
      const page = await findReportingRepositories(teamId, searched, cursors.at(-1) ?? '', c.signal);
      if (!c.signal.aborted) { results = page.items; next = page.next_after; }
    } catch (reason) {
      if (!c.signal.aborted && !isRequestAccessDenied(reason)) searchError = reason instanceof Error ? reason.message : 'Could not load repositories.';
      else if (!c.signal.aborted) accessError(reason);
    } finally {
      if (!c.signal.aborted) searching = false;
    }
  }

  function firstPage(): void {
    searched = query.trim();
    cursors = [''];
    void search();
  }

  function toggle(repo: ReportingRepository): void {
    if (selection.some(item => item.id === repo.id)) selection = selection.filter(item => item.id !== repo.id);
    else if (selection.length < 20) selection = [...selection, repo];
  }

  async function rotate(token: ReportingToken): Promise<void> {
    replacing = token;
    name = token.name;
    selection = [...token.repositories];
    scopeChoices = [...token.scopes];
    mutationError = '';
    await tick();
    tokenName?.focus();
  }

  async function issue(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || readOnly || denied || !days || selection.length === 0 || scopeChoices.length === 0) return;
    busy = true;
    mutationError = '';
    status = '';
    try {
      const { token } = await issueReportingToken(teamId, { name: name.trim(), scopes: scopeChoices,
        repository_ids: selection.map(item => item.id), expires_in_days: days, replace_token_id: replacing?.id });
      if (!mounted) return;
      secret = token;
      status = replacing ? 'Replacement issued. The previous token is revoked.' : 'Team reporting token issued.';
      name = '';
      replacing = undefined;
      selection = [];
      scopeChoices = [];
      void load();
    } catch (reason) {
      if (mounted) {
        if (isRequestAccessDenied(reason)) accessError(reason);
        else mutationError = reason instanceof Error ? reason.message : 'Could not issue the reporting token.';
      }
    } finally {
      if (mounted) busy = false;
    }
  }

  async function copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(secret);
      status = 'Token copied.';
    } catch {
      secretInput?.focus();
      secretInput?.select();
      status = 'Copy the selected token before closing this panel.';
    }
  }

  async function confirm(token: ReportingToken, repository?: ReportingRepository): Promise<void> {
    if (busy || readOnly) return;
    revokeTarget = { token, repository };
    mutationError = '';
    await tick();
    confirmDialog.showModal();
    confirmCancel?.focus();
  }

  async function revoke(): Promise<void> {
    if (!revokeTarget || busy || readOnly) return;
    const { token, repository } = revokeTarget;
    busy = true;
    mutationError = '';
    try {
      await revokeReportingToken(teamId, token.id, repository?.id);
      if (!mounted) return;
      secret = '';
      status = repository ? 'Repository access revoked.' : 'Team reporting token revoked.';
      confirmDialog.close();
      await load();
    } catch (reason) {
      if (mounted) {
        if (isRequestAccessDenied(reason)) { accessError(reason); confirmDialog.close(); }
        else mutationError = reason instanceof Error ? reason.message : 'Could not revoke the reporting token.';
      }
    } finally {
      if (mounted) busy = false;
    }
  }
</script>

<section aria-labelledby={`${fields}-heading`}>
  <h2 id={`${fields}-heading`}>Team reporting tokens</h2>
  <p>Read-only API credentials for the existing repositories and scopes you choose. They do not sign in, clone repositories, write issues, or include future repositories.</p>
  {#if denied}
    <p role="alert">Current Team owner access is required. No token data is displayed.</p>
    <button type="button" onclick={() => void load()}>Retry access</button>
  {:else}
    {#if readOnly}<p role="status">This instance is read-only. Tokens cannot be issued, rotated or revoked here.</p>{/if}
    {#if status}<p role="status">{status}</p>{/if}
    {#if secret}
      <div class="box">
        <label>New token (shown once)
          <input bind:this={secretInput} type="text" readonly value={secret} autocomplete="off" spellcheck="false" />
        </label>
        <div class="actions">
          <button type="button" onclick={() => void copy()}>Copy token</button>
          <button type="button" onclick={() => { secret = ''; }}>Done</button>
        </div>
      </div>
    {/if}
    {#if listing && !tokens}
      <p role="status">Loading reporting tokens…</p>
    {:else if listError}
      <p role="alert">{listError}</p>
      <button type="button" onclick={() => void load()}>Retry loading tokens</button>
    {:else if !tokens?.length}
      <p>No Team reporting tokens.</p>
    {:else}
      <ul class="token-list">
        {#each tokens as token (token.id)}
          <li class="box">
            <strong>{token.name}</strong>
            <p>{token.revoked_at ? 'Revoked' : active(token) ? 'Active' : 'Expired'} · expires {new Date(token.expires_at * 1000).toISOString().slice(0, 10)} UTC</p>
            <p>{token.scopes.map(scope => scopes.find(item => item.id === scope)?.label ?? scope).join(', ')}</p>
            <ul>
              {#each token.repositories as repo (repo.id)}
                <li class="repo-entry">
                  <span>{repo.project}/{repo.slug}</span>
                  {#if active(token)}
                    <button type="button" disabled={busy || readOnly} onclick={() => void confirm(token, repo)}>Remove {repo.slug} access</button>
                  {/if}
                </li>
              {:else}
                <li>No current repository selections.</li>
              {/each}
            </ul>
            {#if active(token)}
              <div class="actions">
                <button type="button" disabled={busy || readOnly || !!secret} onclick={() => void rotate(token)}>Rotate {token.name}</button>
                <button type="button" disabled={busy || readOnly} onclick={() => void confirm(token)}>Revoke {token.name}</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if !readOnly && !listing && !listError && !secret}
      <form class="box" onsubmit={(event) => void issue(event)}>
        <h3>{replacing ? `Rotate ${replacing.name}` : 'Issue a reporting token'}</h3>
        {#if replacing}<p>Confirm repositories and scopes again. This revokes the current token only after the replacement is issued.</p>{/if}
        <label>Token name<input bind:this={tokenName} bind:value={name} required maxlength="100" /></label>
        <label>Expires in days<input type="number" bind:value={days} required min="1" max="90" /></label>
        <fieldset>
          <legend>Read scopes</legend>
          {#each scopes as item (item.id)}
            <label class="check"><input type="checkbox" bind:group={scopeChoices} value={item.id} />{item.label}</label>
          {/each}
        </fieldset>
        <fieldset>
          <legend>Repositories ({selection.length}/20 selected)</legend>
          <label>Find repositories<input type="search" bind:value={query} maxlength="100" onkeydown={(event) => { if (event.key === 'Enter') { event.preventDefault(); firstPage(); } }} /></label>
          <div class="actions"><button type="button" onclick={firstPage}>Find repositories</button></div>
          {#if searching}
            <p role="status">Searching repositories…</p>
          {:else if searchError}
            <p role="alert">{searchError}</p>
            <button type="button" onclick={() => void search()}>Retry search</button>
          {:else}
            {#each results as repo (repo.id)}
              <label class="check">
                <input type="checkbox" checked={selection.some(item => item.id === repo.id)}
                  disabled={selection.length >= 20 && !selection.some(item => item.id === repo.id)} onchange={() => toggle(repo)} />
                {repo.project}/{repo.slug} ({repo.visibility})
              </label>
            {/each}
            {#if cursors.length > 1 || next}
              <nav class="actions" aria-label="Repository search pages">
                <button type="button" disabled={cursors.length <= 1} onclick={() => { cursors = cursors.slice(0, -1); void search(); }}>Previous</button>
                <span>Page {cursors.length}</span>
                <button type="button" disabled={!next} onclick={() => { cursors = [...cursors, next]; void search(); }}>Next</button>
              </nav>
            {:else if hasSearched && results.length === 0}
              <p role="status">No eligible repositories match.</p>
            {/if}
          {/if}
          {#if selection.length}
            <ul>
              {#each selection as repo (repo.id)}
                <li class="repo-entry"><span>{repo.project}/{repo.slug}</span><button type="button" onclick={() => toggle(repo)}>Unselect {repo.slug}</button></li>
              {/each}
            </ul>
          {/if}
        </fieldset>
        {#if mutationError && !revokeTarget}<p role="alert">{mutationError}</p>{/if}
        <div class="actions">
          {#if replacing}<button type="button" onclick={() => { replacing = undefined; }}>Cancel rotation</button>{/if}
          <button type="submit" class="primary" disabled={busy || !name.trim() || !scopeChoices.length || !selection.length}>
            {replacing ? 'Issue replacement' : 'Issue token'}
          </button>
        </div>
      </form>
    {/if}
  {/if}
</section>

<dialog bind:this={confirmDialog} use:dismissOnBackdrop aria-label="Revoke reporting access"
  oncancel={(event) => { if (busy) event.preventDefault(); }} onclose={() => { revokeTarget = undefined; }}>
  {#if revokeTarget}
    <h3>{revokeTarget.repository ? 'Remove repository access?' : 'Revoke the reporting token?'}</h3>
    <p>{revokeTarget.repository ? `${revokeTarget.repository.slug} will no longer accept this token.` : 'This token will stop working immediately. You cannot reactivate it.'}</p>
    {#if mutationError}<p role="alert">{mutationError}</p>{/if}
    <div class="actions">
      <button type="button" bind:this={confirmCancel} disabled={busy} onclick={() => confirmDialog.close()}>Cancel</button>
      <button type="button" disabled={busy} onclick={() => void revoke()}>Confirm revoke</button>
    </div>
  {/if}
</dialog>

<style>
  section, form, .box, label, fieldset, .token-list { display: grid; min-width: 0; gap: var(--space-2); }
  section, .token-list { gap: var(--space-3); }
  h2, h3, p, ul { margin: 0; overflow-wrap: anywhere; }
  h2, h3 { font: 650 var(--type-subheading) var(--font-ui); }
  .box, dialog {
    padding: var(--space-4); color: var(--color-ink-1); background: var(--color-surface-2);
    border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel);
  }
  dialog { box-sizing: border-box; width: min(30rem, calc(100% - 2rem)); max-height: calc(100dvh - 2rem); }
  dialog::backdrop { background: rgb(0 0 0 / 55%); }
  dialog p { margin-block: var(--space-3); }
  fieldset { margin: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); }
  label { width: 100%; }
  .check { display: flex; align-items: flex-start; overflow-wrap: anywhere; }
  .check input { flex: none; accent-color: var(--color-signal-1); }
  .token-list { list-style: none; padding: 0; }
  .actions, .repo-entry { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  input:not([type="checkbox"]), button {
    min-height: 2.5rem; min-width: 0; box-sizing: border-box; padding: var(--space-2) var(--space-3);
    color: var(--color-ink-1); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-2);
    border-radius: var(--radius-control); font: inherit;
  }
  input:not([type="checkbox"]) { width: 100%; }
  button { width: fit-content; overflow-wrap: anywhere; }
  button:disabled { opacity: 0.65; }
  .primary { background: var(--color-surface-selected); color: var(--color-signal-1); }
</style>
