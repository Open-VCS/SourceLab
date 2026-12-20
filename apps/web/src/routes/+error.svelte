<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';

  const notFound = $derived(page.status === 404);
  const heading = $derived(notFound ? 'Page not found' : 'Something went wrong');
</script>

<svelte:head>
  <title>{heading} · SourceLab</title>
</svelte:head>

<section class="route-error" aria-labelledby="route-error-heading">
  <p class="code">{page.status}</p>
  <h1 id="route-error-heading">{heading}</h1>
  <p>{notFound ? 'This page may have moved or no longer exists.' : 'SourceLab could not load this page.'}</p>
  <a href={resolve('/')}>Go to home</a>
</section>

<style>
  .route-error {
    display: grid; justify-items: center; gap: var(--space-3); width: min(100%, 32rem); min-width: 0;
    text-align: center; overflow-wrap: anywhere;
  }
  h1, p { margin: 0; }
  h1 { color: var(--color-ink-1); font: 700 var(--type-title) var(--font-ui); }
  p { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .code { color: var(--color-signal-1); font: 650 var(--type-subheading) var(--font-mono); }
  a {
    display: inline-flex; min-height: 40px; align-items: center; justify-content: center;
    padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control);
    background: var(--color-surface-2); color: var(--color-ink-1); font: 650 var(--type-meta) var(--font-ui); text-decoration: none;
  }
  a:hover { border-color: var(--color-signal-1); color: var(--color-signal-1); }
</style>
