<script lang="ts">
  import { createStatusCredential, fetchStatusCredentials, revokeStatusCredential, type StatusCredential } from '$lib/api/revision-status';

  let { repoId, canIssue }: { repoId: string; canIssue: boolean } = $props();
  let credentials = $state<StatusCredential[]>([]);
  let context = $state('');
  let days = $state<number | undefined>(30);
  let secret = $state('');
  let notice = $state('');
  let error = $state('');
  let busy = $state(false);
  let loading = $state(true);
  let revoking = $state<string>();
  let epoch = 0;
  const valid = $derived(Boolean(/^[a-z0-9][a-z0-9._/-]{0,79}$/.test(context) && !context.includes('//') && !context.endsWith('/') && days && Number.isInteger(days) && days >= 1 && days <= 365));
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });

  async function load(id: string, version: number, signal?: AbortSignal) {
    loading = true;
    error = '';
    try {
      const result = await fetchStatusCredentials(id, signal);
      if (version === epoch) credentials = result;
    } catch (cause) {
      if (version === epoch) error = cause instanceof Error ? cause.message : 'Could not load credentials.';
    } finally {
      if (version === epoch) loading = false;
    }
  }

  $effect(() => {
    const id = repoId;
    const controller = new AbortController();
    const version = ++epoch;
    secret = '';
    credentials = [];
    void load(id, version, controller.signal);
    return () => { epoch++; controller.abort(); };
  });

  async function issue(event: SubmitEvent) {
    event.preventDefault();
    if (!canIssue || !valid || !days || busy) return;
    const version = epoch;
    busy = true;
    secret = '';
    error = '';
    notice = '';
    try {
      const result = await createStatusCredential(repoId, context, days);
      if (version !== epoch) return;
      const { token, ...info } = result;
      secret = token;
      credentials = [info, ...credentials];
      context = '';
    } catch (cause) {
      if (version === epoch) error = cause instanceof Error ? cause.message : 'Could not issue a status credential.';
    } finally {
      if (version === epoch) busy = false;
    }
  }

  async function revoke(id: string) {
    if (busy || revoking !== id) return;
    const version = epoch;
    busy = true;
    error = '';
    notice = '';
    try {
      await revokeStatusCredential(repoId, id);
      if (version !== epoch) return;
      credentials = credentials.filter((entry) => entry.id !== id);
      revoking = undefined;
      notice = 'Status-report credential revoked.';
      if (secret.startsWith(`sl_status_${id}.`)) secret = '';
    } catch (cause) {
      if (version === epoch) error = cause instanceof Error ? cause.message : 'Could not revoke the credential.';
    } finally {
      if (version === epoch) busy = false;
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(secret);
      notice = 'Credential copied.';
    } catch {
      notice = 'Select the credential text to copy it manually.';
    }
  }
</script>

<div class="status-settings">
  <section class="panel" aria-labelledby="status-issue-title">
    <h2 id="status-issue-title">Status-report credentials</h2>
    <p>Use a credential as a bearer token with <code>POST /api/v1/ci/revision-status</code>. It can submit its assigned check only. It cannot sign in, read repositories, or push Lore content. Keep the token in your CI secret store.</p>
    {#if !canIssue}<p>New credentials require an active managed Lore repository.</p>{/if}
    <form onsubmit={issue}>
      <label>Check context
        <input placeholder="ci/build" bind:value={context} required maxlength="80" disabled={busy || loading || !canIssue} />
      </label>
      <label>Expires in days
        <input type="number" min="1" max="365" step="1" required bind:value={days} disabled={busy || loading || !canIssue} />
      </label>
      <button type="submit" disabled={busy || loading || !canIssue || !valid}>Create credential</button>
    </form>
    {#if secret}
      <section class="reveal" aria-label="One-time status credential">
        <p>Copy this now. SourceLab will not show it again.</p>
        <code>{secret}</code>
        <div class="actions">
          <button type="button" onclick={() => void copy()}>Copy credential</button>
          <button type="button" onclick={() => { secret = ''; }}>Hide credential</button>
        </div>
      </section>
    {/if}
  </section>

  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  <section class="panel" aria-labelledby="current-status-credentials">
    <h2 id="current-status-credentials">Active credentials</h2>
    {#if loading}<p role="status">Loading credentials…</p>
    {:else if !credentials.length}<p>No active status-report credentials.</p>
    {:else}
      <ul>
        {#each credentials as item (item.id)}
          <li>
            <div><strong>{item.context}</strong><p>Expires {date.format(new Date(item.expires_at * 1000))}</p></div>
            {#if revoking === item.id}
              <div class="actions">
                <span>Stop new reports with this credential?</span>
                <button type="button" disabled={busy} onclick={() => { revoking = undefined; }}>Cancel</button>
                <button class="danger" type="button" disabled={busy} onclick={() => void revoke(item.id)}>Confirm revocation</button>
              </div>
            {:else}
              <button type="button" disabled={busy} onclick={() => { revoking = item.id; }}>Revoke {item.context}</button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</div>

<style>
  .status-settings { display: grid; gap: var(--space-3); min-width: 0; }
  .panel { padding: var(--space-3); min-width: 0; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  p { margin: var(--space-2) 0 0; color: var(--color-ink-2); overflow-wrap: anywhere; }
  .danger, p[role='alert'] { color: var(--color-status-error); }
  form, .actions, li { display: flex; flex-wrap: wrap; align-items: end; gap: var(--space-2); }
  form { margin-block-start: var(--space-2); }
  label { display: grid; gap: var(--space-1); min-width: 0; }
  input { max-width: 100%; box-sizing: border-box; padding: var(--space-1) var(--space-2); font: inherit; color: var(--color-ink-1); background: var(--color-surface-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); }
  input[type='number'] { width: 6.5rem; }
  button { cursor: pointer; }
  button:disabled { opacity: .6; cursor: not-allowed; }
  .reveal { padding: var(--space-2); margin-block-start: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); }
  .reveal code { display: block; overflow-wrap: anywhere; margin-block: var(--space-2); }
  ul { list-style: none; padding: 0; margin: var(--space-2) 0 0; }
  li { align-items: center; justify-content: space-between; padding-block: var(--space-2); border-top: 1px solid var(--color-line-1); overflow-wrap: anywhere; }
</style>
