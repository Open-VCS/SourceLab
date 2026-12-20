<script lang="ts">
  import ForgeStack from "./ForgeStack.svelte";
  import type { Snippet } from 'svelte';

  let { title, titleId, error, children }: {
    title: string;
    titleId: string;
    error?: string | null;
    children: Snippet;
  } = $props();
</script>

<section class="auth-page" aria-labelledby={titleId}>
  <div class="auth-art"><ForgeStack /></div>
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
    align-items: center;
    min-height: calc(100dvh - 160px);
    gap: 6%;
    max-width: 1150px;
    margin: auto;
    padding: 56px var(--gutter);
  }

  .auth-card {
    width: 100%;
    max-width: 440px;
    padding: clamp(22px, 3vw, 44px);
    border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-1);
  }

  h1 {
    margin: 0 0 var(--space-6);
    font: 750 var(--type-title) var(--font-ui);
    letter-spacing: -0.035em;
  }

  .auth-error {
    margin-bottom: var(--space-4);
    padding: var(--space-3);
    border: var(--border-width) solid var(--color-status-error);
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
    min-height: 46px;
    padding: var(--space-2) var(--space-3);
    border: var(--border-width) solid var(--color-line-1);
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
    min-height: 46px;
    margin-top: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: var(--border-width) solid var(--color-signal-1);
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
  h1 { overflow-wrap: anywhere; }
  .auth-art { width: 49%; }
  .auth-card { box-shadow: 0 12px 44px color-mix(in srgb, var(--glass-shadow) 35%, transparent); }
  @media (max-width: 820px) {
    .auth-art { display: none; }
    h1 { font-size: clamp(21px,6vw,28px); }
    .auth-page { justify-content: center; padding-block: 32px; }
  }
</style>
