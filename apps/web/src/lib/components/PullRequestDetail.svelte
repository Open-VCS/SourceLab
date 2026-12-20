<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { tick } from 'svelte';
  import type { PullConflictReport } from '$lib/api/pull-conflicts';
  import { type CompareResponse, fetchCompare, fetchPublicPullCompare } from '$lib/api/lore';
  import { fetchPublicPull, fetchWorkPull, pullNativeCheckKey, recordWorkVisit, setPullDraft, setPullState, type WorkPullDetail } from '$lib/api/work';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import PullComparisonHistory from '$lib/dashboard/PullComparisonHistory.svelte';
  import PullReviewChanges from '$lib/dashboard/PullReviewChanges.svelte';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import DashboardSubpage from '$lib/dashboard/DashboardSubpage.svelte';
  import PullDiscussion from '$lib/dashboard/PullDiscussion.svelte';
  import RevisionStatuses from '$lib/components/RevisionStatuses.svelte';
  import PullConflictStatus from '$lib/dashboard/PullConflictStatus.svelte';
  import PullMerge from '$lib/dashboard/PullMerge.svelte';
  import PullSourceStatus from '$lib/dashboard/PullSourceStatus.svelte';
  import PullPeople from '$lib/dashboard/PullPeople.svelte';
  import TodoAction from '$lib/dashboard/TodoAction.svelte';
  import PullDeleteAction from '$lib/dashboard/PullDeleteAction.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';

  let { repositoryId, repositoryHref }: { repositoryId?: string; repositoryHref?: string } = $props();
  const guest = $derived(authState.status === 'anonymous' && Boolean(repositoryId));
  const backHref = $derived(repositoryHref ? `${repositoryHref}?view=pulls` : undefined);

  initialiseAuth();
  let detail = $state<WorkPullDetail>();
  let error = $state('');
  let pending = $state(true);
  let generation = 0;
  let showChanges = $state(false);
  let changes = $state<CompareResponse>();
  let conflicts = $state<PullConflictReport>();
  let conflictCheckKey = $state<string>();
  let sourceCheckKey = $state<string>();
  const nativeChecksReady = $derived(Boolean(detail && conflictCheckKey === pullNativeCheckKey(detail) && sourceCheckKey === conflictCheckKey));
  let changesLoading = $state(false);
  let changesError = $state('');
  let stateError = $state('');
  let readinessMessage = $state('');
  let stateBusy = $state(false);
  let mergeBusy = $state(false);
  let deleteBusy = $state(false);
  let reviewRefresh = $state(0);
  let mergeStatusVersion = $state(0);
  function recheckMergeStatus(): void { mergeStatusVersion++; }

  async function refreshDetail(): Promise<void> {
    const id = detail?.id;
    const request = generation;
    if (!id) return;
    const updated = await fetchWorkPull(id);
    if (request === generation) {
      const pinsChanged = detail?.base_revision !== updated.base_revision || detail?.head_revision !== updated.head_revision;
      detail = updated;
      if (pinsChanged) {
        changes = undefined;
        changesLoading = false;
        changesError = '';
        if (showChanges) void loadChanges(updated);
      }
    }
  }

  async function changeState(pull: WorkPullDetail) {
    if (stateBusy || mergeBusy || deleteBusy) return;
    const request = generation;
    stateError = '';
    stateBusy = true;
    try {
      await setPullState(pull.id, pull.state === 'open' ? 'closed' : 'open');
      if (request === generation) await refreshDetail();
    } catch (cause: unknown) {
      if (request === generation) stateError = cause instanceof Error ? cause.message : 'Unable to change pull request state.';
    } finally {
      if (request === generation) stateBusy = false;
    }
  }

  async function changeReadiness(pull: WorkPullDetail) {
    if (stateBusy || mergeBusy || deleteBusy || !pull.can_change_draft) return;
    const epoch = generation;
    const draft = !pull.draft;
    stateError = '';
    readinessMessage = '';
    stateBusy = true;
    try {
      await setPullDraft(pull.id, draft);
      if (epoch !== generation) return;
      await refreshDetail();
      if (epoch === generation) readinessMessage = draft ? 'Pull request converted to draft.' : 'Pull request is ready for review.';
    } catch (cause) {
      if (epoch === generation) stateError = cause instanceof Error ? cause.message : 'Unable to change pull request readiness.';
    } finally {
      if (epoch === generation) stateBusy = false;
    }
  }

  async function loadChanges(pull: WorkPullDetail) {
    if (!pull.base_revision || !pull.head_revision) return;
    changesLoading = true;
    changesError = '';
    const request = generation;
    const current = () => request === generation && detail?.id === pull.id &&
      detail.base_revision === pull.base_revision && detail.head_revision === pull.head_revision;
    try {
      const result = guest ? await fetchPublicPullCompare(pull.repository_id, pull.id) :
        await fetchCompare(pull.repository_id, pull.base_revision, pull.head_revision, true);
      if (guest && (result.repository_id !== pull.repository_id || result.base !== pull.base_revision || result.head !== pull.head_revision)) {
        throw new Error('This pull request changed. Reload the page to see its current revisions.');
      }
      if (current()) changes = result;
    } catch (cause: unknown) {
      if (current()) changesError = cause instanceof Error ? cause.message : 'Unable to load changes.';
    } finally {
      if (current()) changesLoading = false;
    }
  }

  function switchView(next: boolean) {
    showChanges = next;
    if (next && detail && !changes && !changesLoading) void loadChanges(detail);
  }

  async function openRefreshOptions(): Promise<void> {
    const request = generation;
    switchView(false);
    await tick();
    if (request === generation) document.getElementById('pull-merge')?.focus();
  }

  async function load(id: string) {
    const request = ++generation;
    pending = true;
    try {
      const pull = guest && repositoryId && repositoryHref ? await fetchPublicPull(repositoryId, repositoryHref, id) : await fetchWorkPull(id);
      if (request !== generation) return;
      if (repositoryId && pull.repository_id !== repositoryId) {
        error = 'This pull request was not found in this repository.';
        return;
      }
      detail = pull;
      const hash = page.url.hash;
      if (hash.startsWith('#review-file-') && pull.base_revision && pull.head_revision) {
        showChanges = true;
        // The fragment arrives before the asynchronous diff DOM is available.
        void loadChanges(pull).then(async () => {
          await tick();
          if (request !== generation) return;
          try {
            document.getElementById(decodeURIComponent(hash.slice(1)))?.scrollIntoView({ block: 'start' });
          } catch {
            // A malformed fragment is not a reason to hide the diff.
          }
        });
      }
      if (!guest) void recordWorkVisit('pull', pull.id).catch(() => undefined);
    } catch (cause: unknown) {
      if (request === generation) error = cause instanceof Error ? cause.message : 'Unable to load the pull request.';
    } finally {
      if (request === generation) pending = false;
    }
  }

  $effect(() => {
    if (authState.status === 'anonymous' && !repositoryId) void goto(resolve('/sign-in'), { replaceState: true });
    else if ((authState.isAuthenticated || guest) && page.params.id) {
      detail = undefined;
      showChanges = false;
      changes = undefined;
      changesLoading = false;
      changesError = '';
      stateError = '';
      readinessMessage = '';
      stateBusy = false;
      mergeBusy = false;
      deleteBusy = false;
      error = '';
      void load(page.params.id);
    }
    return () => { generation++; };
  });
</script>

<svelte:head><title>{detail?.title ?? 'Pull request'} · SourceLab</title></svelte:head>

{#snippet content()}
  {#if pending}
    <p role="status">Loading pull request…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => { error = ''; if (page.params.id) void load(page.params.id); }}>Try again</button>
  {:else if detail}
    <div class="pull-header-meta">
      <div class="meta">
        {#if detail.number}<span class="pull-number">#{detail.number}</span>{/if}
        <span class="state" class:draft={detail.draft && detail.state === 'open'} class:open={detail.state === 'open' && !detail.draft} class:merged={detail.state === 'merged'}>
          {detail.draft && detail.state === 'open' ? 'Draft' : detail.state}
        </span>
        {#if !repositoryId}<a href={detail.repository_href}>{detail.repository}</a>{/if}
        <span class="branches"><code>{detail.source_branch}</code> <span>into</span> <code>{detail.target_branch}</code></span>
        <time datetime={detail.occurred_at}>{new Date(detail.occurred_at).toLocaleDateString()}</time>
      </div>
      {#if !instanceInfo.readOnly && (detail.can_change_state || detail.can_change_draft || detail.can_delete)}
        <div class="state-actions">
          {#if detail.can_change_draft && detail.state === 'open' && !detail.draft}
            <button type="button" disabled={stateBusy || mergeBusy || deleteBusy} onclick={() => { if (detail) void changeReadiness(detail); }}>
              Convert to draft
            </button>
          {/if}
          {#if detail.can_change_state && (detail.state === 'open' || detail.state === 'closed')}
            <button type="button" disabled={stateBusy || mergeBusy || deleteBusy} onclick={() => { if (detail) void changeState(detail); }}>
              {detail.state === 'open' ? 'Close pull request' : 'Reopen pull request'}
            </button>
          {/if}
          {#if detail.can_delete}
            {#key detail.id}
              <PullDeleteAction pullId={detail.id} returnHref={backHref ?? `${detail.repository_href}?view=pulls`}
                disabled={stateBusy || mergeBusy} busyChanged={(busy) => deleteBusy = busy} />
            {/key}
          {/if}
        </div>
      {/if}
    </div>
    {#if !instanceInfo.readOnly && detail.delete_blocked_reason}<p>{detail.delete_blocked_reason}</p>{/if}
    {#if detail.draft && detail.state === 'open'}
      <section class="draft-banner" aria-label="Draft pull request">
        <div><strong>Draft</strong><p>Work in progress.{#if detail.can_change_draft && !instanceInfo.readOnly} Mark this pull request ready when you want reviews.{/if}</p></div>
        {#if !instanceInfo.readOnly && detail.can_change_draft}
          <button type="button" disabled={stateBusy || mergeBusy || deleteBusy} onclick={() => { if (detail) void changeReadiness(detail); }}>Mark ready for review</button>
        {/if}
      </section>
    {/if}
    {#if readinessMessage}<p role="status">{readinessMessage}</p>{/if}
    {#if stateError}<p role="alert">{stateError}</p>{/if}
    {#if !guest}
    {#key detail.id}
      <PullConflictStatus pull={detail} refresh={refreshDetail} bind:result={conflicts} bind:settledKey={conflictCheckKey} />
    {/key}
    {/if}
    <fieldset aria-label="Pull request view" class="views">
      <button type="button" aria-pressed={!showChanges} onclick={() => switchView(false)}>{repositoryId ? 'Overview' : 'Conversation'}</button>
      {#if detail.base_revision && detail.head_revision}
        <button type="button" aria-pressed={showChanges} onclick={() => switchView(true)}>Changes</button>
      {/if}
    </fieldset>
    {#if !guest}
    <div hidden={showChanges}>
      {#key detail.id}
        {#if !detail.draft || detail.state !== 'open'}
          <PullMerge pull={detail} refresh={refreshDetail} busyChanged={(busy) => mergeBusy = busy} externalBusy={stateBusy || deleteBusy} {nativeChecksReady} {conflicts} statusVersion={mergeStatusVersion} />
        {/if}
      {/key}
    </div>
    {#key detail.id}
      <PullSourceStatus pull={detail} showRefreshOptions={openRefreshOptions} bind:settledKey={sourceCheckKey} />
    {/key}
    {#if detail.head_revision}
      <RevisionStatuses repoId={detail.repository_id} revision={detail.head_revision} title="Source revision statuses" onRefreshed={recheckMergeStatus} />
    {/if}
    {/if}
    {#if showChanges}
      <div class="changes">
        {#if changesLoading}<p role="status">Loading Lore changes…</p>
        {:else if changesError}
          <p role="alert">{changesError}</p>
          <button type="button" onclick={() => { if (detail) void loadChanges(detail); }}>Try again</button>
        {:else if changes}
          {#if guest}
            {#key `${detail.id}:${changes.base}:${changes.head}`}
              <PullReviewChanges pullId={detail.id} publicRepoId={repositoryId} comparison={changes} />
            {/key}
          {:else}
          {#key `${detail.id}:${changes.base}:${changes.head}`}
            <PullComparisonHistory pullId={detail.id} repoId={detail.repository_id} base={changes.base} head={changes.head}>
              <p>Comparing the revisions currently pinned by this pull request.</p>
              <PullReviewChanges pullId={detail.id} comparison={changes} {conflicts} onReviewSubmitted={() => { reviewRefresh++; recheckMergeStatus(); }} />
            </PullComparisonHistory>
          {/key}
          {/if}
        {:else}<p>No file changes between these revisions.</p>
        {/if}
      </div>
    {/if}
    <div hidden={showChanges} class="overview">
      <div class="conversation">
        <section class="description" aria-labelledby="pull-description">
          <h2 id="pull-description">Description</h2>
          {#if detail.description}<MarkdownView source={detail.description} />{:else}<p>No description provided.</p>{/if}
        </section>
        {#key detail.id}
          <PullDiscussion pullId={detail.id} publicRepoId={guest ? repositoryId : undefined} refreshToken={reviewRefresh} pullState={detail.state} headRevision={detail.head_revision} externalBusy={mergeBusy} onReviewSubmitted={recheckMergeStatus} />
        {/key}
      </div>
      {#if !guest}
      <aside class="people" aria-label="Pull request participants">
        {#key detail.id}
          <PullPeople pull={detail} changed={refreshDetail} />
          <TodoAction kind="pull" id={detail.id} />
        {/key}
      </aside>
      {/if}
    </div>
  {/if}
{/snippet}

{#if repositoryId}
  <div class="repository-detail">
    <header>
      {#if backHref}<a class="back" href={backHref}>← Pull requests</a>{/if}
      <h1>{detail?.title ?? 'Pull request'}</h1>
    </header>
    {@render content()}
  </div>
{:else}
  <DashboardSubpage title={detail?.title ?? 'Pull request'}>
    {@render content()}
  </DashboardSubpage>
{/if}

<style>
  .repository-detail { container-type: inline-size; min-width: 0; padding: var(--space-4) clamp(var(--space-2), 2vw, var(--space-8)); }
  .repository-detail header { display: grid; gap: var(--space-2); margin-block: 0 var(--space-3); }
  .back { justify-self: start; color: var(--color-signal-1); font: 600 var(--type-meta) var(--font-ui); }
  .repository-detail h1 { margin: 0; font: 700 var(--type-title) var(--font-ui); letter-spacing: -.025em; overflow-wrap: anywhere; }
  .pull-header-meta, .meta, .state-actions { display: flex; align-items: center; flex-wrap: wrap; }
  .pull-header-meta { justify-content: space-between; gap: var(--space-3); }
  .meta { gap: var(--space-2) var(--space-3); min-width: 0; }
  .state-actions { gap: var(--space-2); }
  .meta a { color: var(--color-signal-1); overflow-wrap: anywhere; }
  .pull-number { color: var(--color-ink-2); }
  .state { border: var(--border-width) solid var(--color-line-2); padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); text-transform: capitalize; font: 650 var(--type-caption) var(--font-ui); }
  .state.open, .state.merged { color: var(--color-signal-1); background: var(--color-surface-selected); }
  time { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .state.draft, .draft-banner { background: var(--color-surface-2); }
  .draft-banner { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); }
  .draft-banner p { margin: var(--space-1) 0 0; color: var(--color-ink-2); }
  .branches { display: flex; align-items: baseline; flex-wrap: wrap; gap: var(--space-1); min-width: 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .branches code { padding: 2px var(--space-1); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); overflow-wrap: anywhere; }
  .description, .changes { margin-block: var(--space-3); min-width: 0; overflow-wrap: anywhere; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  .description { background: var(--color-surface-1); }
  .description h2 { margin: 0; padding: var(--space-2) var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel) var(--radius-panel) 0 0; background: var(--color-surface-2); font: 650 var(--type-meta) var(--font-ui); }
  .changes, .description > p { padding: var(--space-4); }
  .description > p { margin: 0; color: var(--color-ink-2); }
  .description :global(.markdown-body) { padding: var(--space-4); }
  .views { min-width: 0; margin: var(--space-4) 0 0; padding: 0; display: flex; flex-wrap: wrap; gap: var(--space-3); border: 0; border-bottom: var(--border-width) solid var(--color-line-1); }
  button, .state-actions :global(.pull-delete-trigger) { min-height: 36px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; font: 600 var(--type-meta) var(--font-ui); }
  button:not(:disabled):hover, .state-actions :global(.pull-delete-trigger:not(:disabled):hover) { background: var(--color-surface-3); }
  button:disabled, .state-actions :global(.pull-delete-trigger:disabled) { opacity: .65; cursor: not-allowed; }
  .views button { border: 0; border-bottom: 2px solid transparent; border-radius: 0; background: transparent; color: var(--color-ink-2); }
  .views button[aria-pressed='true'] { color: var(--color-signal-1); border-bottom-color: var(--color-signal-1); }
  .conversation, .people { min-width: 0; }
  .people { overflow-wrap: anywhere; }
  .people :global(section[aria-labelledby="pull-people"]) { margin-block-start: var(--space-3); background: var(--color-surface-1); }
  .people :global(#pull-person-search) { flex: 1 1 130px; min-width: 0; }
  .people :global(label:has(select)) { max-width: 100%; }
  .people :global(select) { min-width: 0; }
  @container (min-width: 730px) {
    .repository-detail .overview:not([hidden]):has(.people) { display: grid; grid-template-columns: minmax(0, 1fr) minmax(240px, 28%); gap: var(--space-5); }
  }
  @container (max-width: 600px) {
    .repository-detail h1 { font: 700 var(--type-heading) var(--font-ui); }
    .repository-detail button, .repository-detail :global(.pull-delete-trigger) { min-height: 44px; }
  }
</style>
