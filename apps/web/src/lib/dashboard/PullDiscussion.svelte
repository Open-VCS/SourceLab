<script lang="ts">
  import { untrack } from 'svelte';
  import {
    approvePreparedOwnerMerge,
    type PreparedOwnerPin,
    fetchPullDiscussion,
    type PullDiscussionDraft,
    type PullDiscussionEvent,
    type PullDiscussionPage,
    postPullDiscussion,
  } from '$lib/api/work';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import { formatDateTime } from '$lib/format-date';
  import WorkIcon from './WorkIcon.svelte';

  let { pullId, pullState, headRevision, externalBusy = false, refreshToken = 0, onReviewSubmitted }: {
    pullId: string; pullState?: string; headRevision?: string; externalBusy?: boolean; refreshToken?: number; onReviewSubmitted?: () => void;
  } = $props();

  let preparedApproval = $state<PreparedOwnerPin>();
  let events = $state<PullDiscussionEvent[]>([]);
  let submitted = $state<PullDiscussionEvent[]>([]);
  let nextOffset = $state<number | null>(null);
  let permissions = $state<{ comment: boolean; review: boolean }>();
  let summary = $state<PullDiscussionPage['summary']>();
  let body = $state('');
  let preview = $state(false);
  let loading = $state(true);
  let submitting = $state(false);
  let loadError = $state('');
  let mutationError = $state('');
  let status = $state('');
  let staleSummary = $state(false);
  let generation = 0;
  let currentPull = '';

  const thread = $derived({ id: pullId, state: pullState, head: headRevision, refreshToken });
  const latestUnloaded = $derived(submitted.filter((event) => !events.some((item) => event.id === item.id)));

  function applyMetadata(page: PullDiscussionPage): void {
    summary = page.summary;
    preparedApproval = page.prepared_owner_approval;
    permissions = { comment: page.can_comment, review: page.can_review };
    staleSummary = false;
  }

  async function load(id: string, epoch: number, offset = 0): Promise<void> {
    loading = true;
    loadError = '';
    try {
      const page = await fetchPullDiscussion(id, offset);
      if (epoch !== generation) return;
      const seen = new Set(events.map((item) => item.id));
      events = offset === 0 ? page.items : [...events, ...page.items.filter((item) => !seen.has(item.id))];
      nextOffset = page.next_offset;
      applyMetadata(page);
    } catch {
      if (epoch === generation) loadError = 'Could not load the discussion. Try again.';
    } finally {
      if (epoch === generation) loading = false;
    }
  }

  $effect(() => {
    const { id } = thread;
    const epoch = ++generation;
    events = [];
    submitted = [];
    nextOffset = null;
    summary = undefined;
    preparedApproval = undefined;
    if (currentPull !== id) {
      permissions = undefined;
      body = '';
      preview = false;
      currentPull = id;
    }
    submitting = false;
    mutationError = '';
    status = '';
    staleSummary = false;
    untrack(() => { void load(id, epoch); });
    return () => { generation++; };
  });

  async function refreshSummary(id: string, epoch: number): Promise<void> {
    try {
      const latest = await fetchPullDiscussion(id);
      if (epoch === generation) applyMetadata(latest);
    } catch {
      if (epoch === generation) staleSummary = true;
    }
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!permissions || submitting || loading || externalBusy) return;
    const choice = event.submitter instanceof HTMLButtonElement ? event.submitter.value : 'comment';
    const verdict: PullDiscussionDraft['verdict'] =
      choice === 'approve' || choice === 'request_changes' ? choice : 'comment';
    const text = body.trim();
    if (verdict === 'comment' ? !permissions.comment || !text : !permissions.review) return;
    const id = pullId;
    const epoch = generation;
    submitting = true;
    mutationError = '';
    status = '';
    try {
      const entry = await postPullDiscussion(id, {
        kind: verdict === 'comment' ? 'comment' : 'review',
        body: text,
        verdict,
        ...(verdict !== 'comment' && headRevision ? { head_revision: headRevision } : {}),
      });
      if (epoch !== generation) return;
      submitted = [...submitted, entry];
      body = '';
      preview = false;
      status = verdict === 'comment' ? 'Comment posted.' : verdict === 'approve' ? 'Approval submitted.' : 'Changes requested.';
      if (verdict !== 'comment') onReviewSubmitted?.();
      await refreshSummary(id, epoch);
    } catch (cause: unknown) {
      if (epoch === generation) {
        mutationError = cause instanceof Error ? cause.message : 'Could not post to the discussion. Try again.';
      }
    } finally {
      if (epoch === generation) submitting = false;
    }
  }

  async function approvePrepared(): Promise<void> {
    if (!preparedApproval || submitting || loading || externalBusy) return;
    const pin = preparedApproval;
    const id = pullId;
    const epoch = generation;
    submitting = true;
    mutationError = '';
    status = '';
    try {
      await approvePreparedOwnerMerge(id, pin);
      if (epoch !== generation) return;
      await load(id, epoch);
      if (epoch === generation) {
        preparedApproval = undefined;
        status = 'Approval submitted for the prepared merge.';
        onReviewSubmitted?.();
      }
    } catch (cause: unknown) {
      if (epoch === generation) mutationError = cause instanceof Error ? cause.message : 'Could not submit the approval.';
    } finally {
      if (epoch === generation) submitting = false;
    }
  }

  function eventLabel(event: PullDiscussionEvent): string {
    if (event.kind === 'comment') return 'commented';
    switch (event.verdict) {
      case 'approve': return 'approved';
      case 'request_changes': return 'requested changes';
      default: return 'submitted a review';
    }
  }
</script>

{#snippet entry(item: PullDiscussionEvent)}
  <li class="entry">
    <div class="entry-symbol"><WorkIcon kind={item.kind === 'comment' ? 'comment' : 'check'} /></div>
    <div class="entry-card">
      <div class="entry-meta">
        <p><strong>{item.author}</strong> {eventLabel(item)}</p>
        <time datetime={item.occurred_at}>{formatDateTime(item.occurred_at)}</time>
      </div>
      {#if item.body}<MarkdownView source={item.body} />{/if}
    </div>
  </li>
{/snippet}

<section class="discussion" aria-labelledby="pull-discussion-title">
  <div class="heading">
    <h2 id="pull-discussion-title">Discussion</h2>
    {#if summary}
      <ul class="summary" aria-label="Current review decisions">
        <li class="approved"><WorkIcon kind="check" /> {summary.approved} approved</li>
        <li class="changes">{summary.changes_requested} changes requested</li>
      </ul>
    {/if}
  </div>

  {#if preparedApproval}
    <p>This merge is prepared. An eligible Code Owner can approve the unchanged source and candidate without editing the discussion.</p>
    <button type="button" disabled={submitting || loading || externalBusy} onclick={() => void approvePrepared()}>
      Approve prepared merge as Code Owner
    </button>
  {/if}

  {#if staleSummary}
    <p class="notice" role="status">Review counts could not be refreshed.
      <button type="button" onclick={() => void refreshSummary(pullId, generation)}>Refresh review counts</button>
    </p>
  {/if}

  {#if events.length}
    <ol class="timeline" aria-label="Conversation">
      {#each events as item (item.id)}{@render entry(item)}{/each}
    </ol>
  {:else if !loading && !loadError && submitted.length === 0}
    <p class="notice">No comments or reviews yet.</p>
  {/if}

  {#if loadError}
    <div class="notice error" role="alert">
      <p>{loadError}</p>
      <button type="button" onclick={() => void load(pullId, generation, nextOffset ?? 0)}>Retry</button>
    </div>
  {:else if loading}
    <p class="notice" role="status">Loading discussion…</p>
  {:else if nextOffset !== null}
    <button type="button" class="load-more" disabled={submitting} onclick={() => void load(pullId, generation, nextOffset ?? 0)}>
      {latestUnloaded.length ? 'Load earlier entries' : 'Load more discussion'}
    </button>
  {/if}

  {#if latestUnloaded.length}
    <ol class="timeline" aria-label="Your recent submissions">
      {#each latestUnloaded as item (item.id)}{@render entry(item)}{/each}
    </ol>
  {/if}

  {#if permissions?.comment || permissions?.review}
    <form class="composer" onsubmit={submit}>
      <div class="compose-heading">
        <label for="pull-discussion-text">{permissions.review ? 'Write a comment or review' : 'Write a comment'}</label>
        <fieldset class="modes" aria-label="Markdown mode">
          <button type="button" aria-pressed={!preview} onclick={() => preview = false}>Write</button>
          <button type="button" aria-pressed={preview} onclick={() => preview = true}>Preview</button>
        </fieldset>
      </div>
      {#if preview}
        <section class="preview" aria-label="Markdown preview">
          {#if body.trim()}<MarkdownView source={body} />
          {:else}<p class="notice">Nothing to preview yet.</p>{/if}
        </section>
      {/if}
      <textarea id="pull-discussion-text" class:hide={preview} value={body} oninput={(event) => { body = event.currentTarget.value; }}
        placeholder="Leave feedback using Markdown…" maxlength="16384" rows="4" aria-describedby="pull-discussion-help"></textarea>
      <p class="help" id="pull-discussion-help">Markdown is supported.{#if permissions.review} A message is optional for a review decision.{/if}</p>
      <div class="composer-actions">
        {#if permissions.comment}<button class="primary" type="submit" value="comment" disabled={submitting || loading || externalBusy || !body.trim()}>Comment</button>{/if}
        {#if permissions.review}
          <button class="approve-action" type="submit" value="approve" disabled={submitting || loading || externalBusy}><WorkIcon kind="check" /> Approve</button>
          <button class="change-action" type="submit" value="request_changes" disabled={submitting || loading || externalBusy}>Request changes</button>
        {/if}
      </div>
      {#if mutationError}<p class="notice error" role="alert">{mutationError}</p>{/if}
      {#if submitting}<p class="notice" role="status">Submitting…</p>
      {:else if status}<p class="notice" role="status">{status}</p>{/if}
    </form>
  {:else if !loading && body.trim()}
    <div class="composer">
      <label for="pull-discussion-text">Unsent Markdown draft</label>
      <p class="notice">This pull request no longer accepts your submission. You can copy your draft below.</p>
      <textarea id="pull-discussion-text" readonly value={body} rows="4"></textarea>
    </div>
  {/if}
</section>

<style>
  .discussion { min-width: 0; margin-block: var(--space-4); }
  .heading, .entry-meta, .compose-heading, .composer-actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .heading, .entry-meta, .compose-heading { justify-content: space-between; }
  .heading { padding-block: var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  .summary { display: flex; flex-wrap: wrap; gap: var(--space-2); padding: 0; margin: 0; list-style: none; font: 600 var(--type-caption) var(--font-ui); }
  .summary li { display: flex; align-items: center; gap: var(--space-1); padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); }
  .approved { color: var(--color-signal-1); }
  .changes { color: var(--color-status-attention); }
  .notice, .help { margin: var(--space-2) 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .error { color: var(--color-status-error); }
  .notice p { margin: 0 0 var(--space-2); }
  .timeline { list-style: none; margin: var(--space-3) 0; padding: 0; }
  .entry { display: grid; position: relative; grid-template-columns: 26px minmax(0, 1fr); gap: var(--space-2); padding-bottom: var(--space-3); scroll-margin-top: var(--space-6); }
  .entry:not(:last-child)::before { content: ''; position: absolute; left: 12px; top: 0; bottom: 0; border-left: var(--border-width) solid var(--color-line-2); }
  .entry-symbol { position: relative; z-index: 1; display: grid; place-items: center; width: 25px; height: 25px; margin-top: var(--space-1); border: var(--border-width) solid var(--color-line-2); border-radius: 50%; background: var(--color-surface-3); color: var(--color-ink-2); font-size: 13px; }
  .entry-card { min-width: 0; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .entry-meta { padding: var(--space-2) var(--space-3); background: var(--color-surface-2); border-radius: var(--radius-panel) var(--radius-panel) 0 0; color: var(--color-ink-2); }
  .entry-meta p { margin: 0; overflow-wrap: anywhere; font: var(--type-meta) var(--font-ui); }
  strong { color: var(--color-ink-1); }
  time { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .entry-card :global(.markdown-body), .preview :global(.markdown-body) { max-width: 100%; padding: var(--space-3); }
  .entry-card :global(.markdown-body > :last-child), .preview :global(.markdown-body > :last-child) { margin-bottom: 0; }
  .composer { display: grid; min-width: 0; gap: var(--space-2); margin-top: var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  label { font: 650 var(--type-meta) var(--font-ui); }
  textarea, .preview { width: 100%; min-width: 0; min-height: 104px; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); }
  textarea { resize: vertical; padding: var(--space-2); font: var(--type-body) var(--font-ui); }
  .preview > p { margin: var(--space-3); }
  .hide { display: none; }
  .help { margin: 0; }
  button { display: inline-flex; align-items: center; gap: var(--space-1); min-height: 36px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); cursor: pointer; }
  button:not(:disabled):hover { background: var(--color-surface-3); }
  button:disabled { opacity: .6; cursor: not-allowed; }
  .modes { display: flex; gap: var(--space-1); padding: 0; margin: 0; border: 0; }
  .modes button[aria-pressed="true"], .primary { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .approve-action { color: var(--color-signal-1); }
  .change-action { color: var(--color-status-attention); }
  .load-more { margin-bottom: var(--space-1); }
</style>
