<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { changeSubIssue, getIssueHierarchy, type IssueHierarchy, type RelatedIssue } from '$lib/api/issue-hierarchy';
  import { changeIssueDependency, getIssueDependencies, type DependencyDirection, type IssueDependencies } from '$lib/api/issue-dependencies';
  import { changeIssueDuplicate, getIssueDuplicates, type IssueDuplicates } from '$lib/api/issue-duplicates';
  import { listRepositoryIssues } from '$lib/api/issues';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { instanceInfo } from '$lib/instance-info.svelte';

  let { repositoryId, issueId, issuesHref, duplicateCount = $bindable(0) }: {
    repositoryId: string; issueId: string; issuesHref: string; duplicateCount?: number;
  } = $props();
  const id = $props.id();
  type PickerMode = 'parent' | 'child' | 'canonical' | DependencyDirection;
  type Relation = PickerMode | 'duplicate';
  const dependencyGroups = [
    { direction: 'blocked_by', title: 'Blocked by', empty: 'No blocking issues.' },
    { direction: 'blocks', title: 'Blocks', empty: 'This issue does not block any issues.' },
  ] as const;
  const pickerTitles: Record<PickerMode, string> = {
    parent: 'Set parent issue',
    child: 'Add sub-issue',
    canonical: 'Mark as duplicate',
    blocked_by: 'Add blocking issue',
    blocks: 'Add blocked issue',
  };
  const isDependency = (relation: Relation): relation is DependencyDirection => relation === 'blocked_by' || relation === 'blocks';
  let hierarchy = $state<IssueHierarchy>();
  let dependencies = $state<IssueDependencies>();
  let duplicates = $state<IssueDuplicates>();
  let duplicatesLoading = $state(true);
  let duplicatesError = $state('');
  let duplicateHeading: HTMLHeadingElement;
  let duplicatesRequest: AbortController | undefined;
  let dependenciesLoading = $state(true);
  let dependenciesError = $state('');
  let loading = $state(true);
  let error = $state('');
  let changeError = $state('');
  let notice = $state('');
  let saving = $state(false);
  const canEditHierarchy = $derived(hierarchy?.can_edit && instanceInfo.repositoryWritesEnabled);
  const canEditDependencies = $derived(dependencies?.can_edit && instanceInfo.repositoryWritesEnabled);
  const canEditDuplicates = $derived(duplicates?.can_edit && instanceInfo.repositoryWritesEnabled);
  const isDuplicate = (relation: Relation) => relation === 'canonical' || relation === 'duplicate';
  const canEdit = (relation: Relation) => isDuplicate(relation)
    ? canEditDuplicates
    : isDependency(relation) ? canEditDependencies : canEditHierarchy;
  const scope = new AbortController();
  let searchRequest: AbortController | undefined;
  let dialog = $state<HTMLDialogElement>();
  let dialogOpen = $state(false);
  let opener: HTMLButtonElement | undefined;
  let mode = $state<PickerMode>('child');
  let query = $state('');
  let appliedQuery = $state('');
  let searching = $state(false);
  let searchError = $state('');
  let candidates = $state<RelatedIssue[]>([]);
  let page = $state(1);
  let totalPages = $state(0);
  let selected = $state('');
  const pickerTitle = $derived(pickerTitles[mode]);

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

  async function loadDependencies() {
    dependenciesLoading = true;
    dependenciesError = '';
    try {
      const result = await getIssueDependencies(repositoryId, issueId, scope.signal);
      if (!scope.signal.aborted) dependencies = result;
    } catch (cause) {
      if (!scope.signal.aborted) {
        dependencies = undefined;
        dependenciesError = isRequestAccessDenied(cause) ? 'Access to blocking dependencies was denied.' : 'Could not load blocking dependencies.';
      }
    } finally {
      if (!scope.signal.aborted) dependenciesLoading = false;
    }
  }

  async function loadDuplicates(nextPage = duplicates?.duplicates.page ?? 1): Promise<boolean> {
    duplicatesRequest?.abort();
    const request = new AbortController();
    duplicatesRequest = request;
    duplicatesLoading = true;
    duplicatesError = '';
    try {
      const result = await getIssueDuplicates(repositoryId, issueId, nextPage, request.signal);
      if (request.signal.aborted) return false;
      duplicateCount = result.duplicates.total;
      duplicates = result;
      return true;
    } catch (cause) {
      if (!request.signal.aborted) {
        duplicates = undefined;
        if (isRequestAccessDenied(cause)) duplicateCount = 0;
        duplicatesError = isRequestAccessDenied(cause) ? 'Access to duplicate links was denied.' : 'Could not load duplicate links.';
      }
      return false;
    } finally {
      if (!request.signal.aborted) duplicatesLoading = false;
    }
  }

  onMount(() => {
    duplicateCount = 0;
    void load();
    void loadDependencies();
    void loadDuplicates();
    return () => { scope.abort(); searchRequest?.abort(); duplicatesRequest?.abort(); };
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
      const number = mode === 'canonical' ? /^#([1-9][0-9]*)$/.exec(appliedQuery)?.[1] : undefined;
      const result = await listRepositoryIssues(repositoryId, {
        number, q: number ? undefined : appliedQuery, page: nextPage, perPage: 15,
      }, request.signal);
      if (!request.signal.aborted) {
        const attached = isDependency(mode) ? dependencies?.[mode] : mode === 'child' ? hierarchy?.children : undefined;
        const alreadyAttached = new Set(attached?.map(({ id }) => id));
        candidates = result.items.filter((row) => row.id !== issueId && !alreadyAttached.has(row.id));
        page = result.page;
        totalPages = result.total_pages;
      }
    } catch (cause) {
      if (!request.signal.aborted) searchError = cause instanceof Error ? cause.message : 'Could not search issues.';
    } finally {
      if (!request.signal.aborted) searching = false;
    }
  }

  function open(next: PickerMode, event: MouseEvent) {
    if (!canEdit(next) || !dialog || dialog.open || !(event.currentTarget instanceof HTMLButtonElement)) return;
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

  async function update(related: string, relation: Relation, attach: boolean) {
    if (!canEdit(relation) || saving) return;
    saving = true;
    changeError = '';
    notice = '';
    const relatedDuplicates = isDuplicate(relation);
    const reload = isDependency(relation) ? loadDependencies : load;
    try {
      if (relatedDuplicates) {
        const [duplicate, canonical] = relation === 'duplicate' ? [related, issueId] : [issueId, related];
        await changeIssueDuplicate(repositoryId, duplicate, canonical, attach, scope.signal);
      } else if (isDependency(relation)) {
        await changeIssueDependency(repositoryId, issueId, relation, related, attach, scope.signal);
      } else {
        const [parent, child] = relation === 'parent' ? [related, issueId] : [issueId, related];
        await changeSubIssue(repositoryId, parent, child, attach, scope.signal);
      }
      if (scope.signal.aborted) return;
      dialog?.close();
      if (relatedDuplicates) {
        const refreshed = await loadDuplicates();
        if (scope.signal.aborted) return;
        if (refreshed) notice = attach ? 'Issue marked as duplicate.' : 'Duplicate link removed.';
        else changeError = 'The link was updated, but the current duplicate links could not be reloaded. Retry to see the latest links.';
        await tick();
        duplicateHeading?.focus();
        return;
      }
      await reload();
      notice = isDependency(relation)
        ? attach ? 'Blocking dependency added.' : 'Blocking dependency removed.'
        : attach ? 'Issue linked.' : 'Issue unlinked.';
    } catch (cause) {
      if (scope.signal.aborted) return;
      changeError = cause instanceof Error ? cause.message : 'Could not update issue relationships.';
      if (isRequestAccessDenied(cause)) {
        dialog?.close();
        if (relatedDuplicates) await loadDuplicates();
        else await reload();
      }
    } finally {
      if (!scope.signal.aborted) saving = false;
    }
  }

  function removeLabel(issue: RelatedIssue, relation: Relation) {
    if (relation === 'parent') return 'Remove parent issue';
    if (relation === 'canonical') return 'Remove duplicate link';
    if (relation === 'duplicate') return `Remove duplicate link for ${issueLabel(issue)}`;
    const type = relation === 'child' ? 'sub-issue' : relation === 'blocked_by' ? 'blocking issue' : 'blocked issue';
    return `Remove ${type} ${issueLabel(issue)}`;
  }
</script>

{#snippet linkRow(issue: RelatedIssue, relation: Relation)}
  <a href={`${issuesHref}/${issue.id}`}>{issueLabel(issue)}</a>
  <span>{issue.state === 'closed' ? 'Closed' : 'Open'}</span>
  {#if canEdit(relation)}
    <button type="button" disabled={saving}
      aria-label={removeLabel(issue, relation)}
      onclick={() => void update(issue.id, relation, false)}>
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
      {#if canEditHierarchy && !hierarchy.parent}
        <button type="button" disabled={saving} onclick={(event) => open('parent', event)}>Set parent issue</button>
      {/if}
    </div>
    {#if hierarchy.parent}
      <div class="linked-issue">{@render linkRow(hierarchy.parent, 'parent')}</div>
    {:else}
      <p>No parent issue.</p>
    {/if}
    <div class="relation-header">
      <h3>Sub-issues</h3>
      {#if canEditHierarchy && hierarchy.children.length < hierarchy.limit}
        <button type="button" disabled={saving} onclick={(event) => open('child', event)}>Add sub-issue</button>
      {/if}
    </div>
    {#if hierarchy.children.length}
      <ul aria-label="Sub-issues">
        {#each hierarchy.children as child (child.id)}
          <li class="linked-issue">{@render linkRow(child, 'child')}</li>
        {/each}
      </ul>
    {:else}
      <p>No sub-issues yet.</p>
    {/if}
    {#if canEditHierarchy && hierarchy.children.length >= hierarchy.limit}<p>This issue has reached the limit of {hierarchy.limit} sub-issues.</p>{/if}
  {/if}
  <section class="relationship-group" aria-labelledby={id + '-dependencies'}>
    <h3 id={id + '-dependencies'}>Blocking dependencies</h3>
    {#if dependenciesError}
      <p role="alert">{dependenciesError}</p>
      <button type="button" onclick={() => void loadDependencies()}>Retry dependencies</button>
    {:else if dependenciesLoading && !dependencies}
      <p role="status">Loading blocking dependencies…</p>
    {:else if dependencies}
      {#each dependencyGroups as group (group.direction)}
        <div class="relation-header">
          <h4>{group.title}</h4>
          {#if canEditDependencies && dependencies[group.direction].length < dependencies.limit}
            <button type="button" disabled={saving} onclick={(event) => open(group.direction, event)}>{pickerTitles[group.direction]}</button>
          {/if}
        </div>
        {#if dependencies[group.direction].length}
          <ul aria-label={group.title}>
            {#each dependencies[group.direction] as related (related.id)}
              <li class="linked-issue">{@render linkRow(related, group.direction)}</li>
            {/each}
          </ul>
        {:else}
          <p>{group.empty}</p>
        {/if}
        {#if canEditDependencies && dependencies[group.direction].length >= dependencies.limit}
          <p>Limit reached: {dependencies.limit} in this direction.</p>
        {/if}
      {/each}
    {/if}
  </section>
  <section id="issue-duplicates" class="relationship-group" aria-labelledby={id + '-duplicates'}>
    <div class="relation-header">
      <h3 id={id + '-duplicates'} bind:this={duplicateHeading} tabindex="-1">Duplicates</h3>
      {#if canEditDuplicates && !duplicates?.canonical && !duplicateCount}
        <button type="button" disabled={saving || duplicatesLoading} onclick={(event) => open('canonical', event)}>Mark as duplicate</button>
      {/if}
    </div>
    {#if duplicatesError}
      <p role="alert">{duplicatesError}</p>
      <button type="button" onclick={() => void loadDuplicates()}>Retry duplicate links</button>
    {:else if duplicatesLoading && !duplicates}
      <p role="status">Loading duplicate links…</p>
    {:else if duplicates}
      {#if duplicates.canonical}
        <div class="linked-issue">
          <strong>Duplicate of</strong>
          {@render linkRow(duplicates.canonical, 'canonical')}
        </div>
      {:else if duplicateCount}
        <p>{duplicateCount} {duplicateCount === 1 ? 'issue marks this as its canonical issue.' : 'issues mark this as their canonical issue.'}</p>
        <ul aria-label="Issues marked as duplicates" aria-busy={duplicatesLoading}>
          {#each duplicates.duplicates.items as duplicate (duplicate.id)}
            <li class="linked-issue">{@render linkRow(duplicate, 'duplicate')}</li>
          {/each}
        </ul>
        {#if duplicates.duplicates.total_pages > 1}
          <nav class="actions" aria-label="Duplicate links pages">
            <button type="button" disabled={saving || duplicatesLoading || duplicates.duplicates.page <= 1}
              onclick={() => void loadDuplicates((duplicates?.duplicates.page ?? 1) - 1)}>Previous duplicate links</button>
            <span>Page {duplicates.duplicates.page} of {duplicates.duplicates.total_pages}</span>
            <button type="button" disabled={saving || duplicatesLoading || duplicates.duplicates.page >= duplicates.duplicates.total_pages}
              onclick={() => void loadDuplicates((duplicates?.duplicates.page ?? 1) + 1)}>Next duplicate links</button>
          </nav>
        {/if}
      {:else}
        <p>No duplicate links.</p>
      {/if}
    {/if}
  </section>
  {#if changeError && !dialogOpen}<p role="alert">{changeError}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
</section>

<dialog bind:this={dialog} use:dismissOnBackdrop onclose={onClose} aria-labelledby={id + '-picker'}
  oncancel={(event) => { if (saving) event.preventDefault(); }}>
  <h2 id={id + '-picker'}>{pickerTitle}</h2>
  <p>Choose an existing issue in this repository. Linking it does not change its open or closed status.</p>
  <form class="issue-search" onsubmit={(event) => { event.preventDefault(); appliedQuery = query.trim(); void search(1); }}>
    <label for={id + '-search'}>{mode === 'canonical' ? 'Find an issue by #number, title or description' : 'Find an issue by title or description'}</label>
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
    <button type="button" disabled={!canEdit(mode) || !selected || searching || saving}
      onclick={() => void update(selected, mode, true)}>
      {saving ? 'Saving…' : pickerTitle}
    </button>
  </div>
</dialog>

<style>
  .issue-hierarchy { display: grid; gap: var(--space-3); margin-block-start: var(--space-4); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); background: var(--color-surface-2); border-radius: var(--radius-panel); min-width: 0; }
  .issue-hierarchy :is(h2, h3, h4, p), dialog :is(h2, p), ul { margin: 0; }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  h3, h4 { font: 650 var(--type-body) var(--font-ui); }
  .relationship-group { display: grid; gap: var(--space-3); border-block-start: var(--border-width) solid var(--color-line-1); padding-block-start: var(--space-3); min-width: 0; }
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
