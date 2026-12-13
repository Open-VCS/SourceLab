<script lang="ts">
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { tick, untrack } from 'svelte';
  import { createRepositoryMilestone, type MilestoneState, updateRepositoryMilestone } from '$lib/api/labels';
  import { fetchWorkDirectory, type WorkDirectoryEntry } from '$lib/api/work';
  import Icon from '$lib/components/Icon.svelte';
  import WorkIcon from './WorkIcon.svelte';

  type Filter = MilestoneState | 'all';
  type Editor = { repositoryId: string; repository: string; original?: WorkDirectoryEntry };

  const states: ReadonlyArray<{ key: Filter; label: string }> = [
    { key: 'open', label: 'Open' }, { key: 'closed', label: 'Closed' }, { key: 'all', label: 'All' },
  ];

  let filter = $state<Filter>('open');
  let query = $state('');
  let items = $state<WorkDirectoryEntry[]>([]);
  let counts = $state<Partial<Record<Filter, number>>>({});
  let next = $state<number | null>(null);
  let loading = $state(true);
  let failure = $state('');
  let generation = 0;

  let repositories = $state<WorkDirectoryEntry[]>([]);
  let chosenRepo = $state('');
  let reposNext = $state<number | null>(null);
  let reposLoading = $state(true);
  let reposError = $state('');
  let activeEditor = $state<Editor>();
  let editor = $state<HTMLDialogElement>();
  let title = $state('');
  let description = $state('');
  let due = $state('');
  let mutation = $state('');
  let mutationError = $state('');
  let notice = $state('');

  async function load(state: Filter, q: string, epoch: number, offset = 0): Promise<void> {
    loading = true;
    failure = '';
    try {
      const response = await fetchWorkDirectory('milestones', '', offset, { state, q });
      if (epoch !== generation) return;
      const seen = new Set(items.map((row) => row.id));
      items = offset ? [...items, ...response.items.filter((row) => !seen.has(row.id))] : response.items;
      next = response.next_offset;
      counts = response.counts ?? {};
    } catch {
      if (epoch === generation) failure = 'Could not load milestones.';
    } finally {
      if (epoch === generation) loading = false;
    }
  }

  $effect(() => {
    const state = filter;
    const q = query.trim();
    const epoch = ++generation;
    const debounce = q ? 220 : 0;
    loading = true;
    items = [];
    counts = {};
    next = null;
    const timer = setTimeout(() => { void load(state, q, epoch); }, debounce);
    return () => { clearTimeout(timer); generation++; };
  });

  async function loadRepositories(offset = 0): Promise<void> {
    reposLoading = true;
    reposError = '';
    try {
      const response = await fetchWorkDirectory('milestone_repositories', '', offset);
      const seen = new Set(repositories.map((row) => row.id));
      repositories = offset ? [...repositories, ...response.items.filter((row) => !seen.has(row.id))] : response.items;
      reposNext = response.next_offset;
    } catch {
      reposError = 'Could not load repositories where you can create a milestone.';
    } finally {
      reposLoading = false;
    }
  }

  $effect(() => { untrack(() => { void loadRepositories(); }); });

  function shortenedDate(value?: string | null): string {
    const date = value?.slice(0, 10) ?? '';
    return /^\d{4}-\d{2}-\d{2}$/.test(date) ? date : '';
  }

  function displayDate(value: string): string {
    return new Date(`${value}T12:00:00`).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
  }

  function pastDue(value: string): boolean {
    return new Date(`${value}T23:59:59.999`).getTime() < Date.now();
  }

  const repositoryId = (repo: WorkDirectoryEntry): string => repo.repository_id ?? repo.id;

  async function showEditor(target: Editor): Promise<void> {
    if (mutation) return;
    mutationError = '';
    notice = '';
    title = target.original?.title ?? '';
    description = target.original?.description ?? '';
    due = shortenedDate(target.original?.due_date);
    activeEditor = target;
    await tick();
    editor?.showModal();
  }

  function startCreation(): void {
    const selected = repositories.find((repo) => repositoryId(repo) === chosenRepo);
    if (selected) void showEditor({ repositoryId: chosenRepo, repository: selected.context || selected.title });
  }

  function finishEditor(): void {
    editor?.close();
  }

  async function save(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    const draft = activeEditor;
    if (!draft || mutation || !title.trim()) return;
    mutation = 'save';
    mutationError = '';
    try {
      if (draft.original) {
        await updateRepositoryMilestone(draft.repositoryId, draft.original.id, {
          title, description, due_date: due || null, state: draft.original.state === 'closed' ? 'closed' : 'open',
        });
        notice = 'Milestone updated.';
        void load(filter, query.trim(), ++generation);
      } else {
        await createRepositoryMilestone(draft.repositoryId, { title, description, due_date: due || null });
        notice = 'Milestone created.';
        if (filter !== 'open' || query) { filter = 'open'; query = ''; }
        else void load(filter, '', ++generation);
      }
      finishEditor();
    } catch (cause) {
      mutationError = cause instanceof Error ? cause.message : 'Unable to save this milestone.';
    } finally {
      mutation = '';
    }
  }

  async function toggleState(row: WorkDirectoryEntry): Promise<void> {
    if (mutation || !row.repository_id || !row.can_manage) return;
    const state = row.state === 'closed' ? 'open' : 'closed';
    mutation = row.id;
    mutationError = '';
    notice = '';
    try {
      await updateRepositoryMilestone(row.repository_id, row.id, {
        title: row.title, description: row.description, due_date: shortenedDate(row.due_date) || null, state,
      });
      notice = state === 'open' ? 'Milestone reopened.' : 'Milestone closed.';
      void load(filter, query.trim(), ++generation);
    } catch (cause) {
      mutationError = cause instanceof Error ? cause.message : 'Unable to change the milestone state.';
    } finally {
      mutation = '';
    }
  }

  function closeActions(event: MouseEvent): void {
    if (event.currentTarget instanceof HTMLElement) {
      const details = event.currentTarget.closest('details');
      if (details) details.open = false;
    }
  }
</script>

<section class="milestones" aria-labelledby="milestones-title">
  <div class="top">
    <div><h1 id="milestones-title">Milestones</h1><p>Track progress across your accessible repositories.</p></div>
    {#if repositories.length}
      <div class="new-milestone">
        <label class="visually-hidden" for="milestone-repository">Repository to create milestone</label>
        <select id="milestone-repository" bind:value={chosenRepo}>
          <option value="">Select a repository</option>
          {#each repositories as repo (repo.id)}
            <option value={repositoryId(repo)}>{repo.context || repo.title}</option>
          {/each}
        </select>
        <button class="primary" type="button" disabled={!chosenRepo || Boolean(mutation)} onclick={startCreation}>
          <Icon name="plus" /> New milestone
        </button>
        {#if reposNext !== null && !reposError}<button type="button" disabled={reposLoading} onclick={() => void loadRepositories(reposNext ?? 0)}>More repositories</button>{/if}
      </div>
    {/if}
  </div>

  {#if reposError}
    <div class="notice error" role="alert"><p>{reposError}</p><button type="button" onclick={() => void loadRepositories(reposNext ?? 0)}>Retry repositories</button></div>
  {/if}

  <div class="toolbar">
    <fieldset aria-label="Milestone status">
      {#each states as state (state.key)}
        <button type="button" class="filter" aria-pressed={filter === state.key} onclick={() => filter = state.key}>
          {state.label}
          {#if counts[state.key] !== undefined}<span>{counts[state.key]}</span>{/if}
        </button>
      {/each}
    </fieldset>
    <label class="filter-text">
      <span class="visually-hidden">Filter by milestone name</span>
      <Icon name="search" />
      <input type="search" bind:value={query} maxlength="255" placeholder="Filter by milestone name" />
    </label>
  </div>

  {#if notice}<p class="notice" role="status">{notice}</p>{/if}
  {#if mutationError && !activeEditor}<p class="notice error" role="alert">{mutationError}</p>{/if}

  <div aria-busy={loading}>
    {#if items.length}
      <ul class="rows" aria-label="Milestones">
        {#each items as row (row.id)}
          {@const date = shortenedDate(row.due_date)}
          {@const expired = Boolean(date && row.state === 'open' && pastDue(date))}
          {@const total = row.issues_total}
          {@const completed = row.issues_closed}
          {@const percent = total && completed !== undefined ? Math.min(100, Math.round(completed * 100 / total)) : 0}
          <li class="row">
            <div class="identity">
              <a href={row.href} title="View linked issues">{row.title}</a>
              <span><WorkIcon kind="repository" />{row.context}</span>
            </div>
            <div class="deadline">
              {#if date}<time datetime={date}>{displayDate(date)}</time>{:else}<span>No due date</span>{/if}
              {#if expired}<span class="pill expired">Expired</span>
              {:else if row.state === 'closed'}<span class="pill">Closed</span>{/if}
            </div>
            <div class="progress">
              {#if total !== undefined && completed !== undefined}
                <span>{completed}/{total} complete</span>
                <progress aria-label={`Issue completion for ${row.title}`} max={100} value={percent}></progress>
                <span>{percent}%</span>
              {:else}
                <span>Progress unavailable</span>
              {/if}
            </div>
            <div class="actions">
              {#if row.can_manage && row.repository_id}
                {@const id = row.repository_id}
                <details>
                  <summary aria-label={`Actions for ${row.title}`} title={`Actions for ${row.title}`}>⋮</summary>
                  <div class="action-sheet overlay-glass">
                    <button type="button" disabled={Boolean(mutation)} onclick={(event) => { closeActions(event); void showEditor({ repositoryId: id, repository: row.context, original: row }); }}>Edit milestone</button>
                    <button type="button" disabled={Boolean(mutation)} onclick={(event) => { closeActions(event); void toggleState(row); }}>{row.state === 'closed' ? 'Reopen' : 'Close'} milestone</button>
                  </div>
                </details>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {:else if !loading && !failure}
      <p class="notice empty">
        {query.trim() ? 'No milestones match that name.'
          : filter === 'all' ? 'No milestones in your accessible repositories.'
          : `No ${filter} milestones in your accessible repositories.`}
      </p>
    {/if}
    {#if loading}<p class="notice" role="status">Loading milestones…</p>
    {:else if failure}<div class="notice error" role="alert"><p>{failure}</p><button type="button" onclick={() => void load(filter, query.trim(), generation, next ?? 0)}>Retry milestones</button></div>
    {:else if next !== null}<button type="button" class="more" onclick={() => void load(filter, query.trim(), generation, next ?? 0)}>Load more milestones</button>{/if}
  </div>
</section>

<dialog use:dismissOnBackdrop bind:this={editor} aria-labelledby="milestone-editor-title"
  oncancel={(event) => { if (mutation) event.preventDefault(); }} onclose={() => { activeEditor = undefined; mutationError = ''; }}>
  {#if activeEditor}
    <form onsubmit={save}>
      <h2 id="milestone-editor-title">{activeEditor.original ? 'Edit milestone' : 'Create milestone'}</h2>
      <p>{activeEditor.repository}</p>
      <label>Title <input type="text" bind:value={title} maxlength="255" required /></label>
      <label>Description <textarea bind:value={description} maxlength="4096" rows="3"></textarea></label>
      <label>Due date <input type="date" bind:value={due} /></label>
      {#if mutationError}<p class="error" role="alert">{mutationError}</p>{/if}
      <div class="form-actions">
        <button type="button" disabled={Boolean(mutation)} onclick={finishEditor}>Cancel</button>
        <button type="submit" class="primary" disabled={!title.trim() || Boolean(mutation)}>
          {mutation ? 'Saving…' : activeEditor.original ? 'Save changes' : 'Create milestone'}
        </button>
      </div>
    </form>
  {/if}
</dialog>

<style>
  .milestones { min-width: 0; }
  .top, .toolbar, .new-milestone { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .top, .toolbar { justify-content: space-between; }
  .top { margin-block: var(--space-4) var(--space-5); }
  h1 { margin: 0; font: 650 var(--type-heading) var(--font-ui); letter-spacing: -.028em; }
  form h2, form p { margin: 0; }
  .top p { margin: var(--space-1) 0 0; font: var(--type-caption) var(--font-ui); color: var(--color-ink-2); }
  .new-milestone { min-width: 0; }
  .toolbar { border-bottom: var(--border-width) solid var(--color-line-2); }
  fieldset { display: flex; min-width: 0; gap: var(--space-1); margin: 0; padding: 0; border: 0; }
  button, select, input, textarea { max-width: 100%; min-height: 34px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  button { display: inline-flex; align-items: center; justify-content: center; gap: var(--space-1); cursor: pointer; }
  button:not(:disabled):hover, summary:hover { background: var(--color-surface-3); }
  button:disabled { opacity: .6; cursor: not-allowed; }
  .primary { font-weight: 650; border-color: var(--color-signal-1); background: var(--color-surface-selected); color: var(--color-signal-1); }
  .filter { border-color: transparent; border-radius: var(--radius-control) var(--radius-control) 0 0; border-bottom-width: 2px; background: transparent; }
  .filter[aria-pressed="true"] { border-bottom-color: var(--color-signal-1); color: var(--color-signal-1); font-weight: 650; }
  .filter span { min-width: 1.5em; padding-inline: 3px; border-radius: var(--radius-pill); background: var(--color-surface-3); color: var(--color-ink-2); text-align: center; }
  .filter-text { display: flex; align-items: center; gap: var(--space-1); padding-inline: var(--space-2); margin-bottom: var(--space-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-2); }
  .filter-text input { width: 13rem; min-width: 0; padding-inline-start: 0; border: 0; background: transparent; }
  .rows { list-style: none; margin: 0; padding: 0; }
  .row { display: grid; grid-template-columns: minmax(0, 1fr) minmax(112px, 170px) minmax(142px, 195px) 28px; align-items: center; gap: var(--space-3); min-height: 44px; padding: var(--space-1) var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); }
  .identity, .deadline, .progress { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-2); min-width: 0; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .identity a { color: var(--color-ink-1); overflow-wrap: anywhere; text-decoration: none; font: 650 var(--type-meta) var(--font-ui); }
  .identity a:hover { color: var(--color-signal-1); text-decoration: underline; }
  .identity span { display: inline-flex; align-items: center; gap: var(--space-1); overflow-wrap: anywhere; min-width: 0; }
  .deadline, .progress { white-space: nowrap; }
  .pill { padding: 2px 5px; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); background: var(--color-surface-3); }
  .expired { color: var(--color-status-attention); }
  progress { width: min(4.4rem, 35%); height: 7px; accent-color: var(--color-signal-1); }
  details { position: relative; }
  summary { display: grid; place-items: center; width: 28px; height: 32px; border-radius: var(--radius-control); cursor: pointer; font-weight: 700; }
  summary::-webkit-details-marker { display: none; }
  .action-sheet { position: absolute; right: 0; top: 100%; z-index: var(--z-popover); display: grid; padding: var(--space-1); min-width: 9.5rem; }
  .action-sheet button { justify-content: start; border-color: transparent; white-space: nowrap; background: transparent; }
  .more, .notice { margin-block: var(--space-3); }
  .notice { color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .empty { text-align: center; padding-block: var(--space-6); }
  .error { color: var(--color-status-error); }
  dialog { width: min(420px, calc(100vw - var(--space-6))); max-height: calc(100dvh - var(--space-6)); border: var(--border-width) solid var(--color-line-2); padding: var(--space-4); border-radius: var(--radius-panel); color: var(--color-ink-1); background: var(--color-surface-2); }
  dialog::backdrop { background: var(--glass-scrim); backdrop-filter: blur(3px); }
  form { display: grid; gap: var(--space-2); }
  form h2 { font: 650 var(--type-subheading) var(--font-ui); }
  form label { display: grid; gap: var(--space-1); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .form-actions { display: flex; flex-wrap: wrap; justify-content: end; gap: var(--space-2); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  @media (max-width: 640px) {
    .toolbar, .top { align-items: flex-start; }
    .row { grid-template-columns: minmax(100px, 1fr) minmax(125px, 1fr) 28px; gap: var(--space-1) var(--space-2); padding-block: var(--space-2); }
    .identity { grid-column: 1 / 3; }
    .actions { grid-area: 1 / 3; }
    .deadline { grid-area: 2 / 1; white-space: normal; }
    .progress { grid-area: 2 / 2 / 3 / 4; }
  }
  @media (max-width: 370px) {
    .row { grid-template-columns: minmax(0, 1fr) 28px; }
    .identity { grid-area: 1 / 1; }
    .actions { grid-area: 1 / 2; }
    .deadline { grid-area: 2 / 1 / 3 / 3; }
    .progress { grid-area: 3 / 1 / 4 / 3; }
    .new-milestone { width: 100%; }
  }
</style>
