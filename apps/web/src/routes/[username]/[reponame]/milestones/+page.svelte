<script lang="ts">
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { tick } from 'svelte';
  import { page } from '$app/state';
  import {
    createRepositoryMilestone,
    deleteRepositoryMilestone,
    listRepositoryMilestones,
    type Milestone,
    type MilestoneState,
    updateRepositoryMilestone,
  } from '$lib/api/labels';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const issuePath = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}/issues`);

  type Filter = MilestoneState | 'all';
  type Sort = 'due-asc' | 'due-desc' | 'created-desc';
  type DialogMode = 'new' | 'edit' | 'delete';

  const tabs: { id: Filter; title: string }[] = [
    { id: 'open', title: 'Open' },
    { id: 'closed', title: 'Closed' },
    { id: 'all', title: 'All' },
  ];

  let repositoryId = $state('');
  let loading = $state(true);
  let loadError = $state('');
  let reload = $state(0);
  let milestones = $state<Milestone[]>([]);
  let showMilestones = $state(true);
  let canWrite = $state(false);
  let canAdmin = $state(false);
  let notice = $state('');
  let actionError = $state('');
  let busy = $state(false);
  let query = $state('');
  let filter = $state<Filter>('open');
  let sort = $state<Sort>('due-asc');

  let dialog = $state<HTMLDialogElement>();
  let mode = $state<DialogMode>('new');
  let selected = $state<Milestone | null>(null);
  let title = $state('');
  let description = $state('');
  let dueDate = $state('');
  let dialogError = $state('');

  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
  function formatDate(value: string): string {
    const timestamp = new Date(value);
    return Number.isNaN(timestamp.valueOf()) ? value : date.format(timestamp);
  }
  const expired = (milestone: Milestone) => milestone.state === 'open' && milestone.due_date !== null &&
    milestone.due_date.slice(0, 10) < new Date().toISOString().slice(0, 10);
  const byTitle = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });
  function compare(a: Milestone, b: Milestone, order: Sort): number {
    if (order === 'created-desc') return b.created_at.localeCompare(a.created_at) || byTitle.compare(a.title, b.title);
    if (a.due_date === null && b.due_date !== null) return 1;
    if (b.due_date === null && a.due_date !== null) return -1;
    const dueOrder = (a.due_date ?? '').localeCompare(b.due_date ?? '');
    return (order === 'due-asc' ? dueOrder : -dueOrder) || byTitle.compare(a.title, b.title);
  }
  const counts = $derived({
    open: milestones.filter((item) => item.state === 'open').length,
    closed: milestones.filter((item) => item.state === 'closed').length,
    all: milestones.length,
  });
  const visible = $derived(milestones.filter((item) =>
    (filter === 'all' || item.state === filter) && item.title.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()),
  ).toSorted((a, b) => compare(a, b, sort)));

  $effect(() => {
    const username = owner;
    const repository = slug;
    const auth = authState.status;
    repositoryId = '';
    milestones = [];
    canWrite = false;
    canAdmin = false;
    showMilestones = true;
    busy = false;
    notice = '';
    actionError = '';
    loadError = '';
    loading = true;
    if (!username || !repository || auth === 'loading') return;
    let current = true;
    void workspace.repository(username, repository).then(async (repo) => {
      if (!current) return;
      showMilestones = repo.issues_enabled;
      if (!repo.issues_enabled) {
        loading = false;
        return;
      }
      repositoryId = repo.id;
      const permissions = await workspace.permissions(repo.id).catch(() => null);
      if (!current || !permissions) return;
      canWrite = permissions.can_write;
      canAdmin = permissions.can_admin && !permissions.archived;
    }).catch((cause: unknown) => {
      if (!current) return;
      loadError = cause instanceof Error ? cause.message : 'Unable to open the repository.';
      loading = false;
    });
    return () => { current = false; };
  });

  $effect(() => {
    const id = repositoryId;
    void reload;
    if (!id) return;
    let current = true;
    loading = true;
    loadError = '';
    void listRepositoryMilestones(id).then((result) => {
      if (current) milestones = result;
    }).catch((cause: unknown) => {
      if (current) loadError = cause instanceof Error ? cause.message : 'Unable to load milestones.';
    }).finally(() => {
      if (current) loading = false;
    });
    return () => { current = false; };
  });

  async function openDialog(next: DialogMode, milestone: Milestone | null = null): Promise<void> {
    if (busy || (next === 'delete' ? !canAdmin : !canWrite)) return;
    mode = next;
    selected = milestone;
    title = milestone?.title ?? '';
    description = milestone?.description ?? '';
    dueDate = milestone?.due_date?.slice(0, 10) ?? '';
    dialogError = '';
    await tick();
    dialog?.showModal();
    dialog?.querySelector<HTMLElement>(next === 'delete' ? '[data-dialog-cancel]' : 'input')?.focus();
  }

  function replaceMilestone(updated: Milestone): void {
    milestones = milestones.map((item) => item.id === updated.id
      ? { ...updated, progress: updated.progress ?? item.progress }
      : item);
  }

  async function save(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    const id = repositoryId;
    const item = selected;
    if (!id || busy || (mode === 'delete' ? !canAdmin : !canWrite)) return;
    busy = true;
    dialogError = '';
    notice = '';
    actionError = '';
    try {
      if (mode === 'delete' && item) {
        await deleteRepositoryMilestone(id, item.id);
        if (id !== repositoryId) return;
        milestones = milestones.filter((milestone) => milestone.id !== item.id);
        notice = `Deleted “${item.title}”.`;
      } else {
        if (!title.trim()) return;
        const originalDate = item?.due_date ?? null;
        const input = {
          title,
          description,
          due_date: dueDate === originalDate?.slice(0, 10) ? originalDate : dueDate || null,
        };
        if (mode === 'edit' && item) {
          const updated = await updateRepositoryMilestone(id, item.id, { ...input, state: item.state });
          if (id !== repositoryId) return;
          replaceMilestone(updated);
          notice = `Updated “${updated.title}”.`;
        } else {
          const created = await createRepositoryMilestone(id, input);
          if (id !== repositoryId) return;
          milestones = [{ ...created, progress: { closed: 0, total: 0 } }, ...milestones];
          filter = 'open';
          query = '';
          notice = `Created “${created.title}”.`;
        }
      }
      reload += 1;
      dialog?.close();
    } catch (cause: unknown) {
      if (id === repositoryId) dialogError = cause instanceof Error ? cause.message : 'Unable to save the milestone.';
    } finally {
      if (id === repositoryId) busy = false;
    }
  }

  async function toggle(milestone: Milestone): Promise<void> {
    const id = repositoryId;
    if (!id || !canWrite || busy) return;
    busy = true;
    actionError = '';
    notice = '';
    const state = milestone.state === 'open' ? 'closed' : 'open';
    try {
      const updated = await updateRepositoryMilestone(id, milestone.id, {
        title: milestone.title,
        description: milestone.description,
        due_date: milestone.due_date,
        state,
      });
      if (id !== repositoryId) return;
      replaceMilestone(updated);
      notice = `${state === 'closed' ? 'Closed' : 'Reopened'} “${updated.title}”.`;
      reload += 1;
    } catch (cause: unknown) {
      if (id === repositoryId) actionError = cause instanceof Error ? cause.message : 'Unable to change the milestone state.';
    } finally {
      if (id === repositoryId) busy = false;
    }
  }

  function closeMenu(event: MouseEvent): void {
    if (event.currentTarget instanceof HTMLElement) {
      event.currentTarget.closest('details')?.removeAttribute('open');
    }
  }
</script>

<svelte:head><title>Milestones · {owner}/{slug} · SourceLab</title></svelte:head>

<section class="milestones" aria-labelledby="milestone-title">
  <header class="page-heading">
    <div>
      <h1 id="milestone-title">Milestones</h1>
      <p>Group related issues and track progress toward a release or due date.</p>
    </div>
    {#if canWrite}
      <button class="button button--primary" type="button" onclick={() => void openDialog('new')} disabled={busy}>
        <Icon name="plus" />
        New milestone
      </button>
    {/if}
  </header>

  {#if notice}<p class="notice" role="status">{notice}</p>{/if}
  {#if actionError}<p class="notice notice--error" role="alert">{actionError}</p>{/if}

  {#if !showMilestones}
    <p class="notice">Issues are disabled for this repository. Milestones are available when Issues is enabled.</p>
  {:else if !repositoryId}
    {#if loadError}
      <p class="notice notice--error" role="alert">{loadError}</p>
    {:else}
      <p class="notice" role="status">Loading milestones…</p>
    {/if}
  {:else}
    <div class="toolbar">
      <fieldset class="filters" aria-label="Milestone state">
        {#each tabs as tab (tab.id)}
          <button type="button" class:active={filter === tab.id} aria-pressed={filter === tab.id} onclick={() => { filter = tab.id; }}>
            {tab.title} <span class="count">{counts[tab.id]}</span>
          </button>
        {/each}
      </fieldset>
      <div class="controls">
        <input type="search" aria-label="Filter milestones by name" placeholder="Filter by name" bind:value={query} />
        <select aria-label="Sort milestones" bind:value={sort}>
          <option value="due-asc">Due date: earliest first</option>
          <option value="due-desc">Due date: latest first</option>
          <option value="created-desc">Newest first</option>
        </select>
      </div>
    </div>

    {#if loadError}
      <div class="notice notice--error">
        <p role="alert">{loadError}</p>
        <button type="button" class="button" onclick={() => { reload += 1; }}>Try again</button>
      </div>
    {/if}
    {#if loading && milestones.length === 0}
      <p class="notice" role="status">Loading milestones…</p>
    {:else if visible.length > 0}
      <div class="results" aria-busy={loading}>
        <div class="columns" aria-hidden="true">
          <span>Milestone</span><span>Dates</span><span>Issue progress</span><span></span>
        </div>
        <ul aria-label="Milestones">
          {#each visible as milestone (milestone.id)}
            <li class="row">
              <div class="identity">
                <a class="title" href={`${issuePath}?state=all&milestone=${encodeURIComponent(milestone.id)}`}>{milestone.title}</a>
                {#if milestone.state === 'closed'}<span class="badge">Closed</span>{/if}
                {#if expired(milestone)}<span class="badge badge--expired">Expired</span>{/if}
                {#if milestone.description}<p>{milestone.description}</p>{/if}
              </div>
              <div class="dates">
                {#if milestone.due_date}<span>Due <time datetime={milestone.due_date}>{formatDate(milestone.due_date)}</time></span>
                {:else}<span>No due date</span>{/if}
                {#if milestone.closed_at}
                  <span>Closed <time datetime={milestone.closed_at}>{formatDate(milestone.closed_at)}</time></span>
                {:else}
                  <span>Created <time datetime={milestone.created_at}>{formatDate(milestone.created_at)}</time></span>
                {/if}
              </div>
              <div class="progress">
                {#if milestone.progress && milestone.progress.total > 0}
                  <span>{milestone.progress.closed} of {milestone.progress.total} issues closed</span>
                  <progress aria-label={`Closed issues for ${milestone.title}`} value={milestone.progress.closed} max={milestone.progress.total}></progress>
                {:else if milestone.progress}
                  <span>No linked issues</span>
                {:else}
                  <span>Issue progress unavailable</span>
                {/if}
              </div>
              {#if canWrite || canAdmin}
                <details class="actions">
                  <summary aria-label={`Actions for ${milestone.title}`}><span aria-hidden="true">⋯</span></summary>
                  <div class="menu">
                    {#if canWrite}
                      <button type="button" disabled={busy} onclick={(event) => { closeMenu(event); void openDialog('edit', milestone); }}>Edit milestone</button>
                      <button type="button" disabled={busy} onclick={(event) => { closeMenu(event); void toggle(milestone); }}>
                        {milestone.state === 'open' ? 'Close milestone' : 'Reopen milestone'}
                      </button>
                    {/if}
                    {#if canAdmin}
                      <button type="button" class="danger" disabled={busy} onclick={(event) => { closeMenu(event); void openDialog('delete', milestone); }}>Delete milestone</button>
                    {/if}
                  </div>
                </details>
              {/if}
            </li>
          {/each}
        </ul>
      </div>
    {:else if !loadError}
      <div class="empty">
        <strong>{query.trim() ? 'No matching milestones' : filter === 'all' ? 'No milestones yet' : `No ${filter} milestones`}</strong>
        <p>{query.trim() ? 'Try a different milestone name or change the state filter.' : 'Milestones appear here once they match the selected state.'}</p>
      </div>
    {/if}
  {/if}
</section>

<dialog use:dismissOnBackdrop bind:this={dialog} aria-labelledby="milestone-dialog-title" oncancel={(event) => { if (busy) event.preventDefault(); }}>
  <form method="post" onsubmit={save}>
    <h2 id="milestone-dialog-title">{mode === 'delete' ? 'Delete milestone' : mode === 'edit' ? 'Edit milestone' : 'New milestone'}</h2>
    {#if mode === 'delete'}
      <p>Delete <strong>{selected?.title}</strong>? Its linked issues will remain, but will no longer belong to this milestone.</p>
    {:else}
      <label>Title <input type="text" required maxlength="255" bind:value={title} /></label>
      <label>Due date <input type="date" bind:value={dueDate} /></label>
      <label>Description <textarea rows="4" maxlength="4096" bind:value={description}></textarea></label>
    {/if}
    {#if dialogError}<p class="notice notice--error" role="alert">{dialogError}</p>{/if}
    <div class="dialog-actions">
      <button class="button" data-dialog-cancel type="button" onclick={() => dialog?.close()} disabled={busy}>Cancel</button>
      <button class="button" class:button--primary={mode !== 'delete'} class:button--danger={mode === 'delete'} type="submit" disabled={busy || (mode !== 'delete' && !title.trim())}>
        {busy ? 'Saving…' : mode === 'edit' ? 'Save milestone' : mode === 'delete' ? 'Delete milestone' : 'Create milestone'}
      </button>
    </div>
  </form>
</dialog>

<style>
  .milestones { padding-block: var(--space-4); }
  .page-heading { display: flex; justify-content: space-between; align-items: flex-start; flex-wrap: wrap; gap: var(--space-3); margin-bottom: var(--space-5); }
  h1, h2, p { margin: 0; }
  h1 { font: 650 var(--type-title) var(--font-ui); }
  h2 { font: 650 var(--type-heading) var(--font-ui); }
  p { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .page-heading p { margin-top: var(--space-1); }
  form input:not([type='checkbox']), form textarea, .button, .controls input, .controls select { border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); min-height: 40px; padding: var(--space-2) var(--space-3); }
  .button { display: inline-flex; align-items: center; gap: var(--space-2); font-weight: 650; cursor: pointer; }
  .button:hover:enabled { border-color: var(--color-signal-1); }
  .button:disabled { cursor: not-allowed; opacity: .65; }
  .button--primary { background: var(--color-signal-subtle); border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .button--danger { border-color: var(--color-status-error); color: var(--color-status-error); }
  .notice, .empty { border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-2); padding: var(--space-3); margin-bottom: var(--space-3); }
  .notice--error { border-color: var(--color-status-error); }
  .notice button { margin-top: var(--space-2); }
  .notice--error, .notice--error p { color: var(--color-status-error); }
  .empty { padding: var(--space-5); font: var(--type-body) var(--font-ui); }
  .empty p { margin-top: var(--space-1); }
  .toolbar { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: var(--space-2) var(--space-4); margin-bottom: var(--space-3); }
  .filters, .controls { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .filters { border: 0; padding: 0; margin: 0; min-width: 0; }
  .filters button { border: var(--border-width) solid transparent; border-radius: var(--radius-control); background: transparent; color: var(--color-ink-2); padding: var(--space-2) var(--space-3); cursor: pointer; font: 600 var(--type-body) var(--font-ui); }
  .filters button:hover { border-color: var(--color-line-2); }
  .filters .active { border-color: var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-selected); }
  .count { background: var(--color-surface-3); border-radius: var(--radius-pill); padding: 0 var(--space-1); margin-inline-start: var(--space-1); color: var(--color-ink-2); }
  .controls input { width: min(100%, 220px); }
  .results { background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); }
  .results ul { list-style: none; margin: 0; padding: 0; }
  .columns, .row { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr) minmax(0, 1fr) 2.5rem; gap: var(--space-3); align-items: start; padding: var(--space-3); }
  .columns { color: var(--color-ink-2); font: 650 var(--type-meta) var(--font-ui); border-bottom: var(--border-width) solid var(--color-line-2); }
  .row + .row { border-top: var(--border-width) solid var(--color-line-1); }
  .row > * { min-width: 0; }
  .title { color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); overflow-wrap: anywhere; text-decoration-color: var(--color-line-2); text-underline-offset: 3px; }
  .title:hover { color: var(--color-signal-1); }
  .identity p { margin-top: var(--space-1); white-space: pre-wrap; }
  .badge { display: inline-block; vertical-align: baseline; margin-inline-start: var(--space-1); color: var(--color-ink-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); padding: 0 var(--space-2); font: 650 var(--type-caption) var(--font-ui); }
  .badge--expired { color: var(--color-status-attention); }
  .dates, .progress { display: grid; gap: var(--space-1); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .progress progress { accent-color: var(--color-signal-1); width: 100%; max-width: 280px; height: var(--space-3); }
  .actions { position: relative; justify-self: end; }
  .actions summary { display: grid; place-items: center; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); min-height: 36px; min-width: 38px; background: var(--color-surface-3); color: var(--color-ink-1); cursor: pointer; font-size: 1.2rem; }
  .actions summary::-webkit-details-marker { display: none; }
  .menu { display: grid; z-index: var(--z-popover); position: absolute; inset-inline-end: 0; top: calc(100% + var(--space-1)); min-width: 155px; padding: var(--space-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-3); box-shadow: 0 4px 12px var(--glass-shadow); }
  .menu button { border: 0; background: transparent; color: var(--color-ink-1); padding: var(--space-2); text-align: start; cursor: pointer; font: var(--type-meta) var(--font-ui); }
  .menu button:hover { background: var(--color-surface-selected); }
  .menu .danger { color: var(--color-status-error); }
  dialog { width: min(520px, calc(100% - var(--space-5) * 2)); max-height: calc(100% - var(--space-5) * 2); padding: 0; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); color: var(--color-ink-1); }
  dialog::backdrop { background: var(--glass-scrim); backdrop-filter: blur(5px); }
  dialog form { display: grid; gap: var(--space-4); padding: var(--space-5); }
  dialog label { display: grid; gap: var(--space-1); font: 650 var(--type-meta) var(--font-ui); }
  form textarea { resize: vertical; }
  .dialog-actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: var(--space-2); }
  @media (max-width: 650px) {
    .columns { display: none; }
    .row { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) 2.5rem; gap: var(--space-2); }
    .identity { grid-column: 1 / 3; }
    .dates { grid-column: 1; grid-row: 2; }
    .progress { grid-column: 2 / 4; grid-row: 2; }
    .actions { grid-column: 3; grid-row: 1; }
  }
  @media (max-width: 415px) { .controls input { width: 100%; } }
</style>
