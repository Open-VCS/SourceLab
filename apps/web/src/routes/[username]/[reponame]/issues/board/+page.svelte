<script lang="ts">
  import { page } from '$app/state';
  import IssueBoardColumns from '$lib/components/IssueBoardColumns.svelte';
  import { tick } from 'svelte';
  import { boardLanes as lanes, changeIssueBoard, getIssueBoard, type BoardLane, type BoardOperation, type IssueBoard } from '$lib/api/issue-board';
  import { listRepositoryIssues, type Issue } from '$lib/api/issues';
  import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  const workspace = useRepositoryWorkspace();
  initialiseAuth();
  const user = $derived(page.params.username ?? '');
  const name = $derived(page.params.reponame ?? '');
  const issuesHref = $derived(`/${encodeURIComponent(user)}/${encodeURIComponent(name)}/issues`);
  let repo = $state('');
  let board = $state<IssueBoard>();
  let loading = $state(true);
  let saving = $state(false);
  let error = $state('');
  let status = $state('');
  let query = $state('');
  let performedQuery = $state('');
  let resultsPage = $state(1);
  let resultPages = $state(0);
  let candidates = $state<Issue[]>([]);
  let searched = $state(false);
  let searching = $state(false);
  let search = $state<HTMLInputElement>();
  let boardTitle = $state<HTMLHeadingElement>();
  let errorNotice = $state<HTMLParagraphElement>();
  let reloadButton = $state<HTMLButtonElement>();
  let chosen = $state('');
  let destination = $state<BoardLane>('todo');
  let generation = 0;
  let searchGeneration = 0;
  const canEdit = $derived(board?.can_edit === true && instanceInfo.repositoryWritesEnabled);
  const alreadyAdded = $derived(new Set(board?.cards.map((card) => card.issue_id)));
  const options = $derived(candidates.filter((issue) => !alreadyAdded.has(issue.id)));

  async function load(owner: string, slug: string) {
    const request = ++generation;
    searchGeneration++;
    error = '';
    status = '';
    board = undefined;
    repo = '';
    chosen = '';
    candidates = [];
    resultPages = 0;
    searched = false;
    searching = false;
    saving = false;
    loading = true;
    try {
      const repository = await workspace.repository(owner, slug);
      const result = await getIssueBoard(repository.id);
      if (generation === request) {
        board = result;
        repo = repository.id;
      }
    } catch (cause) {
      if (generation === request) error = cause instanceof Error ? cause.message : 'Could not load the issue board.';
    } finally {
      if (generation === request) loading = false;
    }
  }

  $effect(() => {
    if (user && name && authState.status) void load(user, name);
    return () => { generation++; searchGeneration++; };
  });

  async function findIssues(event: SubmitEvent) {
    event.preventDefault();
    performedQuery = query.trim();
    await searchIssues(1);
  }

  async function searchIssues(next: number) {
    const request = ++searchGeneration;
    searching = true;
    chosen = '';
    searched = false;
    candidates = [];
    error = '';
    try {
      const result = await listRepositoryIssues(repo, { q: performedQuery, page: next, perPage: 30 });
      if (request === searchGeneration) {
        candidates = result.items;
        resultsPage = result.page;
        resultPages = result.total_pages;
        searched = true;
      }
    } catch (cause) {
      if (request === searchGeneration) error = cause instanceof Error ? cause.message : 'Could not search issues.';
    } finally {
      if (request === searchGeneration) searching = false;
    }
  }

  function cannotReadBoard(cause: unknown): boolean {
    // The private-board endpoint also masks lost view access as not found.
    return isRequestAccessDenied(cause) || (cause instanceof RequestStatusError && cause.status === 404);
  }

  function canRestoreFocus(origin: Element | null): boolean {
    return document.activeElement === document.body || document.activeElement === origin;
  }

  async function refreshBoard(repositoryId: string, request: number, scope: 'snapshot' | 'capabilities') {
    try {
      const current = await getIssueBoard(repositoryId);
      if (request !== generation || !board) return;
      if (scope === 'capabilities') {
        // A rejected mutation does not silently adopt another board revision.
        const { can_edit, enabled, archived } = current;
        board = { ...board, can_edit, enabled, archived };
      } else {
        board = current;
        if (current.cards.some((card) => card.issue_id === chosen)) chosen = '';
        status = 'Board reloaded.';
      }
    } catch (cause) {
      if (request !== generation) return;
      if (cannotReadBoard(cause)) {
        board = undefined;
        searchGeneration++;
        searching = false;
        candidates = [];
        chosen = '';
        error = 'This issue board is no longer available to you.';
      } else if (scope === 'snapshot') {
        error = cause instanceof Error ? cause.message : 'Could not reload the issue board.';
      }
      // A transient verification failure must not infer a role or discard the draft.
    }
  }

  async function reloadBoard() {
    if (!board || saving) return;
    const request = generation;
    const origin = document.activeElement;
    saving = true;
    error = '';
    status = '';
    await refreshBoard(repo, request, 'snapshot');
    if (request !== generation) return;
    saving = false;
    await tick();
    if (request !== generation || !canRestoreFocus(origin)) return;
    (error ? reloadButton ?? errorNotice : boardTitle)?.focus();
  }

  async function apply(operation: BoardOperation, id: string, lane?: BoardLane) {
    if (!board || !canEdit || saving) return;
    const request = generation;
    const repositoryId = repo;
    const origin = document.activeElement;
    let failed = false;
    let conflict = false;
    saving = true;
    error = '';
    status = '';
    try {
      const result = await changeIssueBoard(repositoryId, { revision: board.revision, operation, issue_id: id, ...(lane ? { lane } : {}) });
      if (request !== generation) return;
      board = result;
      if (operation === 'add') chosen = '';
      status = operation === 'remove' ? 'Card removed from the board.' : 'Board saved.';
      await tick();
      if (request !== generation) return;
      if (operation === 'remove') search?.focus();
      else document.getElementById(`board-card-${id}`)?.focus();
    } catch (cause) {
      if (request !== generation) return;
      failed = true;
      conflict = cause instanceof RequestStatusError && cause.status === 409;
      error = cause instanceof Error ? cause.message : 'Could not save this board change.';
      if (cannotReadBoard(cause)) {
        // Bring the original denial into view while the read-only request is pending.
        await tick();
        if (request !== generation) return;
        if (canRestoreFocus(origin)) errorNotice?.focus();
        await refreshBoard(repositoryId, request, 'capabilities');
      }
    } finally {
      if (request === generation) saving = false;
    }
    if (failed && request === generation) {
      await tick();
      if (request === generation && canRestoreFocus(origin)) {
        (conflict ? reloadButton ?? errorNotice : errorNotice)?.focus();
      }
    }
  }
</script>

<svelte:head><title>Issue board · SourceLab</title></svelte:head>

<section class="board" aria-labelledby="issue-board-title">
  <header>
    <a href={issuesHref}>Back to issues</a>
    <h1 id="issue-board-title" tabindex="-1" bind:this={boardTitle}>Issue board</h1>
    <p>Organise existing issues. Moving a card does not open or close its issue.</p>
  </header>
  {#if status}<p role="status">{status}</p>{/if}
  {#if error}<p id="issue-board-error" role="alert" tabindex="-1" bind:this={errorNotice}>{error}</p>{/if}
  {#if loading}
    <p role="status">Loading issue board…</p>
  {:else if !board}
    <button type="button" onclick={() => load(user, name)}>Retry</button>
  {:else if !board.enabled}
    <p>Issues are disabled for this repository.</p>
  {:else}
    {#if board.archived}
      <p>This repository is archived. The board is read-only.</p>
    {:else if instanceInfo.readOnly}
      <p>This instance is read-only. You can still view the board.</p>
    {:else if !board.can_edit}
      <p>Repository writers can add and move cards. You have read-only access.</p>
    {/if}
    {#if error}
      <button type="button" bind:this={reloadButton} aria-describedby="issue-board-error" disabled={saving} onclick={() => void reloadBoard()}>
        Reload board
      </button>
    {/if}
    {#if canEdit}
      <section class="add" aria-label="Add existing issue">
        <h2>Add an existing issue</h2>
        <p>{board.cards.length} of {board.limit} cards used.</p>
        {#if board.cards.length < board.limit}
          <form onsubmit={findIssues}>
            <label>Find an issue <input bind:this={search} bind:value={query} type="search" maxlength="160" placeholder="Title or text" /></label>
            <button type="submit" disabled={searching || saving}>{searching ? 'Searching…' : 'Search issues'}</button>
          </form>
          {#if searched && options.length}
            <div class="actions">
              <label>Issue to add
                <select bind:value={chosen}>
                  <option value="">Choose an issue</option>
                  {#each options as issue (issue.id)}
                    <option value={issue.id}>{issue.title} ({issue.state})</option>
                  {/each}
                </select>
              </label>
              <label>Add to
                <select bind:value={destination}>
                  {#each lanes as lane (lane.id)}<option value={lane.id}>{lane.title}</option>{/each}
                </select>
              </label>
              <button type="button" disabled={!chosen || saving} onclick={() => apply('add', chosen, destination)}>Add card</button>
            </div>
          {:else if searched}
            <p role="status">No matching issues are available to add. Try another search.</p>
          {/if}
          {#if searched && resultPages > 1}
            <nav class="actions" aria-label="Issue search pages">
              <button type="button" disabled={resultsPage <= 1 || saving} onclick={() => searchIssues(resultsPage - 1)}>Previous results</button>
              <span>Page {resultsPage} of {resultPages}</span>
              <button type="button" disabled={resultsPage >= resultPages || saving} onclick={() => searchIssues(resultsPage + 1)}>Next results</button>
            </nav>
          {/if}
        {:else}
          <p>Remove a card to add another issue.</p>
        {/if}
      </section>
    {/if}
    <IssueBoardColumns cards={board.cards} busy={saving} issueHref={(card) => `${issuesHref}/${card.issue_id}`}>
      {#snippet actions(card, index, count)}
                {#if canEdit}
                  <div class="actions">
                    <label>Move to
                      <select aria-label={`Move ${card.title} to column`} value={card.lane} disabled={saving}
                        onchange={(event) => {
                          const next = event.currentTarget.value as BoardLane;
                          event.currentTarget.value = card.lane;
                          if (next !== card.lane) void apply('move', card.issue_id, next);
                        }}>
                        {#each lanes as option (option.id)}<option value={option.id}>{option.title}</option>{/each}
                      </select>
                    </label>
                    <button type="button" aria-label={`Move ${card.title} earlier`} disabled={saving || !index} onclick={() => apply('up', card.issue_id)}>Up</button>
                    <button type="button" aria-label={`Move ${card.title} later`} disabled={saving || index === count - 1} onclick={() => apply('down', card.issue_id)}>Down</button>
                    <button type="button" aria-label={`Remove ${card.title} from board`} disabled={saving} onclick={() => apply('remove', card.issue_id)}>Remove</button>
                  </div>
                {/if}
      {/snippet}
    </IssueBoardColumns>
  {/if}
</section>

<style>
  .board, header, .add { min-width: 0; display: grid; gap: var(--space-2); }
  .board { padding: var(--space-4); gap: var(--space-4); color: var(--color-ink-1); }
  h1, h2, p { margin: 0; }
  h1 { font: 650 var(--type-display) var(--font-ui); }
  h2 { font: 650 var(--type-body) var(--font-ui); }
  p { color: var(--color-ink-2); }
  p[role='alert'] { color: var(--color-status-error); }
  .add { padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  header a { color: var(--color-signal-1); width: fit-content; max-width: 100%; }
  form, .actions { display: flex; flex-wrap: wrap; align-items: end; gap: var(--space-2); min-width: 0; }
  label { display: grid; gap: var(--space-1); min-width: 0; max-width: 100%; font: var(--type-caption) var(--font-ui); }
  input, select, button { box-sizing: border-box; min-width: 0; min-height: 40px; max-width: 100%; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: var(--type-meta) var(--font-ui); }
  button { width: fit-content; cursor: pointer; }
  button:disabled { opacity: .55; cursor: not-allowed; }
  :is(a, input, select, button):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
</style>
