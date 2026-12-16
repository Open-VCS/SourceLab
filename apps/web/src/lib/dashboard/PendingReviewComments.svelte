<script lang="ts">
  import { tick } from 'svelte';
  import MarkdownComposer from '$lib/components/MarkdownComposer.svelte';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import type { ReviewDraft, ReviewSubmission } from '$lib/api/review-threads';

  let { items, base, head, canSave, canDiscuss, canVerdict, canChooseLine, chooseReviewLine, busy, issue, reload, edit, discard, publish }: {
    items: ReviewDraft[];
    base: string;
    head: string;
    canSave: boolean;
    canDiscuss: boolean;
    canVerdict: boolean;
    canChooseLine: boolean;
    chooseReviewLine: () => void;
    busy: boolean;
    issue: string;
    reload: () => Promise<void>;
    edit: (item: ReviewDraft, body: string) => Promise<boolean>;
    discard: (id: string) => Promise<boolean>;
    publish: (items: ReviewDraft[], review?: ReviewSubmission) => Promise<boolean>;
  } = $props();
  let editing = $state<string>();
  let editBody = $state('');
  let composing = $state(false);
  let choosingLine = $state(false);
  let outcome = $state<ReviewSubmission['verdict']>('comment');
  let summary = $state('');
  let heading = $state<HTMLHeadingElement>();
  let startButton = $state<HTMLButtonElement>();
  const current = (item: ReviewDraft) => item.base_revision === base && item.head_revision === head;
  const ready = $derived(items.filter(current));
  const editingCurrent = $derived(ready.some(({ id }) => id === editing));

  const canSubmit = $derived(outcome === 'comment'
    ? (summary.trim() ? canDiscuss : ready.length > 0 && canSave)
    : canVerdict);

  async function openComposer() {
    choosingLine = false;
    composing = true;
    await tick();
    heading?.focus();
  }

  async function continueReview() {
    composing = false;
    choosingLine = canChooseLine;
    if (canChooseLine) chooseReviewLine();
    else {
      await tick();
      startButton?.focus();
    }
  }

  async function submitReview(event: SubmitEvent) {
    event.preventDefault();
    if (!canSubmit || editingCurrent || busy) return;
    const review = outcome !== 'comment' || summary.trim()
      ? { verdict: outcome, body: summary, base_revision: base, head_revision: head }
      : undefined;
    if (await publish(canSave ? ready : [], review)) {
      composing = false;
      summary = '';
      outcome = 'comment';
      await tick();
      startButton?.focus();
    }
  }

  async function save(event: SubmitEvent, item: ReviewDraft) {
    event.preventDefault();
    if (!editBody.trim() || busy) return;
    if (await edit(item, editBody)) editing = undefined;
  }
</script>

{#if items.length || issue || canSave || canDiscuss || canVerdict}
  <section id="pending-inline-review" tabindex="-1" class="pending" aria-labelledby="pending-review-title">
    {#if composing}
      <h3 tabindex="-1" bind:this={heading}>Submit your review</h3>
      <form class="submission" onsubmit={submitReview}>
        <fieldset>
          <legend>Review outcome</legend>
          <label class="choice"><input type="radio" name="review-outcome" value="comment" bind:group={outcome} disabled={busy} /> Comment</label>
          {#if canVerdict}
            <label class="choice"><input type="radio" name="review-outcome" value="approve" bind:group={outcome} disabled={busy} /> Approve</label>
            <label class="choice"><input type="radio" name="review-outcome" value="request_changes" bind:group={outcome} disabled={busy} /> Request changes</label>
          {/if}
        </fieldset>
        <MarkdownComposer bind:value={summary} label="Summary (optional)" maxlength={16384} rows={3}
          disabled={busy || (outcome === 'comment' && !canDiscuss)} />
        {#if ready.length}
          <p>{ready.length} pending {ready.length === 1 ? 'comment will' : 'comments will'} be published with this review.</p>
        {/if}
        <div class="actions">
          <button class="primary" type="submit" disabled={busy || !canSubmit || editingCurrent}>Submit review</button>
          <button type="button" disabled={busy} onclick={() => void continueReview()}>Continue review</button>
        </div>
      </form>
    {:else if canSave || canDiscuss || canVerdict}
      <button class="primary" type="button" bind:this={startButton} disabled={busy} onclick={() => void openComposer()}>
        {ready.length || summary || choosingLine ? 'Finish review' : 'Start review'}
      </button>
    {/if}
    <h3 id="pending-review-title">Pending inline comments <span>{items.length}</span></h3>
    <p>Pending comments are private until you submit your review.</p>
    {#if issue}
      <p class="error" role="alert">{issue}</p>
      <button type="button" disabled={busy} onclick={() => void reload()}>Reload pending comments</button>
    {/if}
    {#if !items.length && !issue}<p>No pending comments.</p>{/if}
    {#if choosingLine}<p role="status">Choose a diff line, write a comment, then select Save pending comment.</p>{/if}
    {#if items.length}
      <ul>
        {#each items as item (item.id)}
          {@const isCurrent = current(item)}
          <li>
            <div class="item-header">
              <code>{item.anchor.path}</code>
              <span>{item.anchor.side === 'base' ? 'Old' : 'New'} {item.anchor.start_line === item.anchor.end_line
                ? `line ${item.anchor.start_line}` : `lines ${item.anchor.start_line}–${item.anchor.end_line}`}</span>
              {#if !isCurrent}<strong>Older revision</strong>{/if}
            </div>
            {#if editing === item.id && isCurrent && canSave}
              <form onsubmit={(event) => void save(event, item)}>
                <MarkdownComposer bind:value={editBody} label="Pending comment" required rows={3} maxlength={16384} disabled={busy} />
                <div class="actions">
                  <button type="button" disabled={busy} onclick={() => { editing = undefined; }}>Cancel editing</button>
                  <button type="submit" disabled={busy || !editBody.trim()}>Save edit</button>
                </div>
              </form>
            {:else}
              {#if isCurrent && canSave}
                <MarkdownView compact source={item.body} />
              {:else}
                <p class="draft-body">{item.body}</p>
              {/if}
              {#if !isCurrent}<p>Copy this comment before discarding it if you want to place it on the current diff.</p>{/if}
              <div class="actions">
                {#if isCurrent && canSave}
                  <button type="button" disabled={busy} onclick={() => { editing = item.id; editBody = item.body; }}>Edit pending comment</button>
                {/if}
                <button type="button" disabled={busy} onclick={() => void discard(item.id)}>Discard pending comment</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<style>
  .pending { min-width: 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); }
  h3 { margin: var(--space-2) 0 0; font: 650 var(--type-subheading) var(--font-ui); }
  h3 span { padding: 0 var(--space-2); border-radius: var(--radius-pill); background: var(--color-surface-2); }
  fieldset { min-width: 0; display: grid; gap: var(--space-1); margin: var(--space-2) 0 0; padding: 0; border: 0; }
  legend { font-weight: 600; margin-bottom: var(--space-1); }
  label.choice { display: flex; align-items: center; gap: var(--space-2); margin: 0; }
  li, form { display: grid; gap: var(--space-2); min-width: 0; }
  .submission { padding-bottom: var(--space-3); margin-bottom: var(--space-3); border-bottom: var(--border-width) solid var(--color-line-1); }
  .pending button { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
  p { color: var(--color-ink-2); margin: var(--space-2) 0; }
  .error { color: var(--color-status-error); }
  ul { list-style-type: none; display: grid; gap: var(--space-2); margin: var(--space-3) 0; padding: 0; }
  li { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-2); }
  .draft-body { white-space: pre-wrap; overflow-wrap: anywhere; color: var(--color-ink-1); }
  .actions, .item-header { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; }
  .item-header { overflow-wrap: anywhere; font: var(--type-caption) var(--font-ui); }
  .item-header code { min-width: 0; overflow-wrap: anywhere; }
  .item-header strong { color: var(--color-status-attention); }
  .primary { color: var(--color-signal-1); background: var(--color-surface-selected); }
</style>
