<script lang="ts">
  import { onMount } from 'svelte';
  import { fetchBranchActions } from '$lib/api/branch-actions';
  import { getCIPipelinePlan } from '$lib/api/ci-pipeline-plan';
  import { isPipelinePin } from '$lib/api/ci-pool';
  import { fetchBranchCatalog, type RepositoryBranch } from '$lib/api/lore';
  import { changeDeploymentTarget, createDeploymentTarget, listDeploymentTargets, type DeploymentTarget, type DeploymentTargets } from '$lib/api/ci-deployment-targets';
  import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
  import { branchName } from '$lib/repositories/branches';
  import SettingsSection from '../SettingsSection.svelte';

  let { repoId }: { repoId: string } = $props();
  const lifetime = new AbortController();
  let listing = $state<DeploymentTargets>();
  let branches = $state<RepositoryBranch[]>([]);
  let branchId = $state('');
  let selected = $derived(branches.find((branch) => branch.id === branchId));
  let validated = $state<RepositoryBranch>();
  let jobs = $state<string[]>([]);
  let job = $state('');
  let name = $state('');
  let loading = $state(true);
  let checking = $state(false);
  let changing = $state(false);
  let loadError = $state('');
  let branchError = $state('');
  let actionError = $state('');
  let notice = $state('');
  let targetHeading = $state<HTMLElement>();
  let reloadJobs = $state(0);
  const namePattern = '[A-Za-z0-9][A-Za-z0-9 _\\-]{0,47}';
  const describe = (err: unknown, fallback: string) => err instanceof Error ? err.message : fallback;
  const describeBranch = (id: string) => {
    const branch = branches.find((item) => item.id === id);
    return branch ? branchName(branch) : id;
  };

  onMount(() => {
    void load();
    return () => lifetime.abort();
  });

  async function load() {
    loading = true;
    loadError = '';
    try {
      const result = await listDeploymentTargets(repoId, lifetime.signal);
      if (lifetime.signal.aborted) return;
      listing = result;
      if (result.can_edit || result.items.length) {
        const catalog = await fetchBranchCatalog(repoId, '', lifetime.signal);
        if (!lifetime.signal.aborted) branches = catalog.branches.filter((branch) => isPipelinePin({ branch: branch.id, pin: branch.revision }));
      }
    } catch (err) {
      if (lifetime.signal.aborted) return;
      if (isRequestAccessDenied(err)) listing = undefined;
      if (listing) branchError = describe(err, 'Could not load Lore branches.');
      else loadError = describe(err, 'Could not load deployment targets.');
    } finally {
      if (!lifetime.signal.aborted) loading = false;
    }
  }

  $effect(() => {
    const branch = selected;
    void reloadJobs;
    validated = undefined;
    job = '';
    jobs = [];
    branchError = '';
    if (!branch) { checking = false; return; }
    checking = true;
    const controller = new AbortController();
    void findGatedJobs(branch, controller.signal);
    return () => controller.abort();
  });

  async function findGatedJobs(branch: RepositoryBranch, signal: AbortSignal) {
    try {
      const details = await fetchBranchActions({ repositoryId: repoId, branch, signal });
      if (signal.aborted) return;
      if (details.protected !== true) throw new Error('Choose a Lore branch whose protection can be verified.');
      const plan = await getCIPipelinePlan(repoId, branch.id, branch.revision, signal);
      if (signal.aborted) return;
      jobs = plan.version === 2 ? plan.jobs.filter((candidate) => candidate.requires_approval).map((candidate) => candidate.name) : [];
      validated = branch;
    } catch (err) {
      if (!signal.aborted) branchError = describe(err, 'Could not load approval-required jobs.');
    } finally {
      if (!signal.aborted) checking = false;
    }
  }

  async function create(event: SubmitEvent) {
    event.preventDefault();
    const branch = validated;
    if (!branch || !listing?.can_edit || branch.id !== branchId || !jobs.includes(job) || !name.trim() || changing) return;
    changing = true;
    actionError = ''; notice = '';
    try {
      const row = await createDeploymentTarget(repoId, name.trim(), branch, job, lifetime.signal);
      if (lifetime.signal.aborted) return;
      listing.items = [...listing.items, row];
      notice = `${row.name} created. The job still needs independent approval.`;
      name = ''; branchId = '';
      targetHeading?.focus();
    } catch (err) {
      if (!lifetime.signal.aborted) await mutationError(err, 'Could not create the deployment target.');
    } finally {
      if (!lifetime.signal.aborted) changing = false;
    }
  }

  async function setFreeze(row: DeploymentTarget) {
    if (!listing?.can_edit || changing) return;
    changing = true;
    actionError = ''; notice = '';
    try {
      const updated = await changeDeploymentTarget(repoId, row, !row.frozen, lifetime.signal);
      if (lifetime.signal.aborted) return;
      listing.items = listing.items.map((item) => item.id === updated.id ? updated : item);
      notice = updated.frozen ? `${updated.name} frozen. New approvals, claims and checkout are blocked.` :
        `${updated.name} unfrozen. The job needs a fresh independent approval.`;
    } catch (err) {
      if (!lifetime.signal.aborted) await mutationError(err, 'Could not change the deployment freeze.');
    } finally {
      if (!lifetime.signal.aborted) changing = false;
    }
  }

  async function mutationError(err: unknown, fallback: string) {
    actionError = describe(err, fallback);
    if (isRequestAccessDenied(err)) listing = undefined;
    else if (err instanceof RequestStatusError && err.status === 409) await load();
  }
</script>

<SettingsSection id="deployment-targets-list" title="Configured targets">
  <h3 class="visually-hidden" tabindex="-1" bind:this={targetHeading}>Deployment target list</h3>
  <div class="target-content">
    <p class="section-intro">Freezing blocks new approvals, claims and checkout for the bound job. A compatible runner stops an active attempt after its next rejected heartbeat. Freezing does not undo changes or disconnect a Lore session that is already open.</p>
    {#if loading}<p role="status">Loading deployment targets…</p>{/if}
    {#if loadError}<p role="alert" class="message message--error">{loadError}</p><button type="button" class="button" onclick={load}>Retry deployment targets</button>{/if}
    {#if actionError}<p role="alert" class="message message--error">{actionError}</p>{/if}
    {#if notice}<p role="status" class="message message--ok">{notice}</p>{/if}
    {#if listing}
      {#if listing.items.length}
        <ul class="targets" aria-label="Deployment targets">
          {#each listing.items as row (row.id)}
            <li class="danger-row">
              <div><strong>{row.name}</strong> · {row.frozen ? 'Frozen' : 'Open to approval'}
                <p><code>{describeBranch(row.branch_id)}</code> · <code>{row.job_name}</code></p></div>
              {#if listing.can_edit}
                <button type="button" class="button" class:button--danger={!row.frozen} disabled={changing} onclick={() => setFreeze(row)}>
                  {row.frozen ? 'Unfreeze' : 'Freeze'} {row.name}
                </button>
              {/if}
            </li>
          {/each}
        </ul>
      {:else if !loading}<p>No deployment targets have been configured.</p>{/if}
      {#if !listing.can_edit}<p>Editing requires a writable instance and an active, unarchived Lore repository.</p>{/if}
    {/if}
  </div>
</SettingsSection>

{#if listing?.can_edit}
  <SettingsSection id="add-deployment-target" title="Add a deployment target">
    <p class="section-intro">Choose a job that already requires approval in a parallel version 2 pipeline on a protected branch. This does not grant credentials or govern other jobs.</p>
    <form class="settings-form" onsubmit={create}>
      <label class="field"><span>Target name</span><input bind:value={name} required maxlength="48" pattern={namePattern} placeholder="Staging" /></label>
      <label class="field"><span>Lore branch</span>
        <select bind:value={branchId} required disabled={loading || changing}>
          <option value="">Choose a branch</option>
          {#each branches as branch (branch.id)}<option value={branch.id}>{branchName(branch)}</option>{/each}
        </select>
      </label>
      {#if checking}<p role="status">Checking the branch and its pipeline…</p>
      {:else if branchError}<p role="alert" class="message message--error">{branchError}</p>
        <div><button class="button" type="button" onclick={() => { if (branchId) reloadJobs++; else void load(); }}>Retry branch check</button></div>
      {:else if selected && !jobs.length}<p>No approval-required jobs at this branch’s current revision.</p>{/if}
      <label class="field"><span>Approval-required job</span>
        <select bind:value={job} required disabled={checking || !jobs.length || changing}>
          <option value="">Choose a job</option>
          {#each jobs as candidate (candidate)}<option value={candidate}>{candidate}</option>{/each}
        </select>
      </label>
      <div class="actions"><button class="button button--primary" type="submit" disabled={!validated || !job || changing}>Create deployment target</button></div>
    </form>
  </SettingsSection>
{/if}

<style>
  .target-content { display: grid; gap: var(--space-3); }
  .targets { padding: 0; margin: 0; list-style: none; }
  code { overflow-wrap: anywhere; }
  .field select, input { min-width: 0; }
</style>
