<script lang="ts">
  import { feedback } from '$lib/feedback';
  let { label, filters, active, current = 'true', segmented = false }: {
    label: string;
    filters: ReadonlyArray<{ label: string; key: string; href: string; count?: number }>;
    active: string;
    current?: 'true' | 'page';
    segmented?: boolean;
  } = $props();
</script>

<nav aria-label={label} class={segmented ? "segmented" : undefined}>
  {#each filters as option (option.key)}
    <a data-sveltekit-reset="false" href={option.href} aria-current={option.key === active ? current : undefined}>
      {option.label}
      {#if option.count !== undefined}<span use:feedback={option.count}>{option.count}</span>{/if}
    </a>
  {/each}
</nav>

<style>
  nav { display: flex; flex-wrap: wrap; gap: 0 var(--space-1); min-width: 0; margin: 0 0 var(--space-1); border-bottom: var(--border-width) solid var(--color-line-1); }
  a { display: inline-flex; align-items: center; justify-content: center; gap: var(--space-1); min-height: 36px; padding: var(--space-1) var(--space-2); margin-bottom: -1px; border: var(--border-width) solid transparent; border-bottom-width: 2px; color: var(--color-ink-2); text-decoration: none; text-align: center; font: 500 var(--type-meta) var(--font-ui); }
  a:hover { color: var(--color-ink-1); background: var(--color-surface-2); }
  a[aria-current] { border-bottom-color: var(--color-signal-1); color: var(--color-ink-1); font-weight: 650; }
  span { min-width: 1.5em; padding: 0 3px; border-radius: var(--radius-pill); background: var(--color-surface-3); color: var(--color-ink-2); font: 650 var(--type-caption) var(--font-ui); }
  .segmented { gap: 0; margin: var(--space-1) 0; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); }
  .segmented a { flex: 1 1 70px; min-height: 34px; margin: 0; border: 0; font-size: 12px; }
  .segmented a[aria-current] { border-radius: calc(var(--radius-control) - 1px); background: var(--color-surface-selected); color: var(--color-signal-1); }
  @media (max-width: 640px), (pointer: coarse) {
    a, .segmented a { min-height: 44px; }
  }
</style>
