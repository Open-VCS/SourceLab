<script lang="ts">
  import {
    executorLabels, fetchSharedRunners, parseRunnerTags, registerSharedRunner, revokeSharedRunner,
    type RegisteredSharedRunner, type RunnerExecutor, type RunnerScope, type SharedRunner,
  } from '$lib/api/shared-ci';
  import './runner-controls.css';

  let { registrationScope, canRegister = true }: { registrationScope: RunnerScope; canRegister?: boolean } = $props();
  let rows = $state<SharedRunner[]>([]);
  let name = $state('');
  let days = $state<number | undefined>(90);
  let executor = $state<RunnerExecutor>('docker');
  let arch = $state<SharedRunner['arch']>('amd64');
  let tagsText = $state('');
  let untagged = $state(true);
  let registered = $state<RegisteredSharedRunner>();
  let confirming = $state('');
  let notice = $state('');
  let error = $state('');
  let loading = $state(true);
  let busy = $state(false);
  let lifetime: AbortController | undefined;
  const tagId = $props.id();
  const executorId = `${tagId}-executor`;
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
  const valid = $derived(Boolean(name.trim() && new TextEncoder().encode(name.trim()).length <= 80 &&
    days && Number.isInteger(days) && days >= 1 && days <= 365));

  const support = {
    instance: 'Repositories must opt in before instance runners can claim jobs.',
    access_group: 'Only repositories assigned to this access group can opt in to its runners.',
    repository: 'These runners can claim jobs only for this repository.',
  };

  $effect(() => {
    const target = registrationScope;
    const controller = new AbortController();
    lifetime = controller;
    rows = [];
    registered = undefined;
    confirming = '';
    notice = '';
    busy = false;
    name = '';
    tagsText = '';
    days = 90;
    executor = 'docker';
    arch = 'amd64';
    untagged = true;
    void load(target, controller.signal);
    return () => controller.abort();
  });

  async function load(target: RunnerScope, signal: AbortSignal) {
    error = '';
    loading = true;
    try {
      const list = await fetchSharedRunners(target, signal);
      if (!signal.aborted) rows = list;
    } catch (cause) {
      if (!signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load runner registrations.';
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  async function register(event: SubmitEvent) {
    event.preventDefault();
    const signal = lifetime?.signal;
    if (!signal || !canRegister || !valid || !days || busy || registered || loading) return;
    error = '';
    notice = '';
    busy = true;
    try {
      const tags = parseRunnerTags(tagsText);
      if (!tags.length && !untagged) throw new Error('Add at least one tag or allow untagged jobs.');
      const worker = await registerSharedRunner(registrationScope, {
        name: name.trim(), expires_in_days: days, executor, os: 'linux',
        arch: executor === 'kubernetes' ? 'amd64' : arch, tags, run_untagged: untagged,
      }, signal);
      if (signal.aborted) return;
      const { token, ...info } = worker;
      registered = { ...info, token };
      rows = [...rows, info];
      name = '';
      tagsText = '';
    } catch (cause) {
      if (!signal.aborted) error = cause instanceof Error ? cause.message : 'Could not register runner.';
    } finally {
      if (!signal.aborted) busy = false;
    }
  }

  async function revoke(id: string) {
    const signal = lifetime?.signal;
    if (!signal || busy || confirming !== id) return;
    busy = true;
    notice = '';
    error = '';
    try {
      await revokeSharedRunner(registrationScope, id, signal);
      if (signal.aborted) return;
      rows = rows.filter((row) => row.id !== id);
      if (registered?.id === id) registered = undefined;
      confirming = '';
      notice = 'Runner revoked.';
    } catch (cause) {
      if (!signal.aborted) error = cause instanceof Error ? cause.message : 'Could not revoke runner.';
    } finally {
      if (!signal.aborted) busy = false;
    }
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

  function refresh() {
    const signal = lifetime?.signal;
    if (signal) void load(registrationScope, signal);
  }
</script>

<div class="pool-content">
  <p>Register a Linux runner for queued pipelines. {support[registrationScope.kind]}</p>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if !canRegister}
    <p>Runner registration requires an active, managed Lore repository.</p>
  {:else if !registered}
    <form onsubmit={register}>
      <label>Runner name <input required maxlength="80" placeholder="Build host" bind:value={name} disabled={busy} /></label>
      <label for={executorId}>Executor <select id={executorId} bind:value={executor} disabled={busy}>
        <option value="docker">Docker</option>
        <option value="kubernetes">Kubernetes</option>
      </select></label>
      {#if executor === 'kubernetes'}
        <p class="pool-help">Kubernetes runs on Linux x86-64 and requires a dedicated, isolated build namespace. Follow the <a href="https://github.com/Open-VCS/sourcelab-runner">Runner setup guide</a> before registering.</p>
      {:else}
      <label>Architecture <select bind:value={arch} disabled={busy}>
        <option value="amd64">Linux x86-64</option>
        <option value="arm64">Linux ARM64</option>
      </select></label>
      {/if}
      <label>Expires in days <input class="pool-number" type="number" required min="1" max="365" bind:value={days} disabled={busy} /></label>
      <label>Runner tags <input bind:value={tagsText} aria-describedby={tagId} placeholder="build, gpu" disabled={busy} /></label>
      <p class="pool-help" id={tagId}>Separate tags with commas. A runner must have all tags requested by a run; tag matching is case-sensitive.</p>
      <label class="pool-check"><input type="checkbox" bind:checked={untagged} disabled={busy} /> Run untagged jobs</label>
      <button type="submit" disabled={!valid || busy || loading}>{busy ? 'Saving…' : 'Register shared runner'}</button>
    </form>
  {/if}
  {#if registered}
    <div class="pool-card">
      <strong>{registered.name} registered</strong>
      <p>This token is shown only once. Save it in a private file and follow the <a href="https://github.com/Open-VCS/sourcelab-runner">SourceLab Runner setup guide</a>.</p>
      <p>Use <code>trigger = "server_shared_jobs"</code> with <code>runner_token_file</code>. Shared workers use per-job Lore credentials; do not put a personal Lore token on the worker.</p>
      <label>Runner token <input readonly value={registered.token} autocomplete="off" spellcheck="false" /></label>
      <div class="pool-actions">
        <button type="button" onclick={() => void copyToken()}>Copy runner token</button>
        <button type="button" onclick={() => { registered = undefined; notice = ''; }}>Hide runner token</button>
      </div>
    </div>
  {/if}
  {#if loading}
    <p role="status">Loading runner registrations…</p>
  {:else if rows.length}
    <ul aria-label="Runner registrations">
      {#each rows as item (item.id)}
        <li class="pool-row">
          <div class="pool-stack">
            <strong>{item.name}</strong>
            {#if item.registration_blocked}
              <span>Registration blocked: its original authorisation is no longer valid. Revoke it and register a replacement if needed.</span>
            {/if}
            <span class="pool-detail">Linux / {item.arch} · {executorLabels[item.executor]} · Expires {date.format(new Date(item.expires_at * 1000))}</span>
            <span class="pool-detail">Tags: {item.tags.join(', ') || 'None'} · {item.run_untagged ? 'Accepts untagged jobs' : 'Tagged jobs only'}</span>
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
    <p>No active runner registrations.</p>
  {/if}
  <div class="pool-actions"><button type="button" disabled={busy || loading} onclick={refresh}>Refresh runners</button></div>
</div>
