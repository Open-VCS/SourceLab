<script lang="ts">
  import { MediaQuery } from 'svelte/reactivity';
  import { tick, untrack } from 'svelte';
  import type { PullConflictReport } from '$lib/api/pull-conflicts';
  import type { CompareResponse } from '$lib/api/lore';
  import { fetchReviewedFiles, setFileReviewed } from '$lib/api/reviewed-files';
  import {
    createReviewDraft, createReviewThread, discardReviewDraft, editReviewDraft, fetchReviewDrafts,
    fetchReviewThreads, publishReviewDrafts, type ReviewAnchor, type ReviewDraft, type ReviewSubmission, type ReviewThread,
  } from '$lib/api/review-threads';
  import DiffView from '$lib/components/DiffView.svelte';
  import MarkdownComposer from '$lib/components/MarkdownComposer.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import { reviewFileHref, reviewFileId, reviewPatchLines, type PatchLine, type ReviewSide } from '$lib/repositories/review-patch';
  import PullReviewThread from './PullReviewThread.svelte';
  import PendingReviewComments from './PendingReviewComments.svelte';
  import PullChangedFiles from './PullChangedFiles.svelte';

  let { pullId, publicRepoId, comparison, conflicts, onReviewSubmitted }: { pullId: string; publicRepoId?: string; comparison: CompareResponse; conflicts?: PullConflictReport; onReviewSubmitted?: () => void } = $props();
  let reviewed = $state.raw(new Set<string>());
  let pendingFiles = $state.raw(new Set<string>());
  let progressReady = $state(false);
  let progressBusy = $state(false);
  let progressError = $state('');
  let fileError = $state('');
  let canMark = $state(false);
  let progressEpoch = 0;
  const wide = new MediaQuery('(min-width: 64rem)');
  let preferredLayout = $state<'unified' | 'split'>();
  const layout = $derived(preferredLayout ?? (wide.current ? 'split' : 'unified'));
  let showWhitespace = $state(false);
  let replyDrafts = $state<Record<string, string>>({});
  let threads = $state<ReviewThread[]>([]);
  let canComment = $state(false);
  let pending = $state<ReviewDraft[]>([]);
  let canSavePending = $state(false);
  let pendingBusy = $state(false);
  let pendingError = $state('');
  let canDiscuss = $state(false);
  let canVerdict = $state(false);
  let diff = $state<HTMLDivElement>();
  let next = $state<number | null>(null);
  let loading = $state(false);
  let saving = $state(false);
  let error = $state('');
  let notice = $state('');
  let composerError = $state('');
  let anchor = $state<ReviewAnchor>();
  let end = $state<number | undefined>();
  let limit = $state(0);
  let body = $state('');
  let composer = $state<ReturnType<typeof MarkdownComposer>>();
  let version = 0;

  const key = (path: string, side: ReviewSide, number: number) => JSON.stringify([path, side, number]);
  const current = (thread: ReviewThread, view: CompareResponse) => thread.base_revision === view.base && thread.head_revision === view.head;
  const visibleKeys = $derived.by(() => {
    const keys = new Set<string>();
    for (const file of comparison.files) {
      if (file.binary) continue;
      for (const line of reviewPatchLines(file).lines) {
        if (line.base) keys.add(key(file.path, 'base', line.base));
        if (line.head) keys.add(key(file.path, 'head', line.head));
      }
    }
    return keys;
  });
  const inline = $derived.by(() => {
    const groups = new Map<string, ReviewThread[]>();
    for (const thread of threads) {
      if (!current(thread, comparison)) continue;
      const { path, side, end_line } = thread.anchor;
      const id = key(path, side, end_line);
      groups.set(id, [...(groups.get(id) ?? []), thread]);
    }
    return groups;
  });
  const detached = $derived(threads.filter((thread) => !current(thread, comparison) ||
    !visibleKeys.has(key(thread.anchor.path, thread.anchor.side, thread.anchor.end_line))));

  const totalFiles = $derived(comparison.files.length);
  const reviewedCount = $derived(comparison.files.filter(({ path }) => reviewed.has(path)).length);

  async function loadProgress(id: string, base: string, head: string, epoch: number) {
    progressBusy = true;
    progressError = '';
    try {
      const result = await fetchReviewedFiles(id, base, head);
      if (epoch !== progressEpoch) return;
      reviewed = new Set(result.reviewed);
      canMark = result.can_mark;
      progressReady = true;
    } catch (cause) {
      if (epoch === progressEpoch) progressError = cause instanceof Error ? cause.message : 'Could not load your review progress.';
    } finally {
      if (epoch === progressEpoch) progressBusy = false;
    }
  }

  $effect(() => {
    const { base, head, files } = comparison;
    const id = pullId;
    const epoch = ++progressEpoch;
    reviewed = new Set();
    pendingFiles = new Set();
    progressReady = false;
    progressBusy = false;
    canMark = false;
    progressError = '';
    fileError = '';
    if (!publicRepoId && files.length) untrack(() => { void loadProgress(id, base, head, epoch); });
    return () => { progressEpoch++; };
  });

  async function toggleReviewed(path: string) {
    if (!canMark || pendingFiles.has(path)) return;
    const epoch = progressEpoch;
    const next = !reviewed.has(path);
    pendingFiles = new Set([...pendingFiles, path]);
    fileError = '';
    try {
      const result = await setFileReviewed(pullId, comparison.base, comparison.head, path, next);
      if (epoch !== progressEpoch) return;
      const updated = new Set(reviewed);
      if (result.reviewed) updated.add(path);
      else updated.delete(path);
      reviewed = updated;
    } catch (cause) {
      if (epoch === progressEpoch) fileError = cause instanceof Error ? cause.message : 'Could not save your review progress.';
    } finally {
      if (epoch === progressEpoch) pendingFiles = new Set([...pendingFiles].filter((file) => file !== path));
    }
  }

  async function load(id: string, epoch: number, offset = 0) {
    loading = true;
    error = '';
    try {
      const result = await fetchReviewThreads(id, offset, publicRepoId);
      if (epoch !== version) return;
      canComment = result.can_comment;
      threads = offset === 0 ? result.items : [...threads, ...result.items.filter((item) => !threads.some(({ id: existing }) => existing === item.id))];
      next = result.next_offset;
    } catch (cause) {
      if (epoch === version) error = cause instanceof Error ? cause.message : 'Could not load inline threads.';
    } finally {
      if (epoch === version) loading = false;
    }
  }

  async function loadPending(id = pullId, epoch = version, restoreFragment = '') {
    pendingBusy = true;
    pendingError = '';
    try {
      const result = await fetchReviewDrafts(id);
      if (epoch !== version) return;
      pending = result.items;
      canSavePending = result.can_save;
      canDiscuss = result.can_comment;
      canVerdict = result.can_review;
    } catch (cause) {
      if (epoch === version) pendingError = cause instanceof Error ? cause.message : 'Could not load pending comments.';
    } finally {
      if (epoch === version) pendingBusy = false;
      if (restoreFragment.startsWith('#review-file-')) {
        await tick();
        if (epoch === version && window.location.hash === restoreFragment
          && diff && window.getComputedStyle(diff).gridArea.startsWith('auto')) {
          try { document.getElementById(decodeURIComponent(restoreFragment.slice(1)))?.scrollIntoView({ block: 'start' }); }
          catch { /* Invalid fragments leave the review available. */ }
        }
      }
    }
  }

  async function updatePending(task: () => Promise<void>): Promise<boolean> {
    if (pendingBusy) return false;
    const epoch = version;
    pendingBusy = true;
    pendingError = '';
    try {
      await task();
      return epoch === version;
    } catch (cause) {
      if (epoch === version) pendingError = cause instanceof Error ? cause.message : 'Could not update pending comments.';
      return false;
    } finally {
      if (epoch === version) pendingBusy = false;
    }
  }

  async function saveEdit(item: ReviewDraft, content: string) {
    const epoch = version;
    return updatePending(async () => {
      const changed = await editReviewDraft(pullId, item, content);
      if (epoch === version) pending = pending.map((draft) => draft.id === changed.id ? changed : draft);
    });
  }

  async function discard(id: string) {
    const epoch = version;
    return updatePending(async () => {
      await discardReviewDraft(pullId, id);
      if (epoch === version) pending = pending.filter((draft) => draft.id !== id);
    });
  }

  async function publish(items: ReviewDraft[], review?: ReviewSubmission) {
    const epoch = version;
    return updatePending(async () => {
      const sent = await publishReviewDrafts(pullId, items, review);
      if (epoch !== version) return;
      const ids = new Set(items.map(({ id }) => id));
      pending = pending.filter((draft) => !ids.has(draft.id));
      threads = [...threads, ...sent.items.filter((item) => !threads.some(({ id }) => id === item.id))];
      const outcome = review?.verdict === 'approve' ? 'Approval submitted.' : review?.verdict === 'request_changes' ? 'Changes requested.' : 'Review submitted.';
      const count = sent.items.length;
      const published = count ? `Published ${count} inline ${count === 1 ? 'comment' : 'comments'}.` : '';
      notice = review ? [outcome, published].filter(Boolean).join(' ') : published;
      if (review) onReviewSubmitted?.();
    });
  }

  $effect(() => {
    const id = pullId;
    const epoch = ++version;
    threads = [];
    replyDrafts = {};
    canComment = false;
    pending = [];
    canDiscuss = false;
    canVerdict = false;
    canSavePending = false;
    pendingBusy = false;
    pendingError = '';
    next = null;
    anchor = undefined;
    body = '';
    const isPublic = Boolean(publicRepoId);
    untrack(() => {
      void load(id, epoch);
      if (!isPublic) void loadPending(id, epoch, window.location.hash);

    });
    return () => { version++; };
  });

  function choose(path: string, side: ReviewSide, line: number, last: number) {
    if (saving) return;
    anchor = { path, side, start_line: line, end_line: line };
    end = line;
    limit = last;
    composerError = '';
    notice = '';
    void tick().then(() => composer?.focus());
  }

  async function cancelComment() {
    const origin = anchor;
    const { base, head } = comparison;
    anchor = undefined;
    body = '';
    await tick();
    if (!origin || anchor || base !== comparison.base || head !== comparison.head) return;
    const file = document.getElementById(reviewFileId(origin.path));
    if (!file || !diff?.contains(file)) return;
    // Split and unified layouts can replace the original button while editing.
    const line = file.querySelector<HTMLButtonElement>(
      `button[data-review-side="${origin.side}"][data-review-line="${origin.start_line}"]`,
    );
    (line ?? file).focus();
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    const asDraft = event.submitter?.getAttribute('value') === 'pending';
    if ((asDraft ? !canSavePending || pendingBusy : !canComment) || !anchor || !body.trim() || !end || end < anchor.start_line || end > limit || saving) return;
    const epoch = version;
    saving = true;
    composerError = '';
    try {
      const input = { anchor: { ...anchor, end_line: end }, base_revision: comparison.base, head_revision: comparison.head, body };
      if (asDraft) {
        pendingBusy = true;
        const item = await createReviewDraft(pullId, input);
        if (epoch !== version) return;
        pending = [...pending, item];
        notice = 'Pending comment saved privately.';
      } else {
        const item = await createReviewThread(pullId, input);
        if (epoch !== version) return;
        threads = [...threads, item];
        notice = 'Inline comment posted.';
      }
      anchor = undefined;
      body = '';
    } catch (cause) {
      if (epoch === version) composerError = cause instanceof Error ? cause.message : (asDraft ? 'Could not save your pending comment.' : 'Could not post your comment.');
    } finally {
      if (epoch === version) {
        saving = false;
        if (asDraft) pendingBusy = false;
      }
    }
  }

  function updated(thread: ReviewThread) {
    threads = threads.map((item) => item.id === thread.id ? thread : item);
  }

  const matches = (path: string, line: PatchLine) => anchor?.path === path && line[anchor.side] === anchor.start_line;
  let selectedPreviewFile = $state<string>();

  function chooseReviewLine() {
    if (composer) {
      void composer.focus();
      return;
    }
    diff?.querySelector<HTMLButtonElement>('button.diff-number')?.focus();
  }
</script>

{#if comparison.files.length}
  <fieldset class="layout-switch" aria-label="Diff layout">
    <legend>Diff layout</legend>
    <button type="button" aria-pressed={layout === 'unified'} onclick={() => { preferredLayout = 'unified'; }}>Unified</button>
    <button type="button" aria-pressed={layout === 'split'} onclick={() => { preferredLayout = 'split'; }}>Side by side</button>
    <button class="whitespace-toggle" type="button" aria-pressed={showWhitespace} onclick={() => { showWhitespace = !showWhitespace; }}>Show whitespace</button>
  </fieldset>
{/if}
{#if canComment}<p class="review-help">Select an old or new line number to start an inline thread. You can extend the selection within the same diff hunk. {#if canSavePending || canDiscuss || canVerdict}<button class="pending-shortcut" type="button" onclick={() => document.getElementById('pending-inline-review')?.focus()}>Pending comments</button>{/if}</p>{/if}
{#if notice}<p role="status">{notice}</p>{/if}
{#if error}<p role="alert">{error}</p><button type="button" onclick={() => load(pullId, version, next ?? 0)}>Retry threads</button>{/if}
{#if loading}<p role="status">Loading inline threads…</p>{/if}

{#snippet afterLine(path: string, line: PatchLine)}
  {@const items = [...(line.base ? inline.get(key(path, 'base', line.base)) ?? [] : []), ...(line.head ? inline.get(key(path, 'head', line.head)) ?? [] : [])]}
  {#if items.length || matches(path, line)}
    <div class="inline-content">
      {#each items as item (item.id)}
        <PullReviewThread {pullId} {publicRepoId} thread={item} canReply={canComment} changed={updated} draft={replyDrafts[item.id] ?? ''}
          draftChanged={(value) => { replyDrafts[item.id] = value; }} />
      {/each}
      {#if anchor && matches(path, line)}
        <form class="review-composer" onsubmit={submit}>
          <strong>{anchor.side === 'base' ? 'Old' : 'New'} line {anchor.start_line}</strong>
          {#if limit > anchor.start_line}
            <label>Through line <input type="number" bind:value={end} min={anchor.start_line} max={limit} required disabled={saving} /></label>
          {/if}
          <MarkdownComposer bind:this={composer} bind:value={body} label="Inline comment" required maxlength={16384} rows={3} disabled={saving} />
          {#if composerError}<p role="alert">{composerError}</p>{/if}
          <div class="actions">
            <button type="button" disabled={saving} onclick={cancelComment}>Cancel comment</button>
            {#if canSavePending}
              <button type="submit" value="pending" disabled={saving || pendingBusy || !body.trim()}>Save pending comment</button>
            {/if}
            <button type="submit" disabled={saving || !body.trim()}>Post inline comment</button>
          </div>
        </form>
      {/if}
    </div>
  {/if}
{/snippet}

{#snippet reviewControl(path: string, compact: boolean)}
  {#if canMark}
    <button type="button" class="review-mark" class:compact-mark={compact} aria-pressed={reviewed.has(path)}
      aria-label={`Reviewed: ${path}`} title={reviewed.has(path) ? 'Clear reviewed mark' : 'Mark as reviewed'}
      disabled={pendingFiles.has(path)} onclick={() => toggleReviewed(path)}>
      {#if reviewed.has(path)}<Icon name="check" />{:else}<span class="mark-empty" aria-hidden="true"></span>{/if}
      {#if !compact}<span>{reviewed.has(path) ? 'Reviewed' : 'Mark reviewed'}</span>{/if}
    </button>
  {/if}
{/snippet}

<div class="review-surface">
<div class="review-workspace" class:visual={layout === 'split'} class:has-files={comparison.files.length > 0} class:has-review={canSavePending || canDiscuss || canVerdict || pending.length > 0 || !!pendingError}>
  {#if canSavePending || canDiscuss || canVerdict || pending.length || pendingError}
    <aside class="review-rail" aria-label="Inline review">
      <PendingReviewComments items={pending} base={comparison.base} head={comparison.head} canSave={canSavePending}
        {canDiscuss} {canVerdict} canChooseLine={canSavePending && canComment && visibleKeys.size > 0} {chooseReviewLine}
        busy={pendingBusy} issue={pendingError} reload={loadPending} edit={saveEdit} {discard} {publish} />
    </aside>
  {/if}
  {#if comparison.files.length}
    <div class="review-file-nav">
      {#if progressReady}
        <div class="review-progress">
          <span role="status">Your review: {reviewedCount} of {totalFiles} {comparison.files_omitted ? 'shown ' : ''}files reviewed</span>
          <progress aria-label="Files you’ve reviewed for these revisions" value={reviewedCount} max={totalFiles}></progress>
          <small>Private to you, for these revisions.</small>
        </div>
      {:else if progressBusy}
        <p class="review-progress" role="status">Loading your review progress…</p>
      {:else if progressError}
        <div class="review-progress">
          <p role="alert">{progressError}</p>
          <button type="button" onclick={() => loadProgress(pullId, comparison.base, comparison.head, progressEpoch)}>Retry progress</button>
        </div>
      {/if}
      {#if fileError}<p class="review-progress" role="alert">{fileError}</p>{/if}
      {#snippet treeMark(path: string)}{@render reviewControl(path, true)}{/snippet}
      <PullChangedFiles files={comparison.files} fileHref={reviewFileHref} reviewControl={treeMark} selectFile={(path) => { selectedPreviewFile = path; }} />
    </div>
  {/if}
  <div class="review-diff" bind:this={diff}>
    {#snippet headerMark(path: string)}{@render reviewControl(path, false)}{/snippet}
    <DiffView autoUnreal={!publicRepoId} selectedUnreal={selectedPreviewFile} conflictReport={conflicts} files={comparison.files} assetComparison={comparison} chooseLine={canComment ? choose : undefined} {showWhitespace} {afterLine} {layout} fileId={reviewFileId} fileAction={headerMark} />
  </div>
</div>
</div>
{#if detached.length}
  <section class="detached" aria-label="Threads outside the displayed diff">
    <h3>Threads outside the displayed diff</h3>
    {#each detached as item (item.id)}
      <p>{item.anchor.path} · {current(item, comparison) ? 'Line not in the displayed diff' : `Previous revision ${item.head_revision.slice(0, 12)}`}</p>
      <PullReviewThread {pullId} {publicRepoId} thread={item} canReply={canComment} changed={updated} draft={replyDrafts[item.id] ?? ''}
          draftChanged={(value) => { replyDrafts[item.id] = value; }} />
    {/each}
  </section>
{/if}
{#if next !== null}<button type="button" disabled={loading} onclick={() => load(pullId, version, next ?? 0)}>Load more inline threads</button>{/if}

<style>
  button { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
  .layout-switch { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); border: 0; margin: 0 0 var(--space-3); padding: 0; }
  .layout-switch legend { margin-bottom: var(--space-1); font-weight: 600; }
  .layout-switch button[aria-pressed='true'] { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .review-surface { container-type: inline-size; min-width: 0; }
  .review-workspace { display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; gap: var(--space-4); }
  .review-rail { min-width: 0; }
  .review-diff { min-width: 0; }
  .review-diff :global(.diff-files) { margin-top: 0; }
  .review-file-nav { min-width: 0; max-height: 34vh; overflow: auto; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  @container (min-width: 48rem) {
    .review-workspace.has-files { --tree-width: clamp(18rem, 29cqi, 22rem); grid-template-columns: var(--tree-width) minmax(0, 1fr); }
    .review-workspace.has-review { grid-template-columns: minmax(0, 1fr) minmax(14rem, 17rem); }
    .review-file-nav { grid-area: 1 / 1; }
    .review-diff { grid-area: 1 / -2; }
    .has-review .review-diff { grid-area: 1 / 1; }
    .has-files.has-review .review-diff { grid-area: 2 / 1; }
    .review-rail { grid-area: 1 / 2 / span 2; position: sticky; top: 5rem; max-height: calc(100dvh - 6rem); overflow-y: auto; }
  }
  @container (min-width: 65rem) {
    .review-workspace.has-files.has-review { grid-template-columns: var(--tree-width) minmax(0, 1fr) minmax(14rem, 17rem); }
    .has-files.has-review .review-diff { grid-area: 1 / 2; }
    .has-files .review-rail { grid-area: 1 / 3; }
    .review-file-nav { position: sticky; top: 5rem; max-height: 65vh; }
  }
  @container (min-width: 48rem) {
    /* Two readable code panes take priority over a third sidebar. The file
       navigator remains above the comparison; pending review stays alongside it. */
    .visual.has-files { grid-template-columns: minmax(0, 1fr); }
    .visual.has-files.has-review { grid-template-columns: minmax(0, 1fr) minmax(14rem, 17rem); }
    .visual.has-files .review-file-nav { grid-area: 1 / 1; position: static; max-height: 14rem; }
    .visual.has-files .review-diff { grid-area: 2 / 1; }
    .visual.has-files .review-rail { grid-area: 1 / 2 / span 2; }
  }
  .review-progress { display: grid; margin: 0; padding: var(--space-3); gap: var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .review-progress p { margin: 0; }
  progress { width: 100%; height: 0.5rem; accent-color: var(--color-signal-1); }
  .review-mark { display: inline-flex; flex: none; gap: var(--space-1); align-items: center; justify-content: center; font: var(--type-caption) var(--font-ui); min-height: 2rem; }
  .review-mark[aria-pressed='true'] { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .review-mark :global(.icon), .mark-empty { width: 0.9rem; height: 0.9rem; box-sizing: border-box; }
  .mark-empty { border: var(--border-width) solid var(--color-line-2); border-radius: 3px; }
  .compact-mark { min-width: 2rem; padding: var(--space-1); border-color: transparent; background: transparent; }
  .compact-mark:enabled:hover { border-color: var(--color-line-2); }
  @media (max-width: 640px) { .compact-mark { min-width: 2.75rem; min-height: 2.75rem; } }
  .pending-shortcut { font: inherit; color: var(--color-signal-1); }
  .review-help { color: var(--color-ink-2); }
  .inline-content, .detached { display: grid; gap: var(--space-2); min-width: 0; padding: var(--space-2); }
  .detached { margin-block: var(--space-3); }
  .detached h3, .detached p { margin: 0; }
  .review-composer, label { display: grid; gap: var(--space-2); min-width: 0; }
  .review-composer { padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  input { width: 9em; box-sizing: border-box; max-width: 100%; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
</style>
