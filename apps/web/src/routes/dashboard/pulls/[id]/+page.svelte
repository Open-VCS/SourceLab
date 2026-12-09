<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { tick } from 'svelte';
  import { type CompareResponse, fetchCompare } from '$lib/api/lore';
  import { fetchWorkPull, recordWorkVisit, setPullDraft, setPullState, type WorkPullDetail } from '$lib/api/work';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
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

  initialiseAuth();
  let detail = $state<WorkPullDetail>();
  let error = $state('');
  let pending = $state(true);
  let generation = 0;
  let showChanges = $state(false);
  let changes = $state<CompareResponse>();
  let changesLoading = $state(false);
  let changesError = $state('');
  let stateError = $state('');
  let readinessMessage = $state('');
  let stateBusy = $state(false);
  let mergeBusy = $state(false);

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
    if (stateBusy || mergeBusy) return;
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
    if (stateBusy || mergeBusy || !pull.can_change_draft) return;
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
      const result = await fetchCompare(pull.repository_id, pull.base_revision, pull.head_revision, true);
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
      const pull = await fetchWorkPull(id);
      if (request !== generation) return;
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
      void recordWorkVisit('pull', pull.id).catch(() => undefined);
    } catch (cause: unknown) {
      if (request === generation) error = cause instanceof Error ? cause.message : 'Unable to load the pull request.';
    } finally {
      if (request === generation) pending = false;
    }
  }

  $effect(() => {
    if (authState.status === 'anonymous') void goto(resolve('/sign-in'), { replaceState: true });
    else if (authState.isAuthenticated && page.params.id) {
      detail = undefined;
      showChanges = false;
      changes = undefined;
      changesLoading = false;
      changesError = '';
      stateError = '';
      readinessMessage = '';
      stateBusy = false;
      mergeBusy = false;
      error = '';
      void load(page.params.id);
    }
    return () => { generation++; };
  });
</script>

<svelte:head><title>{detail?.title ?? 'Pull request'} · SourceLab</title></svelte:head>

<DashboardSubpage title={detail?.title ?? 'Pull request'}>
  {#if pending}
    <p role="status">Loading pull request…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => { error = ''; if (page.params.id) void load(page.params.id); }}>Try again</button>
  {:else if detail}
    <div class="meta">
      <span class="state" class:draft={detail.draft && detail.state === 'open'}>{detail.draft && detail.state === 'open' ? 'Draft' : detail.state}</span>
      <a href={detail.repository_href}>{detail.repository}</a>
      <time datetime={detail.occurred_at}>{new Date(detail.occurred_at).toLocaleDateString()}</time>
      {#if detail.can_change_state && (detail.state === 'open' || detail.state === 'closed')}
        <button type="button" disabled={stateBusy || mergeBusy} onclick={() => { if (detail) void changeState(detail); }}>
          {detail.state === 'open' ? 'Close pull request' : 'Reopen pull request'}
        </button>
      {/if}
      {#if detail.can_change_draft && detail.state === 'open'}
        <button type="button" disabled={stateBusy || mergeBusy} onclick={() => { if (detail) void changeReadiness(detail); }}>
          {detail.draft ? 'Mark ready for review' : 'Convert to draft'}
        </button>
      {/if}
    </div>
    {#if detail.draft && detail.state === 'open'}<p class="draft-banner">Work in progress. Mark this pull request ready before merging.</p>{/if}
    {#if readinessMessage}<p role="status">{readinessMessage}</p>{/if}
    {#if stateError}<p role="alert">{stateError}</p>{/if}
    <p class="branches"><code>{detail.source_branch}</code> into <code>{detail.target_branch}</code></p>
    {#key detail.id}
      <PullSourceStatus pull={detail} showRefreshOptions={openRefreshOptions} />
    {/key}
    {#if detail.head_revision}
      <RevisionStatuses repoId={detail.repository_id} revision={detail.head_revision} title="Source revision statuses" />
    {/if}
    <PullConflictStatus pull={detail} />
    <fieldset aria-label="Pull request view" class="views">
      <button type="button" aria-pressed={!showChanges} onclick={() => switchView(false)}>Conversation</button>
      {#if detail.base_revision && detail.head_revision}
        <button type="button" aria-pressed={showChanges} onclick={() => switchView(true)}>Changes</button>
      {/if}
    </fieldset>
    {#if showChanges}
      <div class="changes">
        <p>Comparing the revisions currently pinned by this pull request.</p>
        {#if changesLoading}<p role="status">Loading Lore changes…</p>
        {:else if changesError}
          <p role="alert">{changesError}</p>
          <button type="button" onclick={() => { if (detail) void loadChanges(detail); }}>Try again</button>
        {:else if changes}
          <PullReviewChanges pullId={detail.id} comparison={changes} />
        {:else}<p>No file changes between these revisions.</p>
        {/if}
      </div>
    {/if}
    <div hidden={showChanges}>
      <div class="description">
        {#if detail.description}<MarkdownView source={detail.description} />{:else}<p>No description provided.</p>{/if}
      </div>
      {#key detail.id}
        <TodoAction kind="pull" id={detail.id} />
        <PullMerge pull={detail} refresh={refreshDetail} busyChanged={(busy) => mergeBusy = busy} externalBusy={stateBusy} />
        <PullPeople pull={detail} changed={refreshDetail} />
        <PullDiscussion pullId={detail.id} pullState={detail.state} headRevision={detail.head_revision} externalBusy={mergeBusy} />
      {/key}
    </div>
  {/if}
</DashboardSubpage>

<style>
  .meta { display: flex; gap: var(--space-3); align-items: center; flex-wrap: wrap; }
  .meta a { color: var(--color-signal-1); overflow-wrap: anywhere; }
  .state { border: 1px solid var(--color-line-1); padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); }
  time { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .state.draft, .draft-banner { background: var(--color-surface-2); }
  .draft-banner { padding: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); }
  .branches { overflow-wrap: anywhere; }
  .description, .changes { margin-block: var(--space-3); min-width: 0; overflow-wrap: anywhere; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  .changes, .description > p { padding: var(--space-4); }
  .views { border: 0; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: var(--space-2); }
  button { padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; }
  button[aria-pressed='true'] { color: var(--color-signal-1); background: var(--color-surface-selected); }
</style>
