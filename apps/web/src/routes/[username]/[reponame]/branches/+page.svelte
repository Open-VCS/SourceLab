<script lang="ts">
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { fetchBranchActions, type BranchActions } from '$lib/api/branch-actions';
  import BranchRowActions from './BranchRowActions.svelte';
  import { goto, replaceState } from '$app/navigation';
  import { page } from '$app/state';
  import { fetchBranchCatalog, fetchBranchTip, publishRepositoryBranch, type BranchTip, type RepositoryBranch } from '$lib/api/lore';
  import type { Repository } from '$lib/api/repos';
  import type { RepositoryPermissions } from '$lib/api/settings';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import Icon from '$lib/components/Icon.svelte';

  import { branchActivity, branchAge, branchName, newBranchPullHref, branchViews, detailBatchSize, filterBranches, overviewSize, type BranchView } from '$lib/repositories/branches';

  import { publicCodeBranch } from '$lib/repositories/public-code';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();

  const labels = { overview: 'Overview', active: 'Active', stale: 'Stale', all: 'All' };
  const username = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const repoHref = $derived(`/${encodeURIComponent(username)}/${encodeURIComponent(slug)}`);
  const requestedView = $derived(page.url.searchParams.get('view'));
  const view = $derived(branchViews.find((item) => item === requestedView) ?? 'overview');
  const query = $derived(page.url.searchParams.get('q') ?? '');
  // The accessible view can include caller-specific native metadata and
  // branch actions; a guest cannot opt out of the public catalog.
  const accessible = $derived(authState.isAuthenticated && page.url.searchParams.get('scope') === 'accessible');
  let search = $state('');
  $effect(() => { search = query; });
  let repo = $state<Repository | null>(null);
  let permissions = $state<RepositoryPermissions | null>(null);
  let branches = $state<RepositoryBranch[]>([]);
  let defaultID = $state('');
  let canPublish = $state(false);
  let sharedView = $state(false);
  const hasPublicView = $derived(!!publicCodeBranch(repo, undefined, undefined));
  const canLoadDetails = $derived(authState.isAuthenticated && !sharedView);
  let loading = $state(true);
  let loadError = $state('');
  let reload = $state(0);
  let actions = $state<Record<string, BranchActions>>({});
  let tips = $state<Record<string, BranchTip>>({});
  let attempted = $state<string[]>([]);
  let fetching = $state(false);
  let abort: AbortController | undefined;
  const now = Date.now();
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
  const defaultBranch = $derived(branches.find((branch) => branch.id === defaultID));
  const matching = $derived(filterBranches(branches, query).sort((a, b) => Number(b.id === defaultID) - Number(a.id === defaultID) || branchActivity(b, tips[b.id]) - branchActivity(a, tips[a.id]) || branchName(a).localeCompare(branchName(b))));
  const active = $derived(matching.filter((branch) => branchAge(branch, tips[branch.id], defaultID, now) === 'active'));
  const stale = $derived(matching.filter((branch) => branchAge(branch, tips[branch.id], defaultID, now) === 'stale'));
  const unknown = $derived(matching.filter((branch) => branchAge(branch, tips[branch.id], defaultID, now) === 'unknown'));
  const unattempted = $derived(matching.filter((branch) => !attempted.includes(branch.id)));
  const writable = $derived(permissions?.can_write === true && !repo?.archived && repo?.provisioning_state === 'active');
  const canPull = $derived(writable && repo?.pulls_enabled && defaultBranch);
  let copied = $state('');
  let notice = $state('');
  let createDialog = $state<HTMLDialogElement>();
  let nameInput = $state<HTMLInputElement>();
  let newName = $state('');
  let source = $state('');
  let createError = $state('');
  let creating = $state(false);
  let shown = $state(30);
  $effect(() => { void view; void query; shown = 30; });

  function viewHref(next: BranchView, filter = query, useAccessible = accessible): string {
    const params = new URLSearchParams();
    if (next !== 'overview') params.set('view', next);
    if (useAccessible) params.set('scope', 'accessible');
    if (filter) params.set('q', filter);
    return `${repoHref}/branches${params.size ? `?${params}` : ''}`;
  }

  function browseHref(branch: RepositoryBranch): string {
    // Public rows describe the live branch. Do not hand a guest an explicitly
    // historical URL that needs a separate native permission/read path.
    const params = new URLSearchParams({ branch: branch.id });
    if (!sharedView) params.set('revision', branch.revision);
    return `${repoHref}?${params}`;
  }
  function pullHref(branch: RepositoryBranch, target: RepositoryBranch): string {
    return newBranchPullHref(repoHref, branch.id, target.id);
  }
  function compareHref(branch: RepositoryBranch, target: RepositoryBranch): string {
    return `${repoHref}/compare?${new URLSearchParams({ mode: 'branches', base: target.id, head: branch.id })}`;
  }

  async function loadTips(id: string, rows: RepositoryBranch[]) {
    if (!canLoadDetails || !abort || fetching || !rows.length) return;
    const signal = abort.signal;
    fetching = true;
    // One command at a time: these reads share Lore's workspace lock.
    const batch = rows.slice(0, detailBatchSize);
    for (const branch of batch) {
      if (signal.aborted) return;
      try {
        const metadata = await fetchBranchTip(id, branch, signal);
        if (!signal.aborted && metadata.revision === branch.revision) tips = { ...tips, [branch.id]: metadata };
      } catch { /* Do not infer staleness from unavailable metadata. */ }
      if (!signal.aborted) attempted = [...attempted, branch.id];
    }
    for (const branch of batch) {
      if (signal.aborted) return;
      try {
        const info = await fetchBranchActions({ repositoryId: id, branch, base: defaultBranch, signal });
        if (!signal.aborted) actions = { ...actions, [branch.id]: info };
      } catch { /* Leave counts and archive unavailable if Lore cannot verify them. */ }
    }
    if (!signal.aborted) fetching = false;
  }

  $effect(() => {
    if (authState.status === 'loading' || !username || !slug) return;
    void reload;
    const owner = username;
    const name = slug;
    const signedIn = authState.isAuthenticated;
    const selectedAccessible = accessible;
    const controller = new AbortController();
    abort = controller;
    const { signal } = controller;
    loading = true;
    loadError = '';
    branches = [];
    tips = {};
    actions = {};
    attempted = [];
    fetching = false;
    sharedView = false;
    canPublish = false;
    defaultID = '';
    copied = '';
    notice = '';
    creating = false;
    createError = '';
    newName = '';
    source = '';
    repo = null;
    permissions = null;
    void (async () => {
      try {
        const data = await workspace.repository(owner, name);
        if (signal.aborted) return;
        repo = data;
        if (signedIn) void workspace.permissions(data.id).then((result) => {
          if (!signal.aborted) permissions = result;
        }).catch(() => {});
        if (data.provisioning_state !== 'active') return;
        const publicScope = !selectedAccessible ? publicCodeBranch(data, undefined, undefined) : undefined;
        sharedView = !!publicScope;
        const checkBranch = signedIn && !publicScope
          ? page.url.searchParams.get('check_branch') ?? page.url.searchParams.get('published') ?? ''
          : '';
        const result = publicScope ? await fetchBranchCatalog(data.id, '', signal, publicScope)
          : await fetchBranchCatalog(data.id, checkBranch);
        if (signal.aborted) return;
        branches = result.branches;
        defaultID = result.default_id;
        canPublish = signedIn && !publicScope && result.can_publish;
        if (signedIn && !publicScope) void loadTips(data.id, filterBranches(result.branches, page.url.searchParams.get('q') ?? '').sort((a, b) =>
          Number(b.id === result.default_id) - Number(a.id === result.default_id) || branchActivity(b) - branchActivity(a)));
      } catch (cause) {
        if (!signal.aborted) loadError = cause instanceof Error ? cause.message : 'Branches could not be loaded.';
      } finally { if (!signal.aborted) loading = false; }
    })();
    return () => controller.abort();
  });

  function isCurrent(operation: AbortController | undefined): boolean {
    return !!operation && operation === abort && !operation.signal.aborted;
  }

  async function copy(branch: RepositoryBranch) {
    const operation = abort;
    try {
      await navigator.clipboard.writeText(branchName(branch));
      if (!isCurrent(operation)) return;
      copied = branch.id;
      notice = `Copied ${branchName(branch)}.`;
    } catch {
      if (isCurrent(operation)) notice = 'Could not copy the branch name.';
    }
  }

  function archiveUnavailable(branch: RepositoryBranch): string | undefined {
    if (branch.id === defaultID) return 'The default branch cannot be archived. This Lore release does not support changing the default branch.';
    if (repo?.archived) return 'Archived repositories cannot change branches.';
    if (!canPublish) return 'Native branch management is unavailable for this repository.';
    if (!defaultID) return 'The default branch could not be verified.';
    const protection = actions[branch.id]?.protected;
    if (protection === true) return 'Native protection must be removed before this branch can be archived.';
    if (protection !== false) return fetching && protection === undefined
      ? 'Checking native branch protection…'
      : 'Native branch protection could not be verified.';
    return undefined;
  }

  // Ask the catalog for the exact native branch on immediate reload;
  // Lore's branch list may still report pre-mutation metadata.
  function rememberBranchCheck(branchId: string) {
    const url = new URL(page.url.href);
    url.searchParams.delete('published');
    url.searchParams.set('check_branch', branchId);
    replaceState(url, page.state);
  }

  function refreshBranches(branchId: string) {
    if (!authState.isAuthenticated || !canPublish) return;
    rememberBranchCheck(branchId);
    notice = '';
    reload++;
  }

  function archived(branchId: string) {
    if (!authState.isAuthenticated || !canPublish) return;
    const branch = branches.find((item) => item.id === branchId);
    if (!branch) return;
    rememberBranchCheck(branchId);
    branches = branches.filter((item) => item.id !== branchId);
    notice = `Archived ${branchName(branch)}.`;
  }

  function protectionUpdated(branchId: string, protectedState: boolean) {
    if (!authState.isAuthenticated || !canPublish) return;
    const branch = branches.find((item) => item.id === branchId);
    if (!branch) return;
    actions = { ...actions, [branchId]: { counts: actions[branchId]?.counts ?? null, protected: protectedState } };
    notice = protectedState ? `Lore now protects ${branchName(branch)}.` : `Lore no longer protects ${branchName(branch)}.`;
  }

  function openCreate() {
    newName = '';
    source = defaultBranch?.id ?? branches[0]?.id ?? '';
    createError = '';
    createDialog?.showModal();
    nameInput?.focus();
  }

  async function create(event: SubmitEvent) {
    event.preventDefault();
    const repoID = repo?.id;
    const selected = branches.find((branch) => branch.id === source);
    const operation = abort;
    if (!isCurrent(operation) || !repoID || !selected || creating || !writable || !canPublish) return;
    creating = true;
    createError = '';
    try {
      const branch = await publishRepositoryBranch(repoID, newName.trim(), selected);
      if (!isCurrent(operation) || repo?.id !== repoID || !writable || !canPublish) return;
      branches = [branch, ...branches.filter((item) => item.id !== branch.id)];
      notice = `Created ${branchName(branch)}.`;
      createDialog?.close();
      search = '';
      await goto(`${viewHref('all', '')}&published=${encodeURIComponent(branch.id)}`);
    } catch (cause) {
      if (isCurrent(operation) && repo?.id === repoID) createError = cause instanceof Error ? cause.message : 'Unable to publish branch.';
    } finally { if (isCurrent(operation)) creating = false; }
  }
</script>

<svelte:head><title>Branches · {username}/{slug} — SourceLab</title></svelte:head>

{#snippet rows(title: string, items: RepositoryBranch[], more?: BranchView)}
  <section class="branch-group" aria-label={title}>
    <h2>{title} <span>{items.length}</span></h2>
    {#if items.length > 0}
      <ul>
        {#each items.slice(0, more ? overviewSize : shown) as branch (branch.id)}
          {@const committedAt = tips[branch.id]?.committed_at}
          <li>
            <div class="branch-main">
              <div class="name">
                <span class="branch-label">
                  <a href={browseHref(branch)}>{branchName(branch)}</a>
                  <button class="copy" type="button" data-success={copied === branch.id} aria-label={`Copy ${branchName(branch)}`} onclick={() => { void copy(branch); }}><Icon name={copied === branch.id ? 'check' : 'copy'} /></button>
                </span>
                {#if branch.id === defaultID}<span class="badge">Default</span>{/if}
                {#if actions[branch.id]?.protected}<span class="badge" title="Native Lore protection restricts direct pushes">Protected</span>
                {:else if canPublish && actions[branch.id]?.protected === null}<span class="badge" title="Lore did not confirm protection for this branch">Protection unavailable</span>{/if}
              </div>
              <div class="revision">
                {#if sharedView}<code title={branch.revision}>{branch.revision.slice(0, 8)}</code>
                {:else}<a href={browseHref(branch)} aria-label={`Browse revision ${branch.revision.slice(0, 8)}`}>{branch.revision.slice(0, 8)}</a>{/if}
                {#if tips[branch.id]?.summary}<span>· {tips[branch.id]?.summary}</span>{/if}
                {#if committedAt}
                  <time datetime={committedAt}>{date.format(new Date(committedAt))}</time>
                {:else if branch.created_at}
                  <time datetime={branch.created_at}>Created {date.format(new Date(branch.created_at))}</time>
                {/if}
              </div>
            </div>
            <div class="row-actions">
              {#if repo && !sharedView}
                <BranchRowActions {branch} repoId={repo.id} details={actions[branch.id]}
                browseHref={browseHref(branch)}
                compareHref={defaultBranch && defaultID !== branch.id && branch.revision !== defaultBranch.revision ? compareHref(branch, defaultBranch) : undefined}
                pullHref={canPull && defaultBranch && defaultID !== branch.id && branch.revision !== defaultBranch.revision ? pullHref(branch, defaultBranch) : undefined}
                showArchive={permissions?.can_admin === true}
                archiveUnavailable={archiveUnavailable(branch)}
                canRefreshArchive={canPublish && !repo.archived && (!defaultID || (defaultID !== branch.id && !fetching && actions[branch.id]?.protected == null))}
                onRefresh={refreshBranches}
                canDownload={canPublish}
                canManageProtection={canPublish && !repo.archived && permissions?.can_admin === true}
                onProtectionUpdated={protectionUpdated}
                  onArchived={archived} />
              {/if}
            </div>
          </li>
        {/each}
      </ul>
      {#if more && items.length > overviewSize}<a class="more" href={viewHref(more)}>{more === 'all' ? 'View all branches' : `Show more ${labels[more].toLowerCase()} branches`}</a>
      {:else if !more && items.length > shown}<button class="more" type="button" onclick={() => { shown += 30; }}>Show more branches</button>{/if}
    {:else}<p class="empty">{query ? 'No matching branches.' : 'No branches to show.'}</p>{/if}
  </section>
{/snippet}

{#if !repo && loading}<p class="standalone" role="status">Loading repository…</p>
{:else if !repo}<p class="standalone" role="alert">{loadError || 'Repository unavailable.'} <a href={repoHref}>Back to repository</a></p>
{:else}
  <section aria-labelledby="branches-title">
      <header>
        <h1 id="branches-title"><Icon name="branch" /> Branches</h1>
        <div class="header-actions">
          {#if hasPublicView && authState.isAuthenticated}
            {#if accessible}<a class="button" href={viewHref(view, query, false)}>Public branches</a>
            {:else}<a class="button" href={viewHref(view, query, true)}>{writable || (permissions?.can_admin && !repo.archived) ? 'Manage branches' : 'My accessible branches'}</a>{/if}
          {/if}
          {#if writable && canPublish && branches.length > 0}<button type="button" class="button primary" onclick={openCreate}><Icon name="plus" /> New branch</button>{/if}
        </div>
      </header>
      {#if repo.provisioning_state !== 'active'}
        <p class="empty">Branches will be available once repository provisioning finishes.</p>
      {:else if loadError}
        <p class="empty" role="alert">{loadError} <button class="button" type="button" onclick={() => { reload += 1; }}>Try again</button></p>
      {:else}
        <nav class="tabs" aria-label="Branch views" data-sveltekit-reset="false">
          {#each branchViews as item (item)}
            <a href={viewHref(item)} aria-current={item === view ? 'page' : undefined}>{labels[item]}</a>
          {/each}
        </nav>
        <form class="search" action={`${repoHref}/branches`} onsubmit={(event) => { event.preventDefault(); void goto(viewHref(view, search.trim()), { reset: false }); }}>
          {#if view !== 'overview'}<input type="hidden" name="view" value={view} />{/if}
          {#if accessible}<input type="hidden" name="scope" value="accessible" />{/if}
          <input type="search" aria-label="Filter by branch name" name="q" bind:value={search} placeholder="Filter by branch name" maxlength="128" />
          <button type="submit" class="button" aria-label="Search branches"><Icon name="search" /></button>
          {#if query}<a class="button" href={viewHref(view, '')}>Clear</a>{/if}
        </form>
        {#if loading}<p role="status" class="empty">Loading Lore branches…</p>
        {:else if branches.length === 0}<p role="status" class="empty">No branches yet. Push a commit using the Lore client to get started.</p>
        {:else}
          <div class="groups">
            {#if view === 'overview'}
              {@render rows('Active branches', active, 'active')}
              {@render rows('Stale branches', stale, 'stale')}
              {#if sharedView && unknown.length > 0}{@render rows('Other branches', unknown, 'all')}{/if}
            {:else if view === 'active'}{@render rows('Active branches', active)}
            {:else if view === 'stale'}{@render rows('Stale branches', stale)}
            {:else}{@render rows('All branches', matching)}{/if}
            {#if !sharedView && view !== 'all' && unknown.length > 0}
              <p class="note">{unknown.length} {unknown.length === 1 ? 'branch has' : 'branches have'} no known activity date. <a href={viewHref('all')}>View all branches</a></p>
            {/if}
            {#if fetching}<p role="status" class="note">Loading branch details…</p>
            {:else if canLoadDetails && unattempted.length > 0}
              <button class="button load-details" type="button" onclick={() => { if (repo) void loadTips(repo.id, unattempted); }}>Load more branch details</button>
            {/if}
            <p class="note">{sharedView
              ? 'Branches without a verified activity date are listed separately in the overview. The default branch is always active.'
              : 'Branches without activity for 90 days are stale. The default branch is always active.'}</p>
          </div>
        {/if}
      {/if}
      {#if notice}<p class="notice" role="status">{notice}</p>{/if}
  </section>
  <dialog use:dismissOnBackdrop bind:this={createDialog} aria-labelledby="new-branch-title" oncancel={(event) => { if (creating) event.preventDefault(); }}>
    <form class="create" onsubmit={create}>
      <header><h2 id="new-branch-title">New branch</h2><button class="button" type="button" aria-label="Close" disabled={creating} onclick={() => createDialog?.close()}><Icon name="close" /></button></header>
      <label>Branch name<input bind:this={nameInput} bind:value={newName} placeholder="Feature/my-branch" maxlength="128" required disabled={creating} /></label>
      <label>Create from<select bind:value={source} required disabled={creating}>{#each branches as branch (branch.id)}<option value={branch.id}>{branchName(branch)} · {branch.revision.slice(0, 8)}</option>{/each}</select></label>
      <p>The new branch starts at the selected revision. The source branch is not changed.</p>
      {#if createError}<p class="error" role="alert">{createError}</p>{/if}
      <div class="dialog-actions"><button type="button" class="button" disabled={creating} onclick={() => createDialog?.close()}>Cancel</button><button type="submit" class="button primary" disabled={creating || !newName.trim()}>{creating ? 'Creating…' : 'Create branch'}</button></div>
    </form>
  </dialog>
{/if}

<style>
  header, .header-actions, .name, .revision, .row-actions, .search, .tabs, .dialog-actions { display: flex; align-items: center; gap: var(--space-2); }
  header { justify-content: space-between; flex-wrap: wrap; gap: var(--space-3); margin: var(--space-3) 0; }
  h1 { display: flex; align-items: center; gap: var(--space-2); margin: 0; font: 700 var(--type-title) var(--font-ui); }
  .tabs { flex-wrap: wrap; padding-inline: var(--space-1); border-bottom: var(--border-width) solid var(--color-line-2); }
  .tabs a { padding: var(--space-2) var(--space-3); border-bottom: 2px solid transparent; color: var(--color-ink-2); text-decoration: none; }
  .tabs a[aria-current] { border-color: var(--color-signal-1); color: var(--color-ink-1); font-weight: 650; }
  .search { padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-top: 0; border-radius: 0 0 var(--radius-control) var(--radius-control); background: var(--color-surface-2); }
  input, select { min-width: 0; max-width: 100%; min-height: 36px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-1); font: var(--type-meta) var(--font-ui); }
  .search input { flex: 1; }
  .groups { display: grid; gap: var(--space-3); margin-top: var(--space-3); }
  .branch-group { min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  .branch-group h2 { padding: var(--space-2) var(--space-3); font: 650 var(--type-meta) var(--font-ui); }
  h2 span, .badge { margin-inline-start: var(--space-1); border-radius: var(--radius-pill); padding: 1px var(--space-2); background: var(--color-surface-selected); color: var(--color-signal-1); font: 600 var(--type-caption) var(--font-ui); }
  ul { margin: 0; padding: 0; list-style: none; background: var(--color-surface-1); }
  li { display: flex; justify-content: space-between; align-items: center; gap: var(--space-3); padding: var(--space-2) var(--space-3); border-top: var(--border-width) solid var(--color-line-1); }
  .branch-main { min-width: 0; display: grid; gap: 1px; }
  .header-actions, .name, .revision, .row-actions { flex-wrap: wrap; }
  .branch-label { display: inline-flex; align-items: center; gap: var(--space-1); min-width: 0; }
  .name a { color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-mono); overflow-wrap: anywhere; }
  .revision { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); overflow-wrap: anywhere; }
  .revision a { font-family: var(--font-mono); }
  .row-actions { justify-content: flex-end; flex: none; max-width: 100%; }
  .copy { display: inline-grid; place-items: center; flex: none; min-width: 32px; min-height: 32px; padding: var(--space-1); border: 0; background: transparent; color: var(--color-ink-2); cursor: pointer; }
  .button, .more { display: inline-flex; align-items: center; justify-content: center; gap: var(--space-1); padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); text-decoration: none; cursor: pointer; min-height: 32px; }
  .button:hover, .copy:hover { color: var(--color-signal-1); }
  .primary { background: var(--color-signal-1); color: var(--color-surface-1); border-color: var(--color-signal-1); }
  .primary:hover { background: var(--color-signal-2); color: var(--color-surface-1); }
  button:disabled { cursor: not-allowed; opacity: 0.65; }
  .more { margin: var(--space-1) var(--space-3); color: var(--color-signal-1); padding-inline: 0; border-color: transparent; }
  .load-details { justify-self: start; }
  .empty, .standalone, .note, .notice { color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .empty, .standalone { padding: var(--space-3); }
  .note, .notice, .error { overflow-wrap: anywhere; }
  .note, .notice { margin: 0; }
  .notice { padding: var(--space-2) 0; color: var(--color-signal-1); }
  dialog { width: min(28rem, calc(100% - var(--space-4) * 2)); max-height: calc(100dvh - var(--space-4) * 2); padding: var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-2); color: var(--color-ink-1); }
  dialog::backdrop { background: rgb(0 0 0 / 65%); }
  .create, .create label { display: grid; gap: var(--space-2); }
  .create { gap: var(--space-3); font: var(--type-meta) var(--font-ui); }
  .create header, .create p { margin: 0; }
  .dialog-actions { justify-content: flex-end; }
  .error { color: var(--color-status-error); }
  @media (max-width: 640px) {
    h1 { font: 700 var(--type-heading) var(--font-ui); }
    .tabs { gap: var(--space-1); }
    .tabs a { padding-inline: var(--space-2); }
    li { align-items: flex-start; flex-direction: column; }
    .branch-main { max-width: 100%; }
    .row-actions { justify-content: flex-start; }
    .button { min-height: 36px; }
  }
</style>
