<script lang="ts">
  import { tick } from 'svelte';
  import { findPinnedCodeOwners, findPullPeople, requestCodeOwnerReviews, setPullPerson, type WorkPullDetail, type WorkPerson, type WorkPersonRole } from '$lib/api/work';

  import { instanceInfo } from '$lib/instance-info.svelte';

  const { pull, changed }: { pull: WorkPullDetail; changed: () => Promise<void> } = $props();

  let query = $state('');
  let candidates = $state<WorkPerson[]>([]);
  let candidate = $state('');
  let role = $state<WorkPersonRole>('reviewer');
  let selectedOwners = $state<string[]>([]);
  let findOwnersButton = $state<HTMLButtonElement>();
  let busy = $state(false);
  let error = $state('');
  let note = $state('');
  let suggestions = $state<{ key: string; base: string; head: string }>();
  const comparisonKey = $derived(`${pull.id}:${pull.base_revision ?? ''}:${pull.head_revision ?? ''}`);
  const currentSuggestions = $derived(suggestions?.key === comparisonKey);


  async function find(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    const id = pull.id;
    busy = true;
    error = '';
    note = '';
    try {
      suggestions = undefined;
      selectedOwners = [];
      candidates = [];
      candidate = '';
      const found = await findPullPeople(id, query.trim());
      if (pull.id !== id || !pull.can_manage_people) return;
      candidates = found;
      candidate = candidates[0]?.id ?? '';
      if (!candidate) note = 'No repository participants match.';
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to find people.';
    } finally { busy = false; }
  }

  async function findCodeOwners() {
    const { id, base_revision: base, head_revision: head } = pull;
    if (busy || !base || !head) return;
    const requestKey = comparisonKey;
    busy = true;
    error = '';
    note = '';
    candidates = [];
    candidate = '';
    selectedOwners = [];
    suggestions = { key: requestKey, base, head };
    try {
      const result = await findPinnedCodeOwners(id, base, head);
      if (requestKey !== comparisonKey || !pull.can_manage_people) return;
      candidates = result.users;
      if (!result.configured) note = 'No root CODEOWNERS file exists at the reviewed target revision.';
      else if (!candidates.length) note = 'No new eligible Code Owners were found for these changes. Existing review requests are listed above.';
    } catch (cause: unknown) {
      if (requestKey === comparisonKey) error = cause instanceof Error ? cause.message : 'Unable to find code owners.';
    } finally { busy = false; }
  }

  async function requestSelectedOwners(event: SubmitEvent) {
    event.preventDefault();
    const pin = suggestions;
    if (!pin || !currentSuggestions || !pull.can_manage_people || instanceInfo.readOnly || busy || !selectedOwners.length) return;
    busy = true;
    error = '';
    note = '';
    const sent = [...selectedOwners];
    const submitter = event.submitter;
    try {
      const added = await requestCodeOwnerReviews(pull.id, pin, sent);
      if (comparisonKey !== pin.key) return;
      candidates = candidates.filter(({ id }) => !sent.includes(id));
      selectedOwners = [];
      note = added > 0 ? `Requested ${added} Code Owner ${added === 1 ? 'review' : 'reviews'}.` : 'These Code Owner reviews were already requested.';
      try {
        await changed();
      } catch {
        error = 'The requests were saved, but the reviewer list could not be refreshed. Reload to see them.';
      }
    } catch (cause: unknown) {
      if (comparisonKey === pin.key) error = cause instanceof Error ? cause.message : 'Unable to request Code Owner reviews.';
    } finally {
      busy = false;
      await tick();
      if (comparisonKey === pin.key && document.activeElement === document.body) {
        if (submitter instanceof HTMLButtonElement && submitter.isConnected && !submitter.disabled) submitter.focus();
        else findOwnersButton?.focus();
      }
    }
  }

  async function update(target: string, kind: WorkPersonRole, enable: boolean) {
    busy = true;
    error = '';
    note = '';
    try {
      await setPullPerson(pull.id, kind, target, enable);
      await changed();
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to save the assignment.';
    } finally { busy = false; }
  }
</script>

<section aria-labelledby="pull-people">
  <h2 id="pull-people">People</h2>
  {#each [{label: 'Assignees', kind: 'assignee' as const, people: pull.assignees}, {label: 'Reviewer assignments', kind: 'reviewer' as const, people: pull.reviewers}] as group (group.kind)}
    <h3>{group.label}</h3>
    {#if group.people.length}
      <ul>
        {#each group.people as person (person.id)}
          <li>
            <span>{person.username}{group.kind === 'reviewer' && person.pending !== undefined ? (person.pending ? ' · Review pending' : ' · Reviewed') : ''}</span>
            {#if pull.can_manage_people}<button type="button" aria-label={`Remove ${person.username} as ${group.kind}`} disabled={busy} onclick={() => { void update(person.id, group.kind, false); }}>Remove</button>{/if}
          </li>
        {/each}
      </ul>
    {:else}<p>None</p>{/if}
  {/each}

  {#if pull.can_manage_people}
    <form onsubmit={find}>
      <label for="pull-person-search">Find a repository participant</label>
      <div class="fields">
        <input id="pull-person-search" type="search" bind:value={query} maxlength="80" required />
        <button type="submit" disabled={busy}>Find</button>
      </div>
    </form>
    {#if pull.base_revision && pull.head_revision}
      <button type="button" bind:this={findOwnersButton} disabled={busy} onclick={() => { void findCodeOwners(); }}>Find code owners</button>
    {/if}
    {#if suggestions && !currentSuggestions}
      <p role="status">The reviewed revisions changed. Find Code Owners again.</p>
    {:else if suggestions && candidates.length}
      <form onsubmit={requestSelectedOwners}>
        <fieldset disabled={busy || instanceInfo.readOnly} aria-describedby="code-owner-routing-help">
          <legend>Suggested Code Owners</legend>
          <p id="code-owner-routing-help">{instanceInfo.readOnly ? 'Review requests cannot be changed in read-only mode.' : 'Select owners from the reviewed target revision to request reviews.'}</p>
          {#each candidates as owner (owner.id)}
            <label class="owner-option"><input type="checkbox" value={owner.id} bind:group={selectedOwners} /> {owner.username}</label>
          {/each}
          <button type="submit" disabled={selectedOwners.length === 0}>Request selected reviews</button>
        </fieldset>
      </form>
    {:else if !suggestions && candidates.length}
      <div class="fields">
        <label>
          <span id={`pull-person-label-${pull.id}`}>Person</span>
          <select aria-labelledby={`pull-person-label-${pull.id}`} bind:value={candidate}>
            {#each candidates as person (person.id)}<option value={person.id}>{person.username}</option>{/each}
          </select>
        </label>
        <label>
          <span id={`pull-action-label-${pull.id}`}>Action</span>
          <select aria-labelledby={`pull-action-label-${pull.id}`} bind:value={role}>
            <option value="reviewer">Request a review</option>
            <option value="assignee">Assign pull request</option>
          </select>
        </label>
        <button type="button" disabled={busy || !candidate} onclick={() => { void update(candidate, role, true); }}>Save</button>
      </div>
    {/if}
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if note && (!suggestions || currentSuggestions)}<p role="status">{note}</p>{/if}
</section>

<style>
  section { margin-block: var(--space-4); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  h2, h3, p { margin: 0 0 var(--space-2); }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  h3, label { font: 600 var(--type-meta) var(--font-ui); }
  p, li { color: var(--color-ink-2); }
  ul { padding: 0; list-style: none; }
  li, .fields { display: flex; align-items: end; flex-wrap: wrap; gap: var(--space-2); margin-block: var(--space-2); }
  label { display: grid; gap: var(--space-1); }
  fieldset { border: 0; min-width: 0; padding: 0; margin: var(--space-3) 0; }
  legend { padding: 0; margin-bottom: var(--space-2); font: 600 var(--type-meta) var(--font-ui); }
  .owner-option { display: flex; align-items: center; gap: var(--space-2); margin-block: var(--space-2); overflow-wrap: anywhere; }
  input, select, button { max-width: 100%; padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
  button { cursor: pointer; }
</style>
