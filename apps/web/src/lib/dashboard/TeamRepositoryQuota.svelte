<script lang="ts">
  import GovernancePolicyForm from '$lib/components/GovernancePolicyForm.svelte';

  import { getTeamRepositoryQuota, maxTeamRepositoryLimit, saveTeamRepositoryQuota, type TeamRepositoryQuota } from '$lib/api/team-repository-quota';

  let { teamId }: { teamId: string } = $props();
  let quota = $state<TeamRepositoryQuota>();
  let input = $state<number>();
  let loading = $state(true);
  let saving = $state(false);
  let saved = $state(false);
  let error = $state('');
  let refresh = $state(0);
  let scope: AbortController;
  const id = $props.id();
  const valid = $derived(input !== undefined && Number.isInteger(input) && input >= 0 && input <= maxTeamRepositoryLimit);
  const changed = $derived(quota?.applicable && input !== quota.local);
  const display = (value: number) => value === 0 ? 'Unlimited' : value.toLocaleString();

  $effect(() => {
    void refresh;
    const team = teamId;
    const controller = new AbortController();
    scope = controller;
    loading = true;
    error = '';
    saved = false;
    quota = undefined;
    input = undefined;
    void getTeamRepositoryQuota(team, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      quota = result;
      input = result.local;
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load the Team repository quota.';
    }).finally(() => {
      if (!controller.signal.aborted) loading = false;
    });
    return () => controller.abort();
  });

  async function save() {
    if (!changed || !valid || input === undefined || saving) return;
    const controller = scope;
    saving = true;
    saved = false;
    error = '';
    try {
      const result = await saveTeamRepositoryQuota(teamId, input, controller.signal);
      if (controller.signal.aborted) return;
      quota = result;
      input = result.local;
      saved = true;
    } catch (cause) {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not save the Team repository quota.';
    } finally {
      if (!controller.signal.aborted) saving = false;
    }
  }
</script>

{#if quota?.applicable || loading || error}
  <section aria-labelledby={`${id}-title`}>
    <h2 id={`${id}-title`}>Managed repository quota</h2>
    {#if loading}<p role="status">Loading Team repository quota…</p>{/if}
    {#if error}<p role="alert">{error}</p>{/if}
    {#if error && !quota}<button type="button" onclick={() => { refresh += 1; }}>Retry</button>{/if}
    {#if quota?.applicable}
      <GovernancePolicyForm {saving} onsave={save}>
        <label for={`${id}-limit`}>Team repository limit</label>
        <input id={`${id}-limit`} type="number" min="0" max={maxTeamRepositoryLimit} step="1" required bind:value={input}
          aria-describedby={`${id}-help`} disabled={saving} oninput={() => { saved = false; }} />
        <p id={`${id}-help`}>Use 0 to inherit. An instance limit always applies. Archived repositories and active reservations count.</p>
        <p>Instance limit: {display(quota.instance)}. <strong>Effective Team limit: {display(quota.effective)}.</strong> Slots used: {quota.used}.</p>
        <div class="actions">
          <button type="submit" disabled={!valid || !changed || saving}>{saving ? 'Saving…' : 'Save repository quota'}</button>
          <button type="button" disabled={saving || input === 0} onclick={() => { input = 0; saved = false; }}>Use inherited limit</button>
        </div>
        {#if changed && !saving}<p role="status">Unsaved quota changes</p>{/if}
        {#if saved}<p role="status">Team repository quota saved.</p>{/if}
      </GovernancePolicyForm>
    {/if}
  </section>
{/if}

<style>
  section { display: grid; gap: var(--space-3); min-width: 0; }
  section { margin-bottom: var(--space-5); }
  h2, p { margin: 0; }
  input { max-width: 10rem; padding: var(--space-2); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  button { width: fit-content; max-width: 100%; padding: var(--space-2) var(--space-3); }
</style>
