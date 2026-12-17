<script lang="ts">
  import { onMount } from 'svelte';
  import { changeSubIssue, getIssueHierarchy, type IssueHierarchy, type RelatedIssue } from '$lib/api/issue-hierarchy';
  import { listRepositoryIssues } from '$lib/api/issues';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { instanceInfo } from '$lib/instance-info.svelte';

  let { repositoryId, issueId, issuesHref }: { repositoryId: string; issueId: string; issuesHref: string } = $props();
  const id = $props.id();
  let hierarchy = $state<IssueHierarchy>();
  let loading = $state(true);
  let error = $state('');
  let changeError = $state('');
  let notice = $state('');
  let saving = $state(false);
  const canEdit = $derived(hierarchy?.can_edit && instanceInfo.repositoryWritesEnabled);
  const scope = new AbortController();
  let searchRequest: AbortController | undefined;
  let dialog = $state<HTMLDialogElement>();
  let dialogOpen = $state(false);
  let opener: HTMLButtonElement | undefined;
  let mode = $state<'parent' | 'child'>('child');
  let query = $state('');
  let appliedQuery = $state('');
  let searching = $state(false);
  let searchError = $state('');
  let candidates = $state<RelatedIssue[]>([]);
  let page = $state(1);
  let totalPages = $state(0);
  let selected = $state('');
  const pickerTitle = $derived(mode === 'parent' ? 'Set parent issue' : 'Add sub-issue');

  function issueLabel(issue: RelatedIssue) {
    return issue.number ? `#${issue.number} ${issue.title}` : issue.title;
  }

  async function load() {
    loading = true;
    error = '';
    try {
      const result = await getIssueHierarchy(repositoryId, issueId, scope.signal);
      if (!scope.signal.aborted) hierarchy = result;
    } catch (cause) {
      if (!scope.signal.aborted) {
        hierarchy = undefined;
        error = isRequestAccessDenied(cause) ? 'Access to issue relationships was denied.' : 'Could not load issue relationships.';
      }
    } finally {
      if (!scope.signal.aborted) loading = false;
    }
  }

  onMount(() => {
    void load();
    return () => { scope.abort(); searchRequest?.abort(); };
  });

  async function search(nextPage: number) {
    searchRequest?.abort();
    const request = new AbortController();
    searchRequest = request;
    searching = true;
    searchError = '';
    candidates = [];
    selected = '';
    try {
      const result = await listRepositoryIssues(repositoryId, { q: appliedQuery, page: nextPage, perPage: 15 }, request.signal);
      if (!request.signal.aborted) {
        const alreadyAttached = new Set(hierarchy?.children.map(({ id }) => id));
        candidates = result.items.filter((row) => row.id !== issueId && (mode === 'parent' || !alreadyAttached.has(row.id)));
        page = result.page;
        totalPages = result.total_pages;
      }
    } catch (cause) {
      if (!request.signal.aborted) searchError = cause instanceof Error ? cause.message : 'Could not search issues.';
    } finally {
      if (!request.signal.aborted) searching = false;
    }
  }

  function open(next: typeof mode, event: MouseEvent) {
    if (!canEdit || !dialog || dialog.open || !(event.currentTarget instanceof HTMLButtonElement)) return;
    opener = event.currentTarget;
    mode = next;
    query = '';
    appliedQuery = '';
    changeError = '';
    dialog.showModal();
    dialogOpen = true;
    void search(1);
  }

  function onClose() {
    dialogOpen = false;
    searchRequest?.abort();
    if (opener?.isConnected) opener.focus();
    opener = undefined;
  }

  async function update(parent: string, child: string, attach: boolean) {
    if (!canEdit || saving) return;
    saving = true;
    changeError = '';
    notice = '';
    try {
      await changeSubIssue(repositoryId, parent, child, attach, scope.signal);
      if (scope.signal.aborted) return;
      dialog?.close();
      await load();
      notice = attach ? 'Issue linked.' : 'Issue unlinked.';
    } catch (cause) {
      if (scope.signal.aborted) return;
      changeError = cause instanceof Error ? cause.message : 'Could not update issue relationships.';
      if (isRequestAccessDenied(cause)) {
        dialog?.close();
        await load();
      }
    } finally {
      if (!scope.signal.aborted) saving = false;
    }
  }
</script>

{#snippet linkRow(issue: RelatedIssue, parent: boolean)}
  <a href={`${issuesHref}/${issue.id}`}>{issueLabel(issue)}</a>
  <span>{issue.state === 'closed' ? 'Closed' : 'Open'}</span>
  {#if canEdit}
    <button type="button" disabled={saving}
      aria-label={parent ? 'Remove parent issue' : `Remove sub-issue ${issueLabel(issue)}`}
      onclick={() => void (parent ? update(issue.id, issueId, false) : update(issueId, issue.id, false))}>
      Remove
    </button>
  {/if}
{/snippet}

<section class="issue-hierarchy" aria-labelledby={id + '-title'}>
  <h2 id={id + '-title'}>Issue relationships</h2>
  {#if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => void load()}>Retry</button>
  {:else if loading && !hierarchy}
    <p role="status">Loading issue relationships…</p>
  {:else if hierarchy}
    <div class="relation-header">
      <h3>Parent issue</h3>
      {#if canEdit && !hierarchy.parent}
        <button type="button" disabled={saving} onclick={(event) => open('parent', event)}>Set parent issue</button>
      {/if}
    </div>
    {#if hierarchy.parent}
      <div class="linked-issue">{@render linkRow(hierarchy.parent, true)}</div>
    {:else}
      <p>No parent issue.</p>
    {/if}
    <div class="relation-header">
      <h3>Sub-issues</h3>
      {#if canEdit && hierarchy.children.length < hierarchy.limit}
        <button type="button" disabled={saving} onclick={(event) => open('child', event)}>Add sub-issue</button>
      {/if}
    </div>
    {#if hierarchy.children.length}
      <ul aria-label="Sub-issues">
        {#each hierarchy.children as child (child.id)}
          <li class="linked-issue">{@render linkRow(child, false)}</li>
        {/each}
      </ul>
    {:else}
      <p>No sub-issues yet.</p>
    {/if}
    {#if canEdit && hierarchy.children.length >= hierarchy.limit}<p>This issue has reached the limit of {hierarchy.limit} sub-issues.</p>{/if}
  {/if}
  {#if changeError && !dialogOpen}<p role="alert">{changeError}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
</section>

<dialog bind:this={dialog} use:dismissOnBackdrop onclose={onClose} aria-labelledby={id + '-picker'}
  oncancel={(event) => { if (saving) event.preventDefault(); }}>
  <h2 id={id + '-picker'}>{pickerTitle}</h2>
  <p>Choose an existing issue in this repository. Linking it does not change its open or closed status.</p>
  <form class="issue-search" onsubmit={(event) => { event.preventDefault(); appliedQuery = query.trim(); void search(1); }}>
    <label for={id + '-search'}>Find an issue by title or description</label>
    <div class="actions">
      <input id={id + '-search'} type="search" maxlength="255" bind:value={query} disabled={saving} />
      <button type="submit" disabled={saving}>Search</button>
    </div>
  </form>
  {#if searching}<p role="status">Searching issues…</p>
  {:else if searchError}<p role="alert">{searchError}</p>
  {:else if candidates.length}
    <fieldset disabled={saving}>
      <legend>Choose an issue</legend>
      {#each candidates as candidate (candidate.id)}
        <label class="candidate">
          <input type="radio" name={id + '-candidate'} bind:group={selected} value={candidate.id} />
          <span>{issueLabel(candidate)}</span>
        </label>
      {/each}
    </fieldset>
  {:else}
    <p>No selectable issues on this page.</p>
  {/if}
  {#if !searching && !searchError && totalPages > 1}
    <nav class="actions" aria-label="Issue search results">
      <button type="button" disabled={saving || page <= 1} onclick={() => void search(page - 1)}>Previous results</button>
      <span>Page {page} of {totalPages}</span>
      <button type="button" disabled={saving || page >= totalPages} onclick={() => void search(page + 1)}>Next results</button>
    </nav>
  {/if}
  {#if changeError}<p role="alert">{changeError}</p>{/if}
  <div class="actions">
    <button type="button" disabled={saving} onclick={() => dialog?.close()}>Cancel</button>
    <button type="button" disabled={!canEdit || !selected || searching || saving}
      onclick={() => void (mode === 'parent' ? update(selected, issueId, true) : update(issueId, selected, true))}>
      {saving ? 'Saving…' : pickerTitle}
    </button>
  </div>
</dialog>

<style>
  .issue-hierarchy { display: grid; gap: var(--space-3); margin-block-start: var(--space-4); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); background: var(--color-surface-2); border-radius: var(--radius-panel); min-width: 0; }
  .issue-hierarchy :is(h2, h3, p), dialog :is(h2, p), ul { margin: 0; }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  h3 { font: 650 var(--type-body) var(--font-ui); }
  ul { list-style: none; display: grid; gap: var(--space-2); padding: 0; }
  a, p, .candidate span { overflow-wrap: anywhere; }
  a { color: var(--color-signal-1); min-width: 0; }
  .relation-header, .actions, .linked-issue { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .relation-header { justify-content: space-between; }
  .linked-issue > a { flex: 1 1 12rem; }
  .linked-issue > span { color: var(--color-ink-2); }
  button, input[type='search'] { padding: var(--space-2) var(--space-3); min-height: 38px; color: var(--color-ink-1); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
  button { cursor: pointer; }
  button:disabled { opacity: .55; cursor: default; }
  input[type='search'] { flex: 1 1 12rem; min-width: 0; }
  dialog { box-sizing: border-box; width: min(36rem, calc(100vw - 2rem)); max-height: calc(100dvh - 2rem); overflow: auto; overscroll-behavior: contain; padding: var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-2); color: var(--color-ink-1); }
  dialog[open], .issue-search, fieldset { display: grid; gap: var(--space-3); }
  dialog::backdrop { background: rgb(0 0 0 / 55%); }
  fieldset { margin: 0; padding: var(--space-2); min-width: 0; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); }
  .candidate { display: flex; align-items: baseline; gap: var(--space-2); min-width: 0; }
</style>
