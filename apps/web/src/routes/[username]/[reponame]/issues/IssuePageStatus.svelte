<script lang="ts">
  type Props =
    | { loadingText: string }
    | { error: string; heading: string; backHref: string; backLabel: string };

  const props: Props = $props();
</script>

{#if 'loadingText' in props}
  <div class="status" role="status">{props.loadingText}</div>
{:else}
  <div class="status status--error" role="alert">
    <h1>{props.heading}</h1>
    <p>{props.error}</p>
    <a href={props.backHref}>{props.backLabel}</a>
  </div>
{/if}

<style>
  .status { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .status--error { gap: var(--space-3); text-align: center; }
  .status--error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .status--error a { color: var(--color-signal-1); }
</style>
