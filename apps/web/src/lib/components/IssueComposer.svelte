<script lang="ts">
  import { goto } from '$app/navigation';
  import { createRepositoryIssue } from '$lib/api/issues';
  import {
    type AssigneeCandidate,
    type Label,
    listRepositoryLabels,
    listRepositoryMilestones,
    type Milestone,
    searchAssigneeCandidates,
  } from '$lib/api/labels';
  import { fetchRepositoryMarkdownTemplate } from '$lib/repositories/markdown-template';
  import { authState } from '$lib/auth.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import MarkdownComposer from './MarkdownComposer.svelte';

  type Props = {
    repositoryId: string;
    issuesHref: string;
    canManage: boolean;
    onCancel?: () => void;
    onSaved?: () => void;
    submitting?: boolean;
  };

  let { repositoryId, issuesHref, canManage, onCancel, onSaved, submitting = $bindable(false) }: Props = $props();

  let title = $state('');
  let body = $state('');
  let template = $state<string>();
  let formError = $state('');
  let createdHref = $state('');
  let labels = $state<Label[]>([]);
  let milestones = $state<Milestone[]>([]);
  let labelsLoading = $state(true);
  let milestonesLoading = $state(true);
  let labelsError = $state(false);
  let milestonesError = $state(false);
  let retry = $state(0);
  let labelIds = $state<string[]>([]);
  let milestoneId = $state('');
  let assignees = $state<AssigneeCandidate[]>([]);
  let assigneeQuery = $state('');
  let assigneeResults = $state<AssigneeCandidate[]>([]);
  let assigneeStatus = $state('');
  let assigneeSearching = $state(false);
  let searchGeneration = 0;

  const writesEnabled = $derived(instanceInfo.repositoryWritesEnabled);
  const titleValid = $derived(title.trim().length > 0 && title.trim().length <= 255);
  const currentUser = $derived(authState.user?.id && authState.user?.username
    ? { id: authState.user.id, username: authState.user.username }
    : null);

  $effect(() => {
    if (!writesEnabled) return;
    const id = repositoryId;
    const abort = new AbortController();
    template = undefined;
    void fetchRepositoryMarkdownTemplate(id, 'issue', abort.signal).then((content) => {
      if (!abort.signal.aborted && id === repositoryId) template = content;
    }).catch(() => {
      // Templates are optional. Native storage outages must not prevent issues.
    });
    return () => abort.abort();
  });

  function applyTemplate() {
    if (template && !body && !submitting && !createdHref) body = template;
  }

  $effect(() => {
    if (!writesEnabled || !canManage) return;
    void retry;
    const id = repositoryId;
    let current = true;
    labelsLoading = true;
    milestonesLoading = true;
    labelsError = false;
    milestonesError = false;
    void listRepositoryLabels(id).then((items) => {
      if (current) labels = items;
    }).catch(() => {
      if (current) labelsError = true;
    }).finally(() => { if (current) labelsLoading = false; });
    void listRepositoryMilestones(id).then((items) => {
      if (current) milestones = items.filter((item) => item.state === 'open');
    }).catch(() => {
      if (current) milestonesError = true;
    }).finally(() => { if (current) milestonesLoading = false; });
    return () => { current = false; };
  });

  function changeAssigneeSearch(): void {
    searchGeneration++;
    assigneeResults = [];
    assigneeStatus = '';
    assigneeSearching = false;
  }

  async function findAssignees(): Promise<void> {
    const query = assigneeQuery.trim();
    if (!query || submitting) return;
    const generation = ++searchGeneration;
    assigneeSearching = true;
    assigneeStatus = '';
    assigneeResults = [];
    try {
      const result = await searchAssigneeCandidates(query);
      if (generation !== searchGeneration) return;
      assigneeResults = result.filter((candidate) => !assignees.some(({ id }) => id === candidate.id));
      if (!assigneeResults.length) assigneeStatus = 'No matching users.';
    } catch {
      if (generation === searchGeneration) assigneeStatus = 'Could not search users. Try again.';
    } finally {
      if (generation === searchGeneration) assigneeSearching = false;
    }
  }

  function addAssignee(candidate: AssigneeCandidate): void {
    if (assignees.length >= 100 || assignees.some(({ id }) => id === candidate.id)) return;
    assignees = [...assignees, candidate];
    assigneeQuery = '';
    changeAssigneeSearch();
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!writesEnabled || !titleValid || submitting || createdHref) return;
    submitting = true;
    formError = '';
    try {
      const issue = await createRepositoryIssue(repositoryId, {
        title: title.trim(),
        body,
        ...(canManage && labelIds.length ? { label_ids: labelIds } : {}),
        ...(canManage && milestoneId ? { milestone_id: milestoneId } : {}),
        ...(canManage && assignees.length ? { assignee_ids: assignees.map(({ id }) => id) } : {}),
      });
      createdHref = `${issuesHref}/${encodeURIComponent(issue.id)}`;
      await goto(createdHref);
      onSaved?.();
    } catch (cause: unknown) {
      formError = createdHref ? 'Issue created, but the page could not open.'
        : cause instanceof Error ? cause.message : 'Failed to create the issue. Try again.';
    } finally {
      submitting = false;
    }
  }
</script>

{#if writesEnabled}
<form onsubmit={submit}>
  <div class="fields" class:fields--metadata={canManage}>
    <div class="main-fields">
      <label class="field">
        <span>Title</span>
        <input type="text" bind:value={title} data-issue-title maxlength="255" required
          disabled={submitting} placeholder="Summarise the problem" />
      </label>
      {#if template}
        <button class="text-button template-action" type="button" disabled={submitting || !!body || !!createdHref} onclick={applyTemplate}
          title={body ? 'Clear the description before applying the template' : undefined}>Use issue template</button>
      {/if}
      <MarkdownComposer bind:value={body} label="Description"
        placeholder="Add context, steps to reproduce, or expected behaviour" disabled={submitting} />
    </div>
    {#if canManage}
      <aside aria-label="Issue details">
        <fieldset disabled={submitting}>
          <legend>Assignees</legend>
          {#if assignees.length}
            <ul class="chips" aria-label="Selected assignees">
              {#each assignees as assignee (assignee.id)}
                <li><button type="button" aria-label={`Remove ${assignee.username}`} onclick={() => {
                  assignees = assignees.filter(({ id }) => id !== assignee.id);
                }}>{assignee.username} ×</button></li>
              {/each}
            </ul>
          {/if}
          {#if currentUser && !assignees.some(({ id }) => id === currentUser?.id)}
            <button class="text-button" type="button" onclick={() => { if (currentUser) addAssignee(currentUser); }}>Assign yourself</button>
          {/if}
          <div class="search">
            <input type="search" aria-label="Find assignees by username" placeholder="Find a username"
              bind:value={assigneeQuery} oninput={changeAssigneeSearch}
              onkeydown={(event) => { if (event.key === 'Enter') { event.preventDefault(); void findAssignees(); } }} />
            <button type="button" disabled={!assigneeQuery.trim() || assigneeSearching} onclick={() => { void findAssignees(); }}>Find</button>
          </div>
          {#if assigneeSearching || assigneeStatus}<p role="status">{assigneeSearching ? 'Searching…' : assigneeStatus}</p>{/if}
          {#if assigneeResults.length}
            <ul class="chips" aria-label="Matching users">
              {#each assigneeResults as candidate (candidate.id)}
                <li><button type="button" onclick={() => addAssignee(candidate)}>{candidate.username}</button></li>
              {/each}
            </ul>
          {/if}
        </fieldset>
        <fieldset disabled={submitting || labelsLoading}>
          <legend>Labels</legend>
          {#if labelsLoading}<p>Loading labels…</p>
          {:else if labelsError}
            <button type="button" onclick={() => { retry++; }}>Retry loading labels</button>
          {:else if labels.length}
            <div class="label-options">
              {#each labels as label (label.id)}
                <label class="label-option">
                  <input type="checkbox" value={label.id} bind:group={labelIds} disabled={labelIds.length >= 100 && !labelIds.includes(label.id)} />
                  <span class="swatch" style:background={label.color}></span>{label.name}
                </label>
              {/each}
            </div>
          {:else}<p>No labels in this repository.</p>{/if}
        </fieldset>
        <fieldset disabled={submitting || milestonesLoading}>
          <legend>Milestone</legend>
          {#if milestonesLoading}<p>Loading milestones…</p>
          {:else if milestonesError}
            <button type="button" onclick={() => { retry++; }}>Retry loading milestones</button>
          {:else}
            <select aria-label="Milestone" bind:value={milestoneId}>
              <option value="">No milestone</option>
              {#each milestones as milestone (milestone.id)}
                <option value={milestone.id}>{milestone.title}</option>
              {/each}
            </select>
            {#if !milestones.length}<p>No open milestones in this repository.</p>{/if}
          {/if}
        </fieldset>
      </aside>
    {/if}
  </div>
  {#if formError}
    <p class="error" role="alert">{formError}{#if createdHref} <a href={createdHref}>Open the new issue</a>{/if}</p>
  {/if}
  <footer class:sticky={!!onCancel}>
    {#if onCancel}
      <button type="button" disabled={submitting} onclick={onCancel}>Cancel</button>
    {/if}
    <button class="primary" type="submit" disabled={submitting || !titleValid || !!createdHref}>
      {submitting ? 'Creating…' : 'Create issue'}
    </button>
  </footer>
</form>
{:else}
  <div class="draft">
    <p role="status">This instance is read-only. New issues cannot be created.</p>
    {#if title || body}
      <p>Your unsent draft is still here. You can copy it below.</p>
      <label class="field"><span>Title</span><input type="text" value={title} readonly /></label>
      <label class="field"><span>Description</span><textarea value={body} rows="4" readonly></textarea></label>
    {/if}
    {#if onCancel}<button type="button" disabled={submitting} class="draft-close" onclick={onCancel}>Close</button>{/if}
  </div>
{/if}

<style>
  form, .draft { display: grid; gap: var(--space-4); min-width: 0; }
  .fields { display: grid; gap: var(--space-5); min-width: 0; }
  .fields--metadata { grid-template-columns: minmax(0, 1fr) minmax(10rem, 26%); }
  .main-fields, .field { display: grid; align-content: start; min-width: 0; }
  .main-fields { gap: var(--space-4); }
  .field { gap: var(--space-2); font: 600 var(--type-meta) var(--font-ui); }
  aside { min-width: 0; }
  fieldset { min-width: 0; border: 0; margin: 0 0 var(--space-3); padding: 0 0 var(--space-3); border-bottom: var(--border-width) solid var(--color-line-1); }
  fieldset:last-child { border-bottom: 0; margin-bottom: 0; }
  legend { padding: 0; margin: 0 0 var(--space-2); color: var(--color-ink-1); font: 650 var(--type-meta) var(--font-ui); }
  p { margin: var(--space-1) 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  input:not([type="checkbox"]), select, button { box-sizing: border-box; min-width: 0; max-width: 100%; min-height: 36px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  input:not([type="checkbox"]), select { width: 100%; }
  button { cursor: pointer; }
  button:hover:not(:disabled) { border-color: var(--color-signal-1); }
  button:disabled { cursor: not-allowed; opacity: .55; }
  .template-action, .draft-close { justify-self: start; }
  .text-button { padding: 0; margin-bottom: var(--space-1); min-height: 28px; border: 0; background: transparent; color: var(--color-signal-1); font: var(--type-caption) var(--font-ui); }
  .text-button:hover { text-decoration: underline; }
  .search { display: flex; align-items: stretch; gap: var(--space-1); }
  .label-options { display: grid; gap: var(--space-2); overflow-y: auto; max-height: 10rem; }
  .label-option { display: flex; align-items: center; gap: var(--space-2); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); overflow-wrap: anywhere; }
  .label-option input { margin: 0; accent-color: var(--color-signal-1); }
  .swatch { width: .7rem; height: .7rem; flex: none; border-radius: var(--radius-pill); }
  .chips { display: flex; flex-wrap: wrap; gap: var(--space-1); margin: var(--space-1) 0; padding: 0; list-style: none; }
  .chips button { min-height: 28px; overflow-wrap: anywhere; font: var(--type-caption) var(--font-ui); }
  .error { color: var(--color-status-error); }
  footer { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--space-2); padding-top: var(--space-3); border-top: var(--border-width) solid var(--color-line-1); }
  .sticky { position: sticky; bottom: calc(-1 * var(--space-5)); z-index: 1; padding-bottom: var(--space-2); background: var(--color-surface-2); }
  .primary { border-color: var(--color-signal-1); color: var(--color-surface-1); background: var(--color-signal-1); font-weight: 650; }
  :is(button, input, select):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  @media (max-width: 640px) {
    .fields--metadata { grid-template-columns: minmax(0, 1fr); gap: var(--space-3); }
    .sticky { bottom: calc(-1 * var(--space-3)); }
  }
</style>
