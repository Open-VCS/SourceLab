<script lang="ts">
  import type { Snippet } from 'svelte';

  let { title, titleId, error, children }: {
    title: string;
    titleId: string;
    error?: string | null;
    children: Snippet;
  } = $props();
</script>

<section class="auth-page" aria-labelledby={titleId}>
  <div class="auth-card">
    <h1 id={titleId}>{title}</h1>
    {#if error}
      <div class="auth-error" role="alert" aria-live="assertive">{error}</div>
    {/if}
    {@render children()}
  </div>
</section>

<style>
  .auth-page {
    display: flex;
    justify-content: center;
    padding: var(--space-20) var(--space-6);
  }

  .auth-card {
    width: 100%;
    max-width: 400px;
    padding: var(--space-8);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }

  h1 {
    margin: 0 0 var(--space-6);
    font: 650 var(--type-heading) var(--font-ui);
    letter-spacing: -0.035em;
  }

  .auth-error {
    margin-bottom: var(--space-4);
    padding: var(--space-3);
    border: 1px solid var(--color-status-error);
    border-radius: var(--radius-control);
    color: var(--color-status-error);
    font: var(--type-meta) var(--font-ui);
  }

  .auth-card :global(.auth-field) {
    margin-bottom: var(--space-4);
  }

  .auth-card :global(.auth-field label) {
    display: block;
    margin-bottom: var(--space-2);
    color: var(--color-ink-2);
    font: 500 var(--type-body) var(--font-ui);
  }

  .auth-card :global(.auth-field input) {
    width: 100%;
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-control);
    color: var(--color-ink-1);
    background: var(--color-surface-2);
    font: var(--type-body) var(--font-ui);
  }

  .auth-card :global(.auth-field input:focus-visible) {
    outline: 2px solid var(--color-signal-1);
    outline-offset: var(--space-1);
  }

  .auth-card :global(.auth-field input:disabled) {
    color: var(--color-ink-disabled);
    cursor: wait;
  }

  .auth-card :global(.auth-submit) {
    width: 100%;
    min-height: 40px;
    margin-top: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-signal-1);
    border-radius: var(--radius-control);
    color: var(--color-canvas);
    background: var(--color-signal-1);
    font: 600 var(--type-body) var(--font-ui);
    cursor: pointer;
  }

  .auth-card :global(.auth-submit:hover:not(:disabled)) {
    background: var(--color-signal-2);
    border-color: var(--color-signal-2);
  }

  .auth-card :global(.auth-submit:disabled) {
    opacity: 0.6;
    cursor: wait;
  }

  .auth-card :global(.auth-alt) {
    margin: var(--space-6) 0 0;
    color: var(--color-ink-3);
    font: var(--type-meta) var(--font-ui);
    text-align: center;
  }

  .auth-card :global(.auth-alt a) {
    color: var(--color-signal-1);
    text-decoration: underline;
    text-underline-offset: var(--space-1);
  }

  .auth-card :global(.auth-alt a:hover) {
    color: var(--color-signal-2);
  }
</style>
