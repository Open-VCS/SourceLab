<script lang="ts">
  import {
    fetchProjectRunners, registerProjectRunner, revokeProjectRunner, type ProjectRunner, type RegisteredProjectRunner,
  } from '$lib/api/ci-pool';
  import SettingsSection from '../SettingsSection.svelte';
  import '$lib/ci/runner-controls.css';

  let { repoId, repoPath, canRegister }: { repoId: string; repoPath: string; canRegister: boolean } = $props();
  let rows = $state<ProjectRunner[]>([]);
  let name = $state('');
  let days = $state<number | undefined>(90);
  let registered = $state<RegisteredProjectRunner>();
  let confirming = $state('');
  let notice = $state('');
  let error = $state('');
  let loading = $state(true);
  let busy = $state(false);
  let refresh = $state(0);
  let active: AbortController | undefined;
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
  const valid = $derived(Boolean(name.trim() && new TextEncoder().encode(name.trim()).length <= 80 &&
    days && Number.isInteger(days) && days >= 1 && days <= 365));

  $effect(() => {
    void refresh;
    const repositoryId = repoId;
    const controller = new AbortController();
    active = controller;
    loading = true;
    error = '';
    void fetchProjectRunners(repositoryId, controller.signal).then((list) => {
      if (!controller.signal.aborted) rows = list;
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load project runners.';
    }).finally(() => { if (!controller.signal.aborted) loading = false; });
    return () => controller.abort();
  });

  async function register(event: SubmitEvent) {
    event.preventDefault();
    const current = active;
    if (!current || !canRegister || !valid || !days || busy || registered) return;
    busy = true;
    error = '';
    notice = '';
    try {
      const worker = await registerProjectRunner({ repositoryId: repoId, name: name.trim(), days, signal: current.signal });
      if (current.signal.aborted) return;
      const { token, ...info } = worker;
      registered = { ...info, token };
      rows = [...rows, info];
      name = '';
    } catch (cause) {
      if (!current.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not register project runner.';
    } finally { if (!current.signal.aborted) busy = false; }
  }

  async function revoke(id: string) {
    const current = active;
    if (!current || busy || confirming !== id) return;
    busy = true;
    error = '';
    notice = '';
    try {
      await revokeProjectRunner({ repositoryId: repoId, runnerId: id, signal: current.signal });
      if (current.signal.aborted) return;
      rows = rows.filter((row) => row.id !== id);
      if (registered?.id === id) registered = undefined;
      confirming = '';
      notice = 'Runner revoked.';
    } catch (cause) {
      if (!current.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not revoke project runner.';
    } finally { if (!current.signal.aborted) busy = false; }
  }

  async function copyToken() {
    if (!registered) return;
    try {
      await navigator.clipboard.writeText(registered.token);
      notice = 'Runner token copied.';
    } catch {
      notice = 'Could not copy automatically. Select and copy the token.';
    }
  }
</script>

<SettingsSection id="project-runners" title="Legacy project runners">
  <div class="pool-content">
    <p>Keep existing project runners or register a runner that uses the legacy project-pool protocol. It polls SourceLab over HTTPS for queued runs; no webhook or inbound port is needed.</p>
    <p>Choose a branch when you <a href={`${repoPath}/pipelines`}>run a pipeline</a>, not when you register a runner. Existing branch-bound runners remain in <a href={`${repoPath}/settings/revision-status`}>Revision status</a>.</p>
    {#if error}<p role="alert">{error}</p>{/if}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if !canRegister}
      <p>Runner registration requires an active, managed Lore repository.</p>
    {:else if !registered}
      <form onsubmit={register}>
        <label>Runner name <input required maxlength="80" placeholder="Build host" bind:value={name} disabled={busy} /></label>
        <label>Expires in days <input class="pool-number" type="number" required min="1" max="365" bind:value={days} disabled={busy} /></label>
        <button type="submit" disabled={!valid || busy || loading}>{busy ? 'Saving…' : 'Register runner'}</button>
      </form>
    {/if}
    {#if registered}
      <div class="pool-card">
        <strong>{registered.name} registered</strong>
        <p>This token is shown only once. Save it in a private file and configure the standalone <a href="https://github.com/Open-VCS/sourcelab-runner">SourceLab Runner</a> to read it through <code>runner_token_file</code>.</p>
        <label>Runner token <input readonly value={registered.token} autocomplete="off" spellcheck="false" /></label>
        <p>Set <code>trigger = "server_pool_jobs"</code>. Repository ID: <code>{registered.repository_id}</code>. Native repository ID: <code>{registered.native_repository_id}</code>.</p>
        <p>Use a separate read-only Lore access token for checkout, and follow the Runner setup guide for the remaining configuration.</p>
        <div class="pool-actions">
          <button type="button" onclick={() => void copyToken()}>Copy runner token</button>
          <button type="button" onclick={() => { registered = undefined; notice = ''; }}>Hide runner token</button>
        </div>
      </div>
    {/if}
    {#if loading}
      <p role="status">Loading runner registrations…</p>
    {:else if rows.length}
      <ul aria-label="Active runner registrations">
        {#each rows as item (item.id)}
          <li class="pool-row">
            <div class="pool-stack">
              <strong>{item.name}</strong>
              <span class="pool-detail">Expires {date.format(new Date(item.expires_at * 1000))}</span>
            </div>
            {#if confirming === item.id}
              <div class="pool-actions">
                <button type="button" disabled={busy} onclick={() => { confirming = ''; }}>Cancel</button>
                <button type="button" disabled={busy} onclick={() => void revoke(item.id)}>Confirm runner revocation</button>
              </div>
            {:else}
              <button type="button" disabled={busy} onclick={() => { confirming = item.id; }}>Revoke {item.name}</button>
            {/if}
          </li>
        {/each}
      </ul>
    {:else if !error}
      <p>No active project runner registrations.</p>
    {/if}
    <div class="pool-actions"><button type="button" disabled={busy || loading} onclick={() => { refresh++; }}>Refresh runners</button></div>
  </div>
</SettingsSection>
