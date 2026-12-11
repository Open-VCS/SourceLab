<script lang="ts">
  import { fetchOrganisationMergeGovernance, type OrganisationMergeGovernance, saveOrganisationMergeGovernance } from '$lib/api/pull-settings';

  let { organisationId }: { organisationId: string } = $props();
  let policy = $state<OrganisationMergeGovernance>();
  let minimum = $state<number>();
  let loading = $state(true);
  let saving = $state(false);
  let error = $state('');
  let saved = $state(false);
  const valid = $derived(minimum !== undefined && Number.isInteger(minimum) && minimum >= 0 && minimum <= 20);
  const changed = $derived(policy !== undefined && minimum !== policy.minimum_approvals);

  $effect(() => {
    const id = organisationId;
    let current = true;
    void fetchOrganisationMergeGovernance(id).then((result) => {
      if (!current) return;
      policy = result;
      minimum = result.minimum_approvals;
    }).catch((cause: unknown) => {
      if (current) error = cause instanceof Error ? cause.message : 'Could not load merge policy.';
    }).finally(() => {
      if (current) loading = false;
    });
    return () => { current = false; };
  });

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!changed || !valid || minimum === undefined || saving) return;
    saving = true;
    error = '';
    saved = false;
    try {
      policy = await saveOrganisationMergeGovernance(organisationId, minimum);
      minimum = policy.minimum_approvals;
      saved = true;
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Could not save merge policy.';
    } finally {
      saving = false;
    }
  }
</script>

<section aria-labelledby="merge-governance-heading">
  <h2 id="merge-governance-heading">Merge policies</h2>
  <p>Set a minimum number of independent approvals for pull requests merged through SourceLab. This does not change native Lore branch protection.</p>
  {#if loading}<p role="status">Loading merge policies…</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if policy}
    <form onsubmit={save}>
      <label for="organisation-merge-approvals">Organisation approval minimum</label>
      <input id="organisation-merge-approvals" type="number" min="0" max="20" step="1" required aria-describedby="merge-inheritance" bind:value={minimum} disabled={saving} oninput={() => { saved = false; }} />
      <p id="merge-inheritance">Instance minimum: {policy.instance_minimum_approvals}. <strong>Effective organisation minimum: {policy.effective_minimum_approvals}.</strong> Repositories can require more approvals, never fewer. Use 0 to inherit.</p>
      <div class="actions">
        <button type="submit" disabled={!changed || !valid || saving}>{saving ? 'Saving…' : 'Save policy'}</button>
        <button type="button" disabled={saving || minimum === 0} onclick={() => { minimum = 0; saved = false; }}>Use inherited minimum</button>
      </div>
      {#if changed && !saving}<p role="status">Unsaved changes</p>{/if}
      {#if saved}<p role="status">Merge policy saved.</p>{/if}
    </form>
  {/if}
</section>

<style>
  section, form { display: grid; gap: var(--space-3); min-width: 0; }
  h2, p { margin: 0; }
  input { max-width: 10rem; padding: var(--space-2); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  button { padding: var(--space-2) var(--space-3); }
</style>
