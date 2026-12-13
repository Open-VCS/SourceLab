<script lang="ts">
  import {
    createReviewReply, fetchReviewReplies, setReviewThreadResolved,
    type ReviewReply, type ReviewThread,
  } from '$lib/api/review-threads';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import PullReviewSuggestion from './PullReviewSuggestion.svelte';

  let { pullId, thread, canReply, changed, draft, draftChanged }: {
    pullId: string; thread: ReviewThread; canReply: boolean; changed: (thread: ReviewThread) => void;
    draft: string; draftChanged: (value: string) => void;
  } = $props();
  let expanded = $state(false);
  let loaded = $state(false);
  let replies = $state<ReviewReply[]>([]);
  let next = $state<number | null>(null);
  let busy = $state(false);
  let error = $state('');

  const range = $derived(thread.anchor.start_line === thread.anchor.end_line
    ? `line ${thread.anchor.start_line}` : `lines ${thread.anchor.start_line}–${thread.anchor.end_line}`);

  async function load(offset = 0) {
    busy = true;
    error = '';
    try {
      const page = await fetchReviewReplies(pullId, thread.id, offset);
      if (offset === 0) replies = page.items;
      else replies = [...replies, ...page.items.filter((item) => !replies.some(({ id }) => id === item.id))];
      next = page.next_offset;
      loaded = true;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not load replies.';
    } finally {
      busy = false;
    }
  }

  async function reply(event: SubmitEvent) {
    event.preventDefault();
    if (!canReply || busy || !draft.trim()) return;
    busy = true;
    error = '';
    try {
      const saved = await createReviewReply(pullId, thread.id, draft.trim());
      replies = [...replies, saved];
      draftChanged('');
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not post the reply.';
    } finally {
      busy = false;
    }
  }

  async function resolve() {
    busy = true;
    error = '';
    try {
      const status = await setReviewThreadResolved(pullId, thread.id, !thread.resolved_at);
      changed({ ...thread, ...status });
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not update the thread.';
    } finally {
      busy = false;
    }
  }
</script>

<article class="review-thread" aria-label={`Review thread on ${thread.anchor.path}, ${range}`}>
  <header>
    <strong>{thread.author}</strong>
    <span>{thread.anchor.side === 'base' ? 'Old' : 'New'} {range}</span>
    {#if thread.resolved_at}<span class="resolved">Resolved</span>{/if}
  </header>
  <MarkdownView compact source={thread.body} />
  <div class="thread-actions">
    <button type="button" aria-expanded={expanded} onclick={() => { expanded = !expanded; if (expanded && !loaded && !busy) void load(); }}>
      {expanded ? 'Hide replies' : 'Show replies'}
    </button>
    {#if thread.can_resolve}
      <button type="button" disabled={busy} onclick={resolve}>{thread.resolved_at ? 'Reopen thread' : 'Resolve thread'}</button>
    {/if}
  </div>
  {#if thread.anchor.side === 'head'}<PullReviewSuggestion {pullId} threadId={thread.id} />{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if expanded}
    {#if !loaded}
      {#if busy}<p role="status">Loading replies…</p>
      {:else}<button type="button" onclick={() => load()}>Retry replies</button>{/if}
    {:else}
      {#each replies as item (item.id)}
        <div class="reply"><strong>{item.author}</strong><MarkdownView compact source={item.body} /></div>
      {/each}
      {#if next !== null}<button type="button" disabled={busy} onclick={() => load(next ?? 0)}>Load more replies</button>{/if}
      {#if canReply}
        <form onsubmit={reply}>
          <label>Reply <textarea value={draft} oninput={(event) => draftChanged(event.currentTarget.value)} required maxlength="16384" rows="2" disabled={busy}></textarea></label>
          <button type="submit" disabled={busy || !draft.trim()}>Post reply</button>
        </form>
      {:else if !replies.length}<p>No replies yet.</p>{/if}
    {/if}
  {/if}
</article>

<style>
  .review-thread { display: grid; gap: var(--space-2); min-width: 0; white-space: normal; overflow-wrap: anywhere; padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  header, .thread-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  header span { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .resolved { padding-inline: var(--space-2); border-radius: var(--radius-pill); background: var(--color-surface-3); }
  .reply { border-top: var(--border-width) solid var(--color-line-2); padding-top: var(--space-2); }
  form, label { display: grid; gap: var(--space-2); min-width: 0; }
  textarea { box-sizing: border-box; width: 100%; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: inherit; }
  button { justify-self: start; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
</style>
