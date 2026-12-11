<script lang="ts">
  import { addRunnerGrant, deleteRunnerGrant, fetchRunnerGrants, type RunnerGrant, type RunnerGrants } from '$lib/api/shared-ci';
  import './runner-controls.css';

  let { repositoryId, canConfigure }: { repositoryId: string; canConfigure: boolean } = $props();
  let data = $state<RunnerGrants>();
  let selected = $state('');
  let confirming = $state('');
  let error = $state('');
  let notice = $state('');
  let loading = $state(false);
  let busy = $state(false);
  let lifetime: AbortController | undefined;
  const activeInstance = $derived(data?.grants.some((item) => item.active && item.scope === 'instance'));
  const availableTeams = $derived(data?.available_access_groups.filter((team) =>
    !data?.grants.some((item) => item.active && item.scope === 'access_group' && item.scope_id === team.id)) ?? []);

  $effect(() => {
    const id = repositoryId;
    const enabled = canConfigure;
    const controller = new AbortController();
    lifetime = controller;
    data = undefined;
    selected = '';
    confirming = '';
    error = '';
    notice = '';
    busy = false;
    loading = false;
    if (enabled) void load(id, controller.signal);
    return () => controller.abort();
  });

  async function load(id: string, signal: AbortSignal) {
    loading = true;
    error = '';
    try {
      const response = await fetchRunnerGrants(id, signal);
      if (!signal.aborted) data = response;
    } catch (cause) {
      if (!signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load runner access.';
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  function label(grant: RunnerGrant) {
    if (grant.scope === 'instance') return 'Instance runners';
    const name = data?.available_access_groups.find((team) => team.id === grant.scope_id)?.name;
    return name ? `Access group: ${name}` : `Unavailable access group (${grant.scope_id})`;
  }

  async function add(event: SubmitEvent) {
    event.preventDefault();
    const signal = lifetime?.signal;
    if (!signal || !canConfigure || !data || !selected || busy || loading) return;
    const instance = selected === 'instance';
    if (instance ? activeInstance : !availableTeams.some((team) => team.id === selected)) return;
    busy = true;
    error = '';
    notice = '';
    try {
      const row = await addRunnerGrant(repositoryId, instance ? 'instance' : 'access_group', instance ? '' : selected, signal);
      if (signal.aborted) return;
      data = {
        ...data,
        grants: [...data.grants.filter((item) => item.id !== row.id && (item.scope !== row.scope || item.scope_id !== row.scope_id)), row],
      };
      selected = '';
      notice = `${label(row)} authorised.`;
    } catch (cause) {
      if (!signal.aborted) error = cause instanceof Error ? cause.message : 'Could not authorise runners.';
    } finally {
      if (!signal.aborted) busy = false;
    }
  }

  async function remove(grant: RunnerGrant) {
    const signal = lifetime?.signal;
    if (!signal || !canConfigure || !data || confirming !== grant.id || busy || loading) return;
    busy = true;
    error = '';
    notice = '';
    try {
      await deleteRunnerGrant(repositoryId, grant.id, signal);
      if (signal.aborted) return;
      notice = `Access for ${label(grant)} removed.`;
      data = { ...data, grants: data.grants.filter((item) => item.id !== grant.id) };
      confirming = '';
    } catch (cause) {
      if (!signal.aborted) error = cause instanceof Error ? cause.message : 'Could not remove runner access.';
    } finally {
      if (!signal.aborted) busy = false;
    }
  }

  function refresh() {
    if (lifetime && !loading && !busy) void load(repositoryId, lifetime.signal);
  }
</script>

<div class="pool-content">
  <p>Instance and access group runners cannot claim jobs for this repository unless you authorise their scope here. Only access groups assigned to this repository are available.</p>
  <p>Authorise only runner operators you trust with repository contents. Revoking access stops new claims, but cannot undo data a runner already fetched.</p>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if !canConfigure}
    <p>Shared runner access requires an active, managed Lore repository.</p>
  {:else}
    {#if loading}<p role="status">Loading shared runner access…</p>{/if}
    {#if data}
      {#if data.grants.length}
        <ul aria-label="Shared runner access">
          {#each data.grants as grant (grant.id)}
            <li class="pool-row">
              <div class="pool-stack">
                <strong>{label(grant)}</strong>
                <span class="pool-detail">{grant.active ? 'Authorised' : 'Inactive · no jobs can be claimed'}</span>
              </div>
              {#if confirming === grant.id}
                <div class="pool-actions">
                  <button type="button" disabled={busy} onclick={() => { confirming = ''; }}>Cancel</button>
                  <button type="button" disabled={busy || loading} onclick={() => void remove(grant)}>Confirm removal</button>
                </div>
              {:else}
                <button type="button" disabled={busy || loading} onclick={() => { confirming = grant.id; }}>Remove access for {label(grant)}</button>
              {/if}
            </li>
          {/each}
        </ul>
      {:else}<p>No shared runner scopes are authorised.</p>{/if}
      {#if !activeInstance || availableTeams.length}
        <form onsubmit={add}>
          <label>Runner scope
            <select required bind:value={selected} disabled={busy || loading}>
              <option value="">Choose runner scope</option>
              {#if !activeInstance}<option value="instance">Instance runners</option>{/if}
              {#each availableTeams as team (team.id)}<option value={team.id}>Access group: {team.name}</option>{/each}
            </select>
          </label>
          <button type="submit" disabled={!selected || busy || loading}>Authorise runners</button>
        </form>
      {/if}
    {/if}
    <div class="pool-actions"><button type="button" disabled={busy || loading} onclick={refresh}>Refresh access</button></div>
  {/if}
</div>
