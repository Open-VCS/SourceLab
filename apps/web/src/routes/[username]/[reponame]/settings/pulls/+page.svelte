<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import {
    fetchPullSettings,
    type PullSettings,
    type PullSettingsChanges,
    savePullSettings,
    validPullCommitLimit,
  } from '$lib/api/pull-settings';
  import type { Repository } from '$lib/api/repos';
  import { authState } from '$lib/auth.svelte';
  import GovernancePolicyForm from '$lib/components/GovernancePolicyForm.svelte';
  import MergeSourceRetentionField from '$lib/repositories/MergeSourceRetentionField.svelte';
  import PullCommitLimitField from '$lib/repositories/PullCommitLimitField.svelte';
  import { readCheckContexts, validCheckContexts } from '$lib/repositories/required-check-contexts';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  const workspace = useRepositoryWorkspace();
  const username = $derived(page.params.username ?? '');
  const reponame = $derived(page.params.reponame ?? '');
  const settingsHref = $derived(`/${encodeURIComponent(username)}/${encodeURIComponent(reponame)}/settings`);
  let repository = $state<Repository>();
  let original = $state<PullSettings>();
  const repositoryId = $derived(repository?.id ?? '');
  let pullsEnabled = $state(true);
  let retainMergeSource = $state(false);
  let requireResolvedDiscussions = $state(false);
  let requireCodeOwners = $state(false);
  let requireHeadRevision = $state(false);
  let commitLimit = $state<number | undefined>(0);
  let minimumApprovals = $state<number | undefined>(0);
  let invalidateApprovals = $state(true);
  let requiredChecks = $state('');
  const checkNames = $derived(readCheckContexts(requiredChecks));
  const checksValid = $derived(validCheckContexts(checkNames));
  let template = $state('');
  let loadError = $state('');
  let saveError = $state('');
  let saved = $state(false);
  let saving = $state(false);
  const valid = $derived(minimumApprovals !== undefined && Number.isInteger(minimumApprovals) && minimumApprovals >= 0 && minimumApprovals <= 20 && checksValid && validPullCommitLimit(commitLimit));

  const changed = $derived(original !== undefined && (
    retainMergeSource !== original.retain_merge_source_branch || commitLimit !== original.pull_max_commits || requireHeadRevision !== original.require_merge_head_revision || requireResolvedDiscussions !== original.require_resolved_merge_threads || requireCodeOwners !== (original.require_code_owner_approval ?? false) || pullsEnabled !== original.pulls_enabled || minimumApprovals !== original.minimum_approvals ||
    invalidateApprovals !== original.invalidate_approvals_on_source_refresh || template !== original.merge_message_template || checkNames.join('\n') !== original.required_check_contexts.join('\n')
  ));

  $effect(() => {
    if (authState.status === 'anonymous') void goto('/sign-in', { replaceState: true });
  });

  $effect(() => {
    if (!authState.isAuthenticated || !username || !reponame) return;
    repository = undefined;
    original = undefined;
    loadError = '';
    saveError = '';
    saved = false;
    saving = false;
    let current = true;
    void workspace.repository(username, reponame).then(async (repo) => {
      const settings = await fetchPullSettings(repo.id);
      if (!current) return;
      pullsEnabled = settings.pulls_enabled;
      minimumApprovals = settings.minimum_approvals;
      commitLimit = settings.pull_max_commits;
      requireHeadRevision = settings.require_merge_head_revision;
      retainMergeSource = settings.retain_merge_source_branch;
      requireResolvedDiscussions = settings.require_resolved_merge_threads;
      requireCodeOwners = settings.require_code_owner_approval ?? false;
      invalidateApprovals = settings.invalidate_approvals_on_source_refresh;
      template = settings.merge_message_template;
      requiredChecks = settings.required_check_contexts.join('\n');
      original = settings;
      repository = repo;
      if (settings.pulls_enabled !== repo.pulls_enabled) workspace.reportSettings({ ...repo, pulls_enabled: settings.pulls_enabled });
    }).catch((cause: unknown) => {
      if (current) loadError = cause instanceof Error ? cause.message : 'Unable to load pull request settings.';
    });
    return () => { current = false; };
  });

  const save = async (): Promise<void> => {
    const id = repositoryId;
    if (!repository || !original || minimumApprovals === undefined || commitLimit === undefined || !valid || saving || !changed) return;
    const previous = original;
    saving = true;
    saved = false;
    saveError = '';
    try {
      const changes: PullSettingsChanges = {};
      if (commitLimit !== previous.pull_max_commits) changes.pull_max_commits = commitLimit;
      if (pullsEnabled !== previous.pulls_enabled) changes.pulls_enabled = pullsEnabled;
      if (retainMergeSource !== previous.retain_merge_source_branch) changes.retain_merge_source_branch = retainMergeSource;
      if (requireResolvedDiscussions !== previous.require_resolved_merge_threads) changes.require_resolved_merge_threads = requireResolvedDiscussions;
      if (requireCodeOwners !== (previous.require_code_owner_approval ?? false)) changes.require_code_owner_approval = requireCodeOwners;
      if (requireHeadRevision !== previous.require_merge_head_revision) changes.require_merge_head_revision = requireHeadRevision;
      if (minimumApprovals !== previous.minimum_approvals) changes.minimum_approvals = minimumApprovals;
      if (invalidateApprovals !== previous.invalidate_approvals_on_source_refresh) changes.invalidate_approvals_on_source_refresh = invalidateApprovals;
      if (checkNames.join('\n') !== previous.required_check_contexts.join('\n')) changes.required_check_contexts = checkNames;
      if (template !== previous.merge_message_template) changes.merge_message_template = template;
      const settings = await savePullSettings(id, changes);
      if (!repository || id !== repositoryId) return;
      if (settings.pulls_enabled !== previous.pulls_enabled) {
        const repo = workspace.settings?.id === id ? { ...repository, ...workspace.settings } : repository;
        workspace.reportSettings({ ...repo, pulls_enabled: settings.pulls_enabled });
      }
      pullsEnabled = settings.pulls_enabled;
      original = settings;
      minimumApprovals = settings.minimum_approvals;
      commitLimit = settings.pull_max_commits;
      requireHeadRevision = settings.require_merge_head_revision;
      retainMergeSource = settings.retain_merge_source_branch;
      requireResolvedDiscussions = settings.require_resolved_merge_threads;
      requireCodeOwners = settings.require_code_owner_approval ?? false;
      invalidateApprovals = settings.invalidate_approvals_on_source_refresh;
      template = settings.merge_message_template;
      requiredChecks = settings.required_check_contexts.join('\n');
      saved = true;
    } catch (cause: unknown) {
      if (id === repositoryId) saveError = cause instanceof Error ? cause.message : 'Unable to save pull request settings.';
    } finally {
      if (id === repositoryId) saving = false;
    }
  };
</script>

<svelte:head>
  <title>Pull request settings · SourceLab</title>
</svelte:head>

<div class="pull-settings">
  <header>
    <a href={settingsHref}>Back to repository settings</a>
    <h1>Pull request settings</h1>
    <p>Manage the pull request feature, merge approvals, and default commit message for this repository.</p>
  </header>

  {#if loadError}
    <p class="error" role="alert">{loadError}</p>
  {:else if !repositoryId}
    <p role="status">Loading pull request settings…</p>
  {:else}
    <GovernancePolicyForm {saving} onsave={save}>
        <div class="panel">
          <h2>Availability</h2>
          <label class="toggle">
            <input type="checkbox" bind:checked={pullsEnabled} aria-describedby="availability-help" onchange={() => { saved = false; }} />
            Enable pull requests
          </label>
          <p id="availability-help">Disabling pull requests hides their repository navigation and prevents opening or merging them. Existing pull requests and reviews are kept.</p>
        </div>
        {#if original?.pull_commit_policy}
          <div class="panel">
            <h2>Comparison policy</h2>
            <PullCommitLimitField bind:value={commitLimit} instance={original.pull_commit_policy.instance}
              team={original.pull_commit_policy.team} effective={original.pull_commit_policy.effective} onedit={() => { saved = false; }} />
          </div>
        {/if}
        <div class="panel">
          <h2>Merge checks</h2>
          <p>These checks apply to web merges in SourceLab. They do not restrict direct pushes from native Lore clients.</p>
          <label for="minimum-approvals">Repository approval minimum</label>
          <input id="minimum-approvals" type="number" min="0" max="20" step="1" required aria-describedby="approval-help" bind:value={minimumApprovals} oninput={() => { saved = false; }} />
          <p id="approval-help">Only the latest verdict from each current repository participant counts. The pull request author cannot count toward the minimum. Use 0 to inherit. Outstanding change requests still block merges.</p>
          {#if original?.approval_policy}
            <p>Inherited minimums: instance {original.approval_policy.instance}, team {original.approval_policy.team}.
              The strictest rule wins. <strong>Effective minimum: {original.approval_policy.effective}.</strong></p>
            <button type="button" disabled={minimumApprovals === 0} onclick={() => { minimumApprovals = 0; saved = false; }}>Use inherited minimum</button>
          {/if}
          <label class="toggle">
            <input type="checkbox" bind:checked={invalidateApprovals} aria-describedby="approval-refresh-help" onchange={() => { saved = false; }} />
            Require fresh approvals when the source revision is refreshed
          </label>
          <p id="approval-refresh-help">For ordinary pull requests, a refresh updates the pinned source revision without changing the target. While this rule is on, only approvals for the refreshed revision count. Mirror resolution pull requests always require approvals for their current revision.</p>
          {#if original?.refreshed_source_approval_policy}
            <p>Instance: {original.refreshed_source_approval_policy.instance ? 'required' : 'optional'}; team: {original.refreshed_source_approval_policy.team ? 'required' : 'optional'}. <strong>Saved effective fresh approval rule: {original.refreshed_source_approval_policy.effective ? 'required' : 'optional'}.</strong> Clearing the local setting cannot waive a parent requirement.</p>
          {/if}
          {#if original?.merge_head_revision_policy}
            <label class="toggle">
              <input type="checkbox" bind:checked={requireHeadRevision} aria-describedby="merge-head-revision-help" onchange={() => { saved = false; }} />
              Require the exact reviewed source revision for this repository
            </label>
            <p id="merge-head-revision-help">Uncheck to inherit. Instance: {original.merge_head_revision_policy.instance ? 'required' : 'optional'}; team: {original.merge_head_revision_policy.team ? 'required' : 'optional'}. <strong>Saved effective rule: {original.merge_head_revision_policy.effective ? 'required' : 'optional'}.</strong> A parent requirement cannot be turned off here.</p>
          {/if}
          {#if original?.merge_discussion_policy}
            <label class="toggle">
              <input type="checkbox" bind:checked={requireResolvedDiscussions} aria-describedby="merge-discussion-help" onchange={() => { saved = false; }} />
              Require resolved review discussions for this repository
            </label>
            <p id="merge-discussion-help">Uncheck to inherit. Instance: {original.merge_discussion_policy.instance ? 'required' : 'optional'}; team: {original.merge_discussion_policy.team ? 'required' : 'optional'}. <strong>Saved effective discussion rule: {original.merge_discussion_policy.effective ? 'required' : 'optional'}.</strong> A parent requirement cannot be turned off here.</p>
          {/if}
          {#if original?.merge_source_branch_policy}
            <MergeSourceRetentionField bind:retain={retainMergeSource} instance={original.merge_source_branch_policy.instance}
              team={original.merge_source_branch_policy.team} effective={original.merge_source_branch_policy.effective} onedit={() => { saved = false; }} />
          {/if}
          {#if original?.require_code_owner_approval !== undefined}
            <label class="toggle">
              <input type="checkbox" bind:checked={requireCodeOwners} aria-describedby="code-owner-policy-help" onchange={() => { saved = false; }} />
              Require Code Owner approval
            </label>
            <div id="code-owner-policy-help">
              <p>SourceLab uses the root CODEOWNERS file on the reviewed target revision. Each matching rule needs a current, eligible owner to approve the exact source revision. A missing or unverifiable file blocks the merge when required.</p>
              {#if original.code_owner_approval_policy}
                <p>Uncheck to inherit. Instance: {original.code_owner_approval_policy.instance ? 'required' : 'optional'}; team: {original.code_owner_approval_policy.team ? 'required' : 'optional'}. <strong>Saved effective Code Owner rule: {original.code_owner_approval_policy.effective ? 'required' : 'optional'}.</strong> A parent requirement cannot be turned off here.</p>
              {/if}
            </div>
          {/if}
          <label for="required-checks">Repository required external check contexts</label>
          <textarea id="required-checks" rows="4" maxlength="1800" aria-describedby="required-checks-help" aria-invalid={!checksValid} placeholder="ci/build" bind:value={requiredChecks} oninput={() => { saved = false; }}></textarea>
          <div id="required-checks-help">
            <p>Enter up to 20 unique lowercase context names, one per line. Every required context must report success for the pinned source revision. Leave blank to inherit without adding repository checks.</p>
            <p>Create reporting credentials in <a href={`${settingsHref}/revision-status`}>Revision status settings</a>. Checks that have not reported yet block web merges.</p>
          </div>
          {#if original?.required_check_policy}
            <section class="check-policy" aria-label="Effective external check policy">
              <p>Instance checks: {original.required_check_policy.instance.join(', ') || 'None'}.</p>
              <p>Team checks: {original.required_check_policy.team.join(', ') || 'None'}.</p>
              <p><strong>Saved effective checks: {original.required_check_policy.effective.join(', ') || 'None'}.</strong></p>
            </section>
          {/if}
          {#if !checksValid}<p class="error" role="alert">Use unique lowercase names of up to 80 characters: letters, numbers, periods, underscores, hyphens, and single slashes.</p>{/if}

        </div>
        <div class="panel">
          <h2>Merge commit message</h2>
          <label for="merge-message">Message template</label>
          <textarea id="merge-message" rows="5" maxlength="1000" aria-describedby="template-help" placeholder={'Merge SourceLab pull request %{id}'} bind:value={template} oninput={() => { saved = false; }}></textarea>
          <div id="template-help">
            <p>Leave blank to use the standard SourceLab message. Available variables:</p>
            <ul class="variables">
              {#each ['%{title}', '%{id}', '%{source_branch}', '%{target_branch}'] as variable (variable)}
                <li><code>{variable}</code></li>
              {/each}
            </ul>
          </div>
        </div>
        <div class="actions">
          <button type="submit" disabled={!changed || !valid}>{saving ? 'Saving…' : 'Save changes'}</button>
          {#if saved}<p role="status">Pull request settings saved.</p>{/if}
          {#if saveError}<p class="error" role="alert">{saveError}</p>{/if}
        </div>
    </GovernancePolicyForm>
  {/if}
</div>

<style>
  .pull-settings { --governance-policy-gap: var(--space-4); min-width: 0; padding: var(--space-4); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  header { margin-bottom: var(--space-5); }
  header a { color: var(--color-signal-1); }
  h1, h2, label { color: var(--color-ink-1); }
  h1 { margin: var(--space-2) 0; font: 600 var(--type-display) var(--font-ui); }
  h2 { margin: 0; font: 600 var(--type-heading) var(--font-ui); }
  p { margin: 0; }
  .panel { display: grid; gap: var(--space-3); min-width: 0; padding: var(--space-5); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  label { font-weight: 600; }
  input:not([type='checkbox']), textarea { box-sizing: border-box; min-width: 0; max-width: 100%; padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: var(--type-body) var(--font-ui); }
  input[type="number"] { width: 7rem; }
  .toggle { display: flex; align-items: center; gap: var(--space-2); width: fit-content; }
  .toggle input { width: 1.2rem; height: 1.2rem; margin: 0; accent-color: var(--color-signal-1); }
  textarea { width: 100%; font-family: var(--font-mono); resize: vertical; }
  .check-policy { overflow-wrap: anywhere; }
  .variables { display: flex; flex-wrap: wrap; gap: var(--space-2); list-style: none; margin: var(--space-2) 0 0; padding: 0; }
  .variables li { min-width: 0; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  code { font-family: var(--font-mono); overflow-wrap: anywhere; }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  button { min-height: 38px; padding: var(--space-2) var(--space-4); border: var(--border-width) solid var(--color-signal-1); border-radius: var(--radius-control); color: var(--color-canvas); background: var(--color-signal-1); font: 600 var(--type-body) var(--font-ui); cursor: pointer; }
  button:disabled { opacity: 0.65; cursor: not-allowed; }
  .error { color: var(--color-status-error); }
  :is(input, textarea):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  @media (max-width: 640px) { .pull-settings, .panel { padding: var(--space-3); } }
</style>
