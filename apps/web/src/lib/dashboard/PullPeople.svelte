<script lang="ts">
  import { findPullPeople, setPullPerson, type WorkPullDetail, type WorkPerson, type WorkPersonRole } from '$lib/api/work';

  const { pull, changed }: { pull: WorkPullDetail; changed: () => Promise<void> } = $props();

  let query = $state('');
  let candidates = $state<WorkPerson[]>([]);
  let candidate = $state('');
  let role = $state<WorkPersonRole>('reviewer');
  let busy = $state(false);
  let error = $state('');
  let note = $state('');

  async function find(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    note = '';
    try {
      candidates = await findPullPeople(pull.id, query.trim());
      candidate = candidates[0]?.id ?? '';
      if (!candidate) note = 'No repository participants match.';
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to find people.';
    } finally { busy = false; }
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
    {#if candidates.length}
      <div class="fields">
        <label>Person
          <select bind:value={candidate}>
            {#each candidates as person (person.id)}<option value={person.id}>{person.username}</option>{/each}
          </select>
        </label>
        <label>Action
          <select bind:value={role}>
            <option value="reviewer">Request a review</option>
            <option value="assignee">Assign pull request</option>
          </select>
        </label>
        <button type="button" disabled={busy || !candidate} onclick={() => { void update(candidate, role, true); }}>Save</button>
      </div>
    {/if}
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if note}<p role="status">{note}</p>{/if}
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
  input, select, button { max-width: 100%; padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
  button { cursor: pointer; }
</style>
