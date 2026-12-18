<script lang="ts">
  import { fetchTeamMergeGovernance, type TeamMergeGovernance, saveTeamMergeGovernance, validPullCommitLimit } from '$lib/api/pull-settings';

  import GovernancePolicyForm from '$lib/components/GovernancePolicyForm.svelte';
  import MergeSourceRetentionField from '$lib/repositories/MergeSourceRetentionField.svelte';
  import PullCommitLimitField from '$lib/repositories/PullCommitLimitField.svelte';
  import { readCheckContexts, validCheckContexts } from '$lib/repositories/required-check-contexts';

  let { teamId }: { teamId: string } = $props();
  let policy = $state<TeamMergeGovernance>();
  let retainMergeSource = $state(false);
  let requireResolvedDiscussions = $state(false);
  let requireFreshApproval = $state(false);
  let requireCodeOwners = $state(false);
  let requireHeadRevision = $state(false);
  let commitLimit = $state<number | undefined>(0);
  let minimum = $state<number>();
  let requiredChecks = $state('');
  const checkNames = $derived(readCheckContexts(requiredChecks));
  const checksValid = $derived(validCheckContexts(checkNames));
  let loading = $state(true);
  let saving = $state(false);
  let error = $state('');
  let saved = $state(false);
  const valid = $derived(minimum !== undefined && Number.isInteger(minimum) && minimum >= 0 && minimum <= 20 && checksValid && validPullCommitLimit(commitLimit));
  const changed = $derived(policy !== undefined && (commitLimit !== policy.pull_max_commits || minimum !== policy.minimum_approvals || retainMergeSource !== policy.retain_merge_source_branch || requireResolvedDiscussions !== policy.require_resolved_merge_threads || requireFreshApproval !== (policy.require_refreshed_source_approval ?? false) || requireCodeOwners !== (policy.require_code_owner_approval ?? false) || requireHeadRevision !== policy.require_merge_head_revision || checkNames.join('\n') !== policy.required_check_contexts.join('\n')));

  $effect(() => {
    const id = teamId;
    let current = true;
    void fetchTeamMergeGovernance(id).then((result) => {
      if (!current) return;
      policy = result;
      minimum = result.minimum_approvals;
      commitLimit = result.pull_max_commits;
      requireHeadRevision = result.require_merge_head_revision;
      requireCodeOwners = result.require_code_owner_approval ?? false;
      retainMergeSource = result.retain_merge_source_branch;
      requireResolvedDiscussions = result.require_resolved_merge_threads;
      requireFreshApproval = result.require_refreshed_source_approval ?? false;
      requiredChecks = result.required_check_contexts.join('\n');
    }).catch((cause: unknown) => {
      if (current) error = cause instanceof Error ? cause.message : 'Could not load merge policy.';
    }).finally(() => {
      if (current) loading = false;
    });
    return () => { current = false; };
  });

  async function save() {
    if (!changed || !valid || minimum === undefined || commitLimit === undefined || saving) return;
    saving = true;
    error = '';
    saved = false;
    try {
      policy = await saveTeamMergeGovernance(teamId, {
        ...(checkNames.join('\n') !== policy?.required_check_contexts.join('\n') ? { required_check_contexts: checkNames } : {}),
        ...(commitLimit !== policy?.pull_max_commits ? { pull_max_commits: commitLimit } : {}),
        ...(minimum !== policy?.minimum_approvals ? { minimum_approvals: minimum } : {}),
        ...(requireFreshApproval !== (policy?.require_refreshed_source_approval ?? false) ? { require_refreshed_source_approval: requireFreshApproval } : {}),
        ...(retainMergeSource !== policy?.retain_merge_source_branch ? { retain_merge_source_branch: retainMergeSource } : {}),
        ...(requireResolvedDiscussions !== policy?.require_resolved_merge_threads ? { require_resolved_merge_threads: requireResolvedDiscussions } : {}),
        ...(requireCodeOwners !== (policy?.require_code_owner_approval ?? false) ? { require_code_owner_approval: requireCodeOwners } : {}),
        ...(requireHeadRevision !== policy?.require_merge_head_revision ? { require_merge_head_revision: requireHeadRevision } : {}),
      });
      requireHeadRevision = policy.require_merge_head_revision;
      requireCodeOwners = policy.require_code_owner_approval ?? false;
      retainMergeSource = policy.retain_merge_source_branch;
      requireResolvedDiscussions = policy.require_resolved_merge_threads;
      requireFreshApproval = policy.require_refreshed_source_approval ?? false;
      requiredChecks = policy.required_check_contexts.join('\n');
      minimum = policy.minimum_approvals;
      commitLimit = policy.pull_max_commits;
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
    <GovernancePolicyForm {saving} onsave={save}>
      {#if policy.instance_pull_max_commits !== undefined && policy.effective_pull_max_commits !== undefined}
        <PullCommitLimitField bind:value={commitLimit} instance={policy.instance_pull_max_commits} effective={policy.effective_pull_max_commits}
          onedit={() => { saved = false; }} />
      {/if}
      <label for="team-merge-approvals">Team approval minimum</label>
      <input id="team-merge-approvals" type="number" min="0" max="20" step="1" required aria-describedby="merge-inheritance" bind:value={minimum} oninput={() => { saved = false; }} />
      <p id="merge-inheritance">Instance minimum: {policy.instance_minimum_approvals}. <strong>Effective team minimum: {policy.effective_minimum_approvals}.</strong> Repositories can require more approvals, never fewer. Use 0 to inherit.</p>
      <label>
        <input type="checkbox" bind:checked={requireHeadRevision} aria-describedby="team-merge-head-revision-help" onchange={() => { saved = false; }} />
        Require the exact reviewed source revision for this team
      </label>
      <p id="team-merge-head-revision-help">Uncheck to inherit the instance rule. Instance: {policy.instance_requires_merge_head_revision ? 'required' : 'optional'}. <strong>Saved effective rule: {policy.effective_requires_merge_head_revision ? 'required' : 'optional'}.</strong> Repositories cannot opt out of a requirement set here.</p>
      <label>
        <input type="checkbox" bind:checked={requireResolvedDiscussions} aria-describedby="team-merge-discussion-help" onchange={() => { saved = false; }} />
        Require resolved review discussions for this team
      </label>
      <p id="team-merge-discussion-help">Uncheck to inherit. Instance: {policy.instance_requires_resolved_merge_threads ? 'required' : 'optional'}. <strong>Saved effective discussion rule: {policy.effective_requires_resolved_merge_threads ? 'required' : 'optional'}.</strong> Repositories cannot opt out of a team or instance requirement.</p>
      {#if policy.instance_retains_merge_source_branch !== undefined && policy.effective_retains_merge_source_branch !== undefined}
        <MergeSourceRetentionField bind:retain={retainMergeSource} instance={policy.instance_retains_merge_source_branch}
          effective={policy.effective_retains_merge_source_branch} onedit={() => { saved = false; }} />
      {/if}
      {#if policy.require_refreshed_source_approval !== undefined}
        <label>
          <input type="checkbox" bind:checked={requireFreshApproval} aria-describedby="team-fresh-approval-help" onchange={() => { saved = false; }} />
          Require fresh approvals after source refresh for this team
        </label>
        <p id="team-fresh-approval-help">Uncheck to inherit the instance rule. Instance: {policy.instance_requires_refreshed_source_approval ? 'required' : 'optional'}. <strong>Saved effective Team rule: {policy.effective_requires_refreshed_source_approval ? 'required' : 'optional'}.</strong> Repositories can require fresh approvals but cannot waive this rule.</p>
      {/if}
      {#if policy.require_code_owner_approval !== undefined}
        <label>
          <input type="checkbox" bind:checked={requireCodeOwners} aria-describedby="team-code-owner-help" onchange={() => { saved = false; }} />
          Require Code Owner approvals for this team
        </label>
        <p id="team-code-owner-help">Uncheck to inherit. Instance: {policy.instance_requires_code_owner_approval ? 'required' : 'optional'}. <strong>Saved effective Code Owner rule: {policy.effective_requires_code_owner_approval ? 'required' : 'optional'}.</strong> Repositories cannot opt out of a team or instance requirement.</p>
      {/if}
      <label for="team-required-checks">Team required external check contexts</label>
      <textarea id="team-required-checks" rows="4" maxlength="1800" aria-describedby="team-check-help" aria-invalid={!checksValid} bind:value={requiredChecks} oninput={() => { saved = false; }}></textarea>
      <p id="team-check-help">Enter up to 20 unique lowercase names, one per line. Leave blank to inherit without adding Team checks. Repositories can add checks but cannot remove these.</p>
      <p>Instance checks: {policy.instance_required_check_contexts.join(', ') || 'None'}.</p>
      <p><strong>Saved effective Team checks: {policy.effective_required_check_contexts.join(', ') || 'None'}.</strong></p>
      {#if !checksValid}<p role="alert">Use unique lowercase names of up to 80 characters: letters, numbers, periods, underscores, hyphens, and single slashes.</p>{/if}
      <div class="actions">
        <button type="submit" disabled={!changed || !valid}>{saving ? 'Saving…' : 'Save policy'}</button>
        <button type="button" disabled={minimum === 0} onclick={() => { minimum = 0; saved = false; }}>Use inherited minimum</button>
      </div>
      {#if changed && !saving}<p role="status">Unsaved changes</p>{/if}
      {#if saved}<p role="status">Merge policy saved.</p>{/if}
    </GovernancePolicyForm>
  {/if}
</section>

<style>
  section { display: grid; gap: var(--space-3); min-width: 0; }
  h2, p { margin: 0; }
  input { max-width: 10rem; padding: var(--space-2); }
  textarea { max-width: 32rem; padding: var(--space-2); overflow-wrap: anywhere; }
  p { overflow-wrap: anywhere; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  button { padding: var(--space-2) var(--space-3); }
</style>
