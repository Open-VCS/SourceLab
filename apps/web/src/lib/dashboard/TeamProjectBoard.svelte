<script lang="ts">
  import { untrack } from 'svelte';
  import IssueBoardColumns from '$lib/components/IssueBoardColumns.svelte';
  import { authState } from '$lib/auth.svelte';
  import { instanceInfo, refreshInstanceInfo } from '$lib/instance-info.svelte';
  import { boardLanes, editTeamProjectBoard, getTeamProjectBoard, searchTeamProjectIssues, type BoardLane, type TeamProjectBoard, type TeamProjectIssue } from '$lib/api/issue-board';

  let { teamId }: { teamId: string } = $props();
  let board = $state<TeamProjectBoard>();
  let loading = $state(true);
  let busy = $state(false);
  let error = $state('');
  let status = $state('');
  let query = $state('');
  let results = $state<TeamProjectIssue[]>([]);
  let selected = $state('');
  let destination = $state<BoardLane>('todo');
  let epoch = 0;
  const canEdit = $derived(Boolean(board?.can_edit && instanceInfo.receivedPolicy && instanceInfo.repositoryWritesEnabled));

  async function load() {
    const ticket = ++epoch;
    loading = true;
    busy = false;
    board = undefined;
    results = [];
    selected = '';
    status = '';
    error = '';
    try {
      const next = await getTeamProjectBoard(teamId);
      if (ticket === epoch) board = next;
    } catch (cause) {
      if (ticket === epoch) error = cause instanceof Error ? cause.message : 'Could not load the project board.';
    } finally {
      if (ticket === epoch) loading = false;
    }
  }

  $effect(() => {
    if (authState.user?.id && teamId) untrack(() => void load());
    else {
      board = undefined;
      results = [];
      loading = false;
    }
    return () => { epoch++; };
  });

  async function find(event: SubmitEvent) {
    event.preventDefault();
    if (!canEdit || busy || !query.trim()) return;
    const ticket = epoch;
    busy = true;
    selected = '';
    results = [];
    error = '';
    status = '';
    try {
      const found = await searchTeamProjectIssues(teamId, query.trim());
      if (ticket !== epoch) return;
      results = found;
      if (!found.length) status = 'No matching issues are available to add.';
    } catch (cause) {
      if (ticket === epoch) error = cause instanceof Error ? cause.message : 'Could not search issues.';
    } finally {
      if (ticket === epoch) busy = false;
    }
  }

  async function edit(operation: 'add' | 'move' | 'remove' | 'remove_unavailable', issue?: string, lane?: BoardLane) {
    if (!board || !canEdit || busy || (!issue && operation !== 'remove_unavailable')) return;
    const ticket = epoch;
    busy = true;
    error = '';
    status = '';
    try {
      const next = await editTeamProjectBoard(teamId, { revision: board.revision, operation, issue_id: issue, ...(lane ? { lane } : {}) });
      if (ticket !== epoch) return;
      board = next;
      results = results.filter((candidate) => candidate.issue_id !== issue);
      selected = '';
      status = 'Project board updated.';
    } catch (cause) {
      if (ticket !== epoch) return;
      const detail = cause instanceof Error ? cause.message : 'Could not update the project board.';
      await load();
      if (ticket + 1 === epoch) error = detail;
    } finally {
      if (ticket === epoch) busy = false;
    }
  }
</script>

<section aria-label="Team project board">
  <header>
    <h2>Team project board</h2>
    <p>Plan work across this team's repositories. Moving a card doesn't change its issue or repository board.</p>
  </header>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if status}<p role="status">{status}</p>{/if}
  {#if loading}
    <p role="status">Loading team project board…</p>
  {:else if !board}
    <button type="button" onclick={() => void load()}>Retry</button>
  {:else}
    {#if board.can_edit}
      <p>{board.cards.length + board.unavailable} of {board.limit} cards used.</p>
      {#if board.unavailable > 0}
        <p>Unavailable cards still count toward the limit.</p>
      {/if}
      {#if !canEdit}
        {#if instanceInfo.readOnly}
          <p>This instance is read-only. You can browse project cards, but cannot change them.</p>
        {:else if !instanceInfo.ready}
          <p role="status">Checking instance policy…</p>
        {:else}
          <p>Could not verify whether this instance allows changes.</p>
          <button type="button" onclick={() => void refreshInstanceInfo()}>Retry instance policy</button>
        {/if}
      {/if}
    {/if}
    {#if canEdit}
      {#if board.unavailable > 0}
        <p>Removing unavailable cards won't delete their issues.</p>
        <button type="button" disabled={busy} onclick={() => void edit('remove_unavailable')}>Remove unavailable cards</button>
      {/if}
      <form class="actions" onsubmit={find}>
        <label>Find a team issue <input type="search" bind:value={query} maxlength="160" required /></label>
        <button type="submit" disabled={busy || board.cards.length + board.unavailable >= board.limit}>Search issues</button>
      </form>
      {#if results.length}
        <div class="actions">
          <label>Issue to add
            <select bind:value={selected}>
              <option value="">Choose an issue</option>
              {#each results as issue (issue.issue_id)}
                <option value={issue.issue_id}>{issue.repository_slug}: {issue.title}</option>
              {/each}
            </select>
          </label>
          <label>Add to
            <select bind:value={destination}>
              {#each boardLanes as lane (lane.id)}<option value={lane.id}>{lane.title}</option>{/each}
            </select>
          </label>
          <button type="button" disabled={busy || !selected} onclick={() => void edit('add', selected, destination)}>Add card</button>
        </div>
      {/if}
    {/if}
    <IssueBoardColumns cards={board.cards} {busy}
      issueHref={(card) => `/${encodeURIComponent(card.repository_owner)}/${encodeURIComponent(card.repository_slug)}/issues/${card.issue_id}`}
      repositoryLabel={(card) => `${card.repository_owner}/${card.repository_slug}`}>
      {#snippet actions(card)}
        {#if canEdit}
          <div class="actions">
            <label>Move to
              <select value={card.lane} aria-label={`Move ${card.title} to column`} disabled={busy}
                onchange={(event) => {
                  const next = event.currentTarget.value as BoardLane;
                  event.currentTarget.value = card.lane;
                  if (next !== card.lane) void edit('move', card.issue_id, next);
                }}>
                {#each boardLanes as lane (lane.id)}<option value={lane.id}>{lane.title}</option>{/each}
              </select>
            </label>
            <button type="button" aria-label={`Remove ${card.title} from project board`} disabled={busy}
              onclick={() => void edit('remove', card.issue_id)}>Remove</button>
          </div>
        {/if}
      {/snippet}
    </IssueBoardColumns>
  {/if}
</section>
<style>
  section, header { display: grid; gap: var(--space-3); min-width: 0; }
  h2, p { margin: 0; }
  p { color: var(--color-ink-2); }
  p[role='alert'] { color: var(--color-status-error); }
  .actions { display: flex; flex-wrap: wrap; align-items: end; gap: var(--space-2); min-width: 0; }
  label { display: grid; gap: var(--space-1); min-width: 0; max-width: 100%; font: var(--type-caption) var(--font-ui); }
  input, select, button { box-sizing: border-box; min-width: 0; min-height: 40px; max-width: 100%; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: var(--type-meta) var(--font-ui); }
  button { width: fit-content; cursor: pointer; }
  button:disabled { opacity: .55; cursor: not-allowed; }
</style>
