<script lang="ts">
  import {
    applyReviewSuggestion, createReviewSuggestion, fetchReviewSuggestion, type ReviewSuggestion,
  } from '$lib/api/review-suggestions';

  let { pullId, threadId }: { pullId: string; threadId: string } = $props();
  let expanded = $state(false);
  let suggestion = $state<ReviewSuggestion>();
  let replacement = $state('');
  let confirmed = $state(false);
  let busy = $state(false);
  let error = $state('');

  async function act(action: () => Promise<ReviewSuggestion>) {
    busy = true;
    error = '';
    try {
      suggestion = await action();
      confirmed = false;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Unable to update this suggestion.';
    } finally {
      busy = false;
    }
  }
</script>

<button type="button" aria-expanded={expanded} onclick={() => {
  expanded = !expanded;
  if (expanded && !busy) void act(() => fetchReviewSuggestion(pullId, threadId));
}}>{expanded ? 'Hide suggestion' : 'Code suggestion'}</button>
{#if expanded}
  <section class="suggestion" aria-label="Suggested code replacement">
    {#if error}<p role="alert">{error}</p>{/if}
    {#if busy}<p role="status">Working on the suggestion…</p>{/if}
    {#if suggestion?.exists}
      <strong>Suggested replacement</strong>
      {#if suggestion.replacement}<pre>{suggestion.replacement}</pre>{:else}<p>Delete the selected lines.</p>{/if}
      {#if suggestion.applied_revision}
        <p role="status">Applied as <code title={suggestion.applied_revision}>{suggestion.applied_revision.slice(0, 12)}</code>. Refresh the pull request’s source to review the new revision.</p>
      {:else if suggestion.can_apply}
        {#if confirmed}
          <p>This commits the replacement to the reviewed source branch only.</p>
          <button type="button" disabled={busy} onclick={() => { void act(() => applyReviewSuggestion(pullId, threadId)); }}>Confirm apply</button>
          <button type="button" disabled={busy} onclick={() => { confirmed = false; }}>Cancel</button>
        {:else}
          <button type="button" disabled={busy} onclick={() => { confirmed = true; }}>Apply suggestion</button>
        {/if}
      {/if}
    {:else if suggestion?.can_suggest}
      <form onsubmit={(event) => { event.preventDefault(); void act(() => createReviewSuggestion(pullId, threadId, replacement)); }}>
        <label>Replacement for the selected lines <textarea bind:value={replacement} maxlength="16384" rows="4" disabled={busy}></textarea></label>
        <small>Leave blank to suggest deleting those lines. The suggestion stays pinned to this revision.</small>
        <button type="submit" disabled={busy}>Post suggestion</button>
      </form>
    {:else if suggestion}
      <p>No suggestion was recorded for these lines.</p>
    {/if}
  </section>
{/if}

<style>
  .suggestion, form, label { display: grid; gap: var(--space-2); min-width: 0; }
  .suggestion { border-top: var(--border-width) solid var(--color-line-2); padding-top: var(--space-2); }
  pre, textarea { margin: 0; box-sizing: border-box; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-meta) var(--font-mono); }
  pre { overflow: auto; }
  textarea { width: 100%; }
  button { justify-self: start; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); }
</style>
