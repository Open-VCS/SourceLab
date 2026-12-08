<script lang="ts">
  import { tick, untrack } from 'svelte';
  import type { CompareResponse } from '$lib/api/lore';
  import { createReviewThread, fetchReviewThreads, type ReviewAnchor, type ReviewThread } from '$lib/api/review-threads';
  import DiffView from '$lib/components/DiffView.svelte';
  import { reviewFileHref, reviewFileId, reviewPatchLines, type PatchLine, type ReviewSide } from '$lib/repositories/review-patch';
  import PullReviewThread from './PullReviewThread.svelte';
  import PullChangedFiles from './PullChangedFiles.svelte';

  let { pullId, comparison }: { pullId: string; comparison: CompareResponse } = $props();
  let layout = $state<'unified' | 'split'>('unified');
  let replyDrafts = $state<Record<string, string>>({});
  let threads = $state<ReviewThread[]>([]);
  let canComment = $state(false);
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
  let textarea = $state<HTMLTextAreaElement>();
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

  async function load(id: string, epoch: number, offset = 0) {
    loading = true;
    error = '';
    try {
      const result = await fetchReviewThreads(id, offset);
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

  $effect(() => {
    const id = pullId;
    const epoch = ++version;
    threads = [];
    replyDrafts = {};
    canComment = false;
    next = null;
    anchor = undefined;
    body = '';
    untrack(() => void load(id, epoch));
    return () => { version++; };
  });

  function choose(path: string, side: ReviewSide, line: number, last: number) {
    if (saving) return;
    anchor = { path, side, start_line: line, end_line: line };
    end = line;
    limit = last;
    composerError = '';
    notice = '';
    void tick().then(() => textarea?.focus());
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!canComment || !anchor || !body.trim() || !end || end < anchor.start_line || end > limit || saving) return;
    const epoch = version;
    saving = true;
    composerError = '';
    try {
      const item = await createReviewThread(pullId, { anchor: { ...anchor, end_line: end }, base_revision: comparison.base, head_revision: comparison.head, body });
      if (epoch !== version) return;
      threads = [...threads, item];
      anchor = undefined;
      body = '';
      notice = 'Inline comment posted.';
    } catch (cause) {
      if (epoch === version) composerError = cause instanceof Error ? cause.message : 'Could not post your comment.';
    } finally {
      if (epoch === version) saving = false;
    }
  }

  function updated(thread: ReviewThread) {
    threads = threads.map((item) => item.id === thread.id ? thread : item);
  }

  const matches = (path: string, line: PatchLine) => anchor?.path === path && line[anchor.side] === anchor.start_line;
</script>

{#if comparison.files.length}
  <fieldset class="layout-switch" aria-label="Diff layout">
    <legend>Diff layout</legend>
    <button type="button" aria-pressed={layout === 'unified'} onclick={() => { layout = 'unified'; }}>Unified</button>
    <button type="button" aria-pressed={layout === 'split'} onclick={() => { layout = 'split'; }}>Side by side</button>
  </fieldset>
{/if}
{#if canComment}<p class="review-help">Select an old or new line number to start an inline thread. You can extend the selection within the same diff hunk.</p>{/if}
{#if notice}<p role="status">{notice}</p>{/if}
{#if error}<p role="alert">{error}</p><button type="button" onclick={() => load(pullId, version, next ?? 0)}>Retry threads</button>{/if}
{#if loading}<p role="status">Loading inline threads…</p>{/if}

{#snippet afterLine(path: string, line: PatchLine)}
  {@const items = [...(line.base ? inline.get(key(path, 'base', line.base)) ?? [] : []), ...(line.head ? inline.get(key(path, 'head', line.head)) ?? [] : [])]}
  {#if items.length || matches(path, line)}
    <div class="inline-content">
      {#each items as item (item.id)}
        <PullReviewThread {pullId} thread={item} canReply={canComment} changed={updated} draft={replyDrafts[item.id] ?? ''}
          draftChanged={(value) => { replyDrafts[item.id] = value; }} />
      {/each}
      {#if anchor && matches(path, line)}
        <form class="review-composer" onsubmit={submit}>
          <strong>{anchor.side === 'base' ? 'Old' : 'New'} line {anchor.start_line}</strong>
          {#if limit > anchor.start_line}
            <label>Through line <input type="number" bind:value={end} min={anchor.start_line} max={limit} required disabled={saving} /></label>
          {/if}
          <label>Inline comment <textarea bind:this={textarea} bind:value={body} required maxlength="16384" rows="3" disabled={saving}></textarea></label>
          {#if composerError}<p role="alert">{composerError}</p>{/if}
          <div class="actions">
            <button type="button" disabled={saving} onclick={() => { anchor = undefined; body = ''; }}>Cancel comment</button>
            <button type="submit" disabled={saving || !body.trim()}>Post inline comment</button>
          </div>
        </form>
      {/if}
    </div>
  {/if}
{/snippet}

<div class="review-workspace" class:has-files={comparison.files.length > 0}>
  {#if comparison.files.length}
    <div class="review-file-nav">
      <PullChangedFiles files={comparison.files} fileHref={reviewFileHref} />
    </div>
  {/if}
  <div class="review-diff">
    <DiffView files={comparison.files} chooseLine={canComment ? choose : undefined} {afterLine} {layout} fileId={reviewFileId} />
  </div>
</div>
{#if detached.length}
  <section class="detached" aria-label="Threads outside the displayed diff">
    <h3>Threads outside the displayed diff</h3>
    {#each detached as item (item.id)}
      <p>{item.anchor.path} · {current(item, comparison) ? 'Line not in the displayed diff' : `Previous revision ${item.head_revision.slice(0, 12)}`}</p>
      <PullReviewThread {pullId} thread={item} canReply={canComment} changed={updated} draft={replyDrafts[item.id] ?? ''}
          draftChanged={(value) => { replyDrafts[item.id] = value; }} />
    {/each}
  </section>
{/if}
{#if next !== null}<button type="button" disabled={loading} onclick={() => load(pullId, version, next ?? 0)}>Load more inline threads</button>{/if}

<style>
  .layout-switch { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); border: 0; margin: 0 0 var(--space-3); padding: 0; }
  .layout-switch legend { margin-bottom: var(--space-1); font-weight: 600; }
  .layout-switch button[aria-pressed='true'] { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .review-workspace { display: grid; align-items: start; gap: var(--space-4); }
  .review-workspace.has-files { grid-template-columns: minmax(10rem, 16rem) minmax(0, 1fr); }
  .review-diff { min-width: 0; }
  .review-diff :global(.diff-files) { margin-top: 0; }
  .review-file-nav { min-width: 0; position: sticky; top: 5rem; max-height: 65vh; overflow: auto; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  @media (max-width: 860px) {
    .review-workspace.has-files { grid-template-columns: minmax(0, 1fr); }
    .review-file-nav { position: static; max-height: 34vh; }
  }
  .review-help { color: var(--color-ink-2); }
  .inline-content, .detached { display: grid; gap: var(--space-2); min-width: 0; padding: var(--space-2); }
  .detached { margin-block: var(--space-3); }
  .detached h3, .detached p { margin: 0; }
  .review-composer, label { display: grid; gap: var(--space-2); min-width: 0; }
  .review-composer { padding: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  textarea, input { box-sizing: border-box; max-width: 100%; color: var(--color-ink-1); background: var(--color-surface-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
  input { width: 9em; }
  button { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
</style>
