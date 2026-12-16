<script lang="ts">
  import type { Snippet } from 'svelte';
  import MarkdownComposer from './MarkdownComposer.svelte';

  type Props = {
    value: string;
    label?: string;
    help?: string;
    maxlength?: number;
    submitting: boolean;
    blocked?: boolean;
    canComment?: boolean;
    error?: string | null;
    status?: string;
    onsubmit: (event: SubmitEvent) => Promise<void>;
    children?: Snippet;
  };

  let {
    value = $bindable(), label = 'Add a comment', help, maxlength,
    submitting, blocked = false, canComment = true, error, status, onsubmit, children,
  }: Props = $props();
  let preview = $state(false);

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (submitting || blocked) return;
    await onsubmit(event);
    if (!value && !error) preview = false;
  }
</script>

<form class="comment-form" onsubmit={submit}>
  <MarkdownComposer bind:value bind:preview {label} {maxlength} {help} rows={4}
    previewLabel="Markdown preview" placeholder="Leave a comment" disabled={submitting} />
  {#if error}<p role="alert">{error}</p>{/if}
  {#if submitting}<p role="status">Submitting…</p>
  {:else if status}<p role="status">{status}</p>{/if}
  <div class="actions">
    {@render children?.()}
    {#if canComment}
      <button type="submit" value="comment" disabled={submitting || blocked || !value.trim()}>Comment</button>
    {/if}
  </div>
</form>

<style>
  .comment-form { display: grid; min-width: 0; gap: var(--space-3); padding: var(--space-5); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .actions { display: flex; align-items: center; justify-content: flex-end; gap: var(--space-2); flex-wrap: wrap; }
  p { margin: 0; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  p[role="alert"] { color: var(--color-status-error); }
  button { min-height: 38px; padding: var(--space-2) var(--space-4); border: var(--border-width) solid var(--color-signal-1); border-radius: var(--radius-control); color: var(--color-surface-1); background: var(--color-signal-1); font: 500 var(--type-body) var(--font-ui); cursor: pointer; }
  button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  button:disabled { opacity: .6; cursor: not-allowed; }
  button:not(:disabled):hover { background: var(--color-signal-2); border-color: var(--color-signal-2); }
</style>
